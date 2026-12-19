package apps

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sampleCompose = `
x-common: &common
  restart: unless-stopped
services:
  web:
    <<: *common
    image: ghcr.io/acme/web:${WEB_TAG:-1.2}
    container_name: acme-web
    ports:
      - "8080:80"
      - "127.0.0.1:9000:9000/tcp"
      - "443"
    environment:
      DB_PASSWORD: ${DB_PASSWORD:?set it}
      SITE_NAME: My site
      ADMIN_EMAIL: admin@example.org
      PLAIN:
    volumes:
      - data:/var/lib/web
      - /srv/media:/media:ro
      - ./conf:/etc/web
      - /var/run/docker.sock:/var/run/docker.sock
    healthcheck:
      test: ["CMD", "curl", "-f", "http://localhost:${HEALTH_PORT:-80}/"]
    networks: [front]
    depends_on: [db]
  db:
    image: postgres:16
    env_file: .env
    volumes:
      - dbdata:/var/lib/postgresql/data
  worker:
    build:
      context: ./worker
volumes:
  data:
  dbdata:
networks:
  front:
    driver: bridge
`

func fieldByID(t *testing.T, a *Analysis, id string) Field {
	t.Helper()
	for _, f := range a.Fields {
		if f.ID == id {
			return f
		}
	}
	t.Fatalf("no field %s in %+v", id, a.Fields)
	return Field{}
}

func analyzeSample(t *testing.T) *Analysis {
	t.Helper()
	a, err := Analyze(Input{
		Source:      AnalysisSource{URL: "https://github.com/acme/web", Owner: "acme", Repo: "web", Ref: "main", EnvPath: ".env.example"},
		Compose:     sampleCompose,
		Env:         "# comment\nWEB_TAG=2.0\nPOSTGRES_PASSWORD=\"hunter2\"\nexport POSTGRES_USER=app\n",
		Dockerfiles: map[string]string{"worker/Dockerfile": "FROM alpine\nEXPOSE 7000/tcp 7001\nENV MODE=prod \\\n    LEVEL=3\nENV LEGACY value with spaces\nVOLUME [\"/state\", \"/cache\"]\n"},
		ComposeDir:  ".",
	})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestAnalyzeFindsComponentsAndFields(t *testing.T) {
	a := analyzeSample(t)
	if len(a.Components) != 3 {
		t.Fatalf("components: %+v", a.Components)
	}
	if got := fieldByID(t, a, "image.web").Value; got != "ghcr.io/acme/web:2.0" {
		t.Errorf("image resolved with the env example: %q", got)
	}
	if f := fieldByID(t, a, "image.worker"); f.Value != "" || !f.Required {
		t.Errorf("a build-only service needs an image from the person: %+v", f)
	}
	if f := fieldByID(t, a, "port.web.0"); f.Value != "8080" || f.Key != "80/tcp" {
		t.Errorf("port: %+v", f)
	}
	if f := fieldByID(t, a, "port.web.2"); f.Value != "" || f.Key != "443/tcp" {
		t.Errorf("a port with no host side is a field with no value: %+v", f)
	}
	if f := fieldByID(t, a, "env.web.DB_PASSWORD"); !f.Required || !f.PrivateHint && f.Value != "" {
		t.Errorf("required password: %+v", f)
	}
	if f := fieldByID(t, a, "env.web.ADMIN_EMAIL"); !f.PrivateHint {
		t.Errorf("an e-mail address looks private: %+v", f)
	}
	if f := fieldByID(t, a, "env.web.SITE_NAME"); f.PrivateHint {
		t.Errorf("a site name does not: %+v", f)
	}
	if f := fieldByID(t, a, "env.db.POSTGRES_PASSWORD"); f.Value != "hunter2" || !f.PrivateHint {
		t.Errorf("env_file merged from the example: %+v", f)
	}
	if f := fieldByID(t, a, "var.HEALTH_PORT"); f.Value != "80" || f.Kind != FieldVar {
		t.Errorf("a ${VAR} elsewhere: %+v", f)
	}
	if f := fieldByID(t, a, "volume.web.1"); f.Value != "./media" {
		t.Errorf("a host path is kept inside the app's directory: %+v", f)
	}
	if f := fieldByID(t, a, "volume.web.2"); f.Value != "./conf" {
		t.Errorf("a relative path stays: %+v", f)
	}
	for _, f := range a.Fields {
		if f.Kind == FieldVolume && f.Key == "/var/run/docker.sock" {
			t.Errorf("the runtime's socket must not be a field")
		}
	}
	codes := map[string]bool{}
	for _, n := range a.Notes {
		codes[n.Code] = true
	}
	for _, c := range []string{NoteBuildOnly, NoteContainerName, NoteHostPathRewrote, NoteSocketRemoved, NoteEnvFileMerged, NoteNetworksRemoved, NoteTopNetworksGone, NoteXKeysRemoved} {
		if !codes[c] {
			t.Errorf("missing note %s in %+v", c, a.Notes)
		}
	}
	if len(a.Dockerfiles) != 1 || len(a.Dockerfiles[0].Expose) != 2 || len(a.Dockerfiles[0].Env) != 3 || len(a.Dockerfiles[0].Volumes) != 2 {
		t.Errorf("dockerfile: %+v", a.Dockerfiles)
	}
	if strings.Contains(a.Template, "hunter2") || strings.Contains(a.Template, "admin@example.org") {
		t.Errorf("the template must hold placeholders, not values:\n%s", a.Template)
	}
}

func values(a *Analysis) map[string]string {
	v := map[string]string{}
	for _, f := range a.Fields {
		v[f.ID] = f.Value
	}
	return v
}

func TestRenderGivesAFileTheValidatorAccepts(t *testing.T) {
	a := analyzeSample(t)
	v := values(a)
	v["image.worker"] = "ghcr.io/acme/worker:1"
	v["env.web.DB_PASSWORD"] = "pa$word"
	text, err := RenderAutomated(RenderInput{Name: "acme", Template: a.Template, Values: v, Source: "https://github.com/acme/web@main"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(text, "# Automated app from https://github.com/acme/web@main\n") {
		t.Errorf("head comment:\n%s", text)
	}
	if !strings.Contains(text, `pa$$word`) {
		t.Errorf("a $ must be escaped for Compose:\n%s", text)
	}
	if strings.Contains(text, "{{") {
		t.Errorf("a placeholder was left:\n%s", text)
	}
	if strings.Contains(text, "443") {
		t.Errorf("a port with no host side leaves the file:\n%s", text)
	}
	c := Parse([]byte(text), Custom, "acme")
	if !c.OK() {
		t.Fatalf("the rendered file is refused: %+v\n%s", c.Findings, text)
	}
	if len(c.Summary.Services) != 3 {
		t.Errorf("services: %v", c.Summary.Services)
	}
}

func TestRenderRemovedAndExtra(t *testing.T) {
	a := analyzeSample(t)
	v := values(a)
	v["image.worker"] = "ghcr.io/acme/worker:1"
	v["env.web.DB_PASSWORD"] = "x"
	text, err := RenderAutomated(RenderInput{Name: "acme", Template: a.Template, Values: v,
		Removed: []string{"env.web.SITE_NAME", "port.web.0"},
		Extra:   []ExtraEnv{{Service: "web", Key: "TZ", Value: "Europe/Rome"}}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(text, "SITE_NAME") || strings.Contains(text, "8080") {
		t.Errorf("removed fields left in:\n%s", text)
	}
	if !strings.Contains(text, "TZ: Europe/Rome") {
		t.Errorf("extra variable missing:\n%s", text)
	}
	if c := Parse([]byte(text), Custom, "acme"); !c.OK() {
		t.Fatalf("%+v\n%s", c.Findings, text)
	}
}

func TestRenderRefusesAMissingValueAndABadVariable(t *testing.T) {
	a := analyzeSample(t)
	if _, err := RenderAutomated(RenderInput{Name: "acme", Template: a.Template, Values: map[string]string{}}); err == nil {
		t.Error("a field with no value must be refused")
	}
	v := values(a)
	if _, err := RenderAutomated(RenderInput{Name: "acme", Template: a.Template, Values: v, Extra: []ExtraEnv{{Key: "A B"}}}); err == nil {
		t.Error("a bad variable name must be refused")
	}
	if _, err := RenderAutomated(RenderInput{Name: "acme", Template: "not: [yaml", Values: v}); err == nil {
		t.Error("a bad template must be refused")
	}
}

func TestRenderAutomatedWebPublish(t *testing.T) {
	a := analyzeSample(t)
	v := values(a)
	v["image.worker"] = "ghcr.io/acme/worker:1"
	v["env.web.DB_PASSWORD"] = "secret"
	text, err := RenderAutomated(RenderInput{
		Name: "my_web", Template: a.Template, Values: v, WebPort: 80, WebPath: "/admin",
	})
	if err != nil {
		t.Fatal(err)
	}
	c := Parse([]byte(text), Custom, "my_web")
	if !c.OK() || c.Manifest.Regulus.Publish == nil {
		t.Fatalf("parse=%+v ok=%v\n%s", c.Findings, c.OK(), text)
	}
	if p := c.Manifest.Regulus.Publish; p.Host != "my-web" || p.Port != 80 || p.Path != "/admin" {
		t.Errorf("publish = %+v", p)
	}
	if _, err := RenderAutomated(RenderInput{Name: "acme", Template: a.Template, Values: v, WebPort: 70000}); err == nil {
		t.Error("port > 65535 must be refused")
	}
	if _, err := RenderAutomated(RenderInput{Name: "acme", Template: a.Template, Values: v, WebPort: 80, WebPath: "admin?x=1"}); err == nil {
		t.Error("invalid path must be refused")
	}
}

func TestAnalyzeDockerfileOnly(t *testing.T) {
	a, err := Analyze(Input{
		Source:      AnalysisSource{Owner: "acme", Repo: "Tool", Ref: "main"},
		Dockerfiles: map[string]string{"Dockerfile": "FROM scratch\nEXPOSE 8090\nENV TOKEN=abc\nVOLUME /data\n"},
		ComposeDir:  ".",
	})
	if err != nil {
		t.Fatal(err)
	}
	if f := fieldByID(t, a, "image.tool"); !f.Required {
		t.Errorf("image: %+v", f)
	}
	if f := fieldByID(t, a, "port.tool.0"); f.Value != "8090" {
		t.Errorf("port: %+v", f)
	}
	if f := fieldByID(t, a, "env.tool.TOKEN"); !f.PrivateHint {
		t.Errorf("token: %+v", f)
	}
	if f := fieldByID(t, a, "volume.tool.0"); f.Value != "./data" {
		t.Errorf("volume: %+v", f)
	}
	if a.Notes[0].Code != NoteDockerfileOnly {
		t.Errorf("notes: %+v", a.Notes)
	}
}

func TestAnalyzeRefusesWhatItCannotRead(t *testing.T) {
	for name, in := range map[string]Input{
		"nothing":     {},
		"bad yaml":    {Compose: "services: [", ComposeDir: "."},
		"no services": {Compose: "name: x\n", ComposeDir: "."},
	} {
		if _, err := Analyze(in); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
	// An alias bomb is refused, not expanded.
	var sb strings.Builder
	sb.WriteString("a0: &a0 [x,x,x,x,x,x,x,x,x,x]\n")
	for i := 1; i < 9; i++ {
		sb.WriteString("a" + string(rune('0'+i)) + ": &a" + string(rune('0'+i)) + " [")
		sb.WriteString(strings.TrimSuffix(strings.Repeat("*a"+string(rune('0'+i-1))+",", 10), ",") + "]\n")
	}
	sb.WriteString("services:\n  s:\n    image: x\n    command: *a8\n")
	if _, err := Analyze(Input{Compose: sb.String(), ComposeDir: "."}); err == nil {
		t.Error("an alias bomb must be refused")
	}
}

func TestLooksPrivate(t *testing.T) {
	for _, c := range []struct {
		k, v string
		want bool
	}{
		{"API_TOKEN", "abc", true}, {"API_TOKEN", "", false}, {"TZ", "Europe/Rome", false},
		{"HOST", "192.168.1.5", true}, {"DB_URL", "postgres://u:p@db/x", true}, {"MODE", "prod", false},
	} {
		if got := LooksPrivate(c.k, c.v); got != c.want {
			t.Errorf("%s=%s: %v", c.k, c.v, got)
		}
	}
}

func TestParseGitHubURL(t *testing.T) {
	ok := map[string]RepoRef{
		"https://github.com/acme/web":                         {Owner: "acme", Repo: "web"},
		"github.com/acme/web.git":                             {Owner: "acme", Repo: "web"},
		"https://github.com/acme/web/tree/v1.2/deploy/x":      {Owner: "acme", Repo: "web", Ref: "v1.2", Path: "deploy/x"},
		"https://github.com/acme/web/blob/main/a/compose.yml": {Owner: "acme", Repo: "web", Ref: "main", Path: "a"},
	}
	for in, want := range ok {
		got, err := ParseGitHubURL(in)
		if err != nil || got != want {
			t.Errorf("%s: %+v %v", in, got, err)
		}
	}
	for _, in := range []string{"", "http://github.com/a/b", "https://gitlab.com/a/b", "https://user@github.com/a/b", "https://github.com:8443/a/b",
		"https://github.com/a", "https://github.com/a/b/issues/1", "https://github.com/a/b/tree/main/../x", "https://github.com/../b", "https://evil.com/github.com/a/b"} {
		if _, err := ParseGitHubURL(in); err == nil {
			t.Errorf("%q must be refused", in)
		}
	}
}

// fakeGitHub serves one repository.
func fakeGitHub(t *testing.T, private bool, tree string, files map[string]string, status int) *GitHub {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/acme/web", func(w http.ResponseWriter, r *http.Request) {
		if status != 0 {
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.WriteHeader(status)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"default_branch": "main", "private": private})
	})
	mux.HandleFunc("/repos/acme/web/git/trees/main", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(tree))
	})
	mux.HandleFunc("/acme/web/main/", func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/acme/web/main/")
		if body, ok := files[p]; ok {
			_, _ = w.Write([]byte(body))
			return
		}
		http.NotFound(w, r)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return &GitHub{APIBase: srv.URL, RawBase: srv.URL, Images: fakeImages{}}
}

func TestGitHubAnalyze(t *testing.T) {
	tree := `{"tree":[{"path":"docker-compose.yml","type":"blob","size":100},{"path":"deploy/compose.yaml","type":"blob","size":100},
	{"path":"worker/Dockerfile","type":"blob","size":50},{"path":".env.example","type":"blob","size":10},{"path":"src","type":"tree"}]}`
	g := fakeGitHub(t, false, tree, map[string]string{
		"docker-compose.yml": "services:\n  web:\n    image: nginx\n    ports: [\"8080:80\"]\n    env_file: .env\n  w:\n    build: ./worker\n",
		"worker/Dockerfile":  "FROM alpine\nEXPOSE 1\n",
		".env.example":       "FOO=bar\n",
	}, 0)
	a, err := g.Analyze(context.Background(), "https://github.com/acme/web")
	if err != nil {
		t.Fatal(err)
	}
	if a.Source.Ref != "main" || a.Source.ComposePath != "docker-compose.yml" || a.Source.EnvPath != ".env.example" {
		t.Errorf("source: %+v", a.Source)
	}
	if len(a.Dockerfiles) != 1 || a.Dockerfiles[0].Path != "worker/Dockerfile" {
		t.Errorf("dockerfiles: %+v", a.Dockerfiles)
	}
	fieldByID(t, a, "env.web.FOO")
	has := false
	for _, n := range a.Notes {
		if n.Code == NoteOtherCompose {
			has = true
		}
	}
	if !has {
		t.Errorf("a second Compose file must be reported: %+v", a.Notes)
	}
}

func TestGitHubAnalyzeRefusals(t *testing.T) {
	code := func(err error) string {
		var ae *AnalyzeError
		if e, ok := err.(*AnalyzeError); ok {
			ae = e
		}
		if ae == nil {
			return "?"
		}
		return ae.Code
	}
	ctx := context.Background()
	if _, err := fakeGitHub(t, true, `{"tree":[]}`, nil, 0).Analyze(ctx, "https://github.com/acme/web"); code(err) != ErrGitHubNotFound {
		t.Errorf("a private repository: %v", err)
	}
	if _, err := fakeGitHub(t, false, `{"tree":[{"path":"README.md","type":"blob"}]}`, nil, 0).Analyze(ctx, "https://github.com/acme/web"); code(err) != ErrGitHubNoDocker {
		t.Errorf("no docker files: %v", err)
	}
	if _, err := fakeGitHub(t, false, `{}`, nil, http.StatusForbidden).Analyze(ctx, "https://github.com/acme/web"); code(err) != ErrGitHubRate {
		t.Errorf("rate limit: %v", err)
	}
	if _, err := fakeGitHub(t, false, `{}`, nil, http.StatusNotFound).Analyze(ctx, "https://github.com/acme/web"); code(err) != ErrGitHubNotFound {
		t.Errorf("missing: %v", err)
	}
	if _, err := fakeGitHub(t, false, `{"tree":[{"path":"compose.yml","type":"blob","size":999999}]}`, nil, 0).Analyze(ctx, "https://github.com/acme/web"); code(err) != ErrGitHubTooLarge {
		t.Errorf("too large: %v", err)
	}
	if _, err := fakeGitHub(t, false, `{"tree":[{"path":"compose.yml","type":"blob","size":5}]}`, map[string]string{"compose.yml": "services: ["}, 0).Analyze(ctx, "https://github.com/acme/web"); code(err) != ErrGitHubCompose {
		t.Errorf("bad compose: %v", err)
	}
	if _, err := (&GitHub{}).Analyze(ctx, "https://example.com/a/b"); code(err) != ErrGitHubURL {
		t.Errorf("wrong host: %v", err)
	}
}

// fakeImages resolves every image to a digest made from its name, so the tests
// of the repository reader never reach a real registry.
type fakeImages struct{}

func (fakeImages) ResolveImage(_ context.Context, image string) ImageResolution {
	sum := sha256.Sum256([]byte(image))
	d := "sha256:" + hex.EncodeToString(sum[:])
	name, _, _ := strings.Cut(image, ":")
	return ImageResolution{Status: ImageResolved, Image: image, Registry: "ghcr.io", Repository: name, Digest: d, Pinned: name + "@" + d, ReadAt: "2026-12-16T10:00:00Z"}
}

type composeFixture struct {
	Name     string `json:"name"`
	Compose  string `json:"compose"`
	Env      string `json:"env"`
	Expected struct {
		Components []Component `json:"components"`
		Fields     []Field     `json:"fields"`
		Notes      []Note      `json:"notes"`
	} `json:"expected"`
}

func TestAnalyzeSharedComposeFixtures(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "compose-fixtures.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixtures []composeFixture
	if err := json.Unmarshal(raw, &fixtures); err != nil {
		t.Fatal(err)
	}
	if len(fixtures) == 0 {
		t.Fatal("no compose fixtures found")
	}
	for _, fx := range fixtures {
		t.Run(fx.Name, func(t *testing.T) {
			a, err := Analyze(Input{
				Source:  AnalysisSource{ComposePath: "compose.yml"},
				Compose: fx.Compose,
				Env:     fx.Env,
			})
			if err != nil {
				t.Fatalf("Analyze error: %v", err)
			}
			if len(a.Components) != len(fx.Expected.Components) {
				t.Fatalf("components len=%d, want %d: %+v", len(a.Components), len(fx.Expected.Components), a.Components)
			}
			for i, want := range fx.Expected.Components {
				got := a.Components[i]
				if got.Service != want.Service || got.Image != want.Image || got.Build != want.Build {
					t.Errorf("component[%d] = %+v, want %+v", i, got, want)
				}
			}
			if len(a.Fields) != len(fx.Expected.Fields) {
				t.Fatalf("fields len=%d, want %d: %+v", len(a.Fields), len(fx.Expected.Fields), a.Fields)
			}
			for i, want := range fx.Expected.Fields {
				got := a.Fields[i]
				if got != want {
					t.Errorf("field[%d] = %+v, want %+v", i, got, want)
				}
			}
			if len(a.Notes) != len(fx.Expected.Notes) {
				t.Fatalf("notes len=%d, want %d: %+v", len(a.Notes), len(fx.Expected.Notes), a.Notes)
			}
			for i, want := range fx.Expected.Notes {
				got := a.Notes[i]
				if got.Level != want.Level || got.Code != want.Code || got.Service != want.Service {
					t.Errorf("note[%d] = %+v, want %+v", i, got, want)
				}
			}
		})
	}
}
