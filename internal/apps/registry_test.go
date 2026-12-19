package apps

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const indexType = "application/vnd.oci.image.index.v1+json"

func sumOf(b string) string {
	s := sha256.Sum256([]byte(b))
	return "sha256:" + hex.EncodeToString(s[:])
}

// fakeRegistry serves manifests of a few repositories over TLS. A repository
// named "private/..." needs an anonymous token from /token.
type fakeRegistry struct {
	srv       *httptest.Server
	manifests map[string]string // "repo:reference" -> body
	hits      int
}

func newFakeRegistry(t *testing.T) (*fakeRegistry, *Registry) {
	t.Helper()
	f := &fakeRegistry{manifests: map[string]string{}}
	mux := http.NewServeMux()
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Query().Get("scope"), "repository:") {
			http.Error(w, "scope", http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(`{"token":"t0k"}`))
	})
	mux.HandleFunc("/v2/", func(w http.ResponseWriter, r *http.Request) {
		f.hits++
		rest := strings.TrimPrefix(r.URL.Path, "/v2/")
		i := strings.LastIndex(rest, "/manifests/")
		if i < 0 {
			http.NotFound(w, r)
			return
		}
		repo, ref := rest[:i], rest[i+len("/manifests/"):]
		if strings.HasPrefix(repo, "private/") && r.Header.Get("Authorization") != "Bearer t0k" {
			w.Header().Set("Www-Authenticate", `Bearer realm="https://`+r.Host+`/token",service="fake",scope="repository:`+repo+`:pull"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if strings.HasPrefix(repo, "locked/") {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if strings.HasPrefix(repo, "down/") {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		if strings.HasPrefix(repo, "huge/") {
			w.Header().Set("Content-Type", indexType)
			_, _ = w.Write([]byte(strings.Repeat("x", maxManifestBytes+1)))
			return
		}
		body, ok := f.manifests[repo+":"+ref]
		if !ok {
			http.NotFound(w, r)
			return
		}
		ct := indexType
		if strings.HasPrefix(repo, "html/") {
			ct = "text/html"
		}
		w.Header().Set("Content-Type", ct)
		if strings.HasPrefix(repo, "lying/") {
			w.Header().Set("Docker-Content-Digest", sumOf("something else"))
		}
		_, _ = w.Write([]byte(body))
	})
	f.srv = httptest.NewTLSServer(mux)
	t.Cleanup(f.srv.Close)
	return f, &Registry{Client: f.srv.Client(), Now: func() time.Time { return time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC) }}
}

func (f *fakeRegistry) host() string { return strings.TrimPrefix(f.srv.URL, "https://") }

func TestResolveTagToDigestOfTheIndex(t *testing.T) {
	f, reg := newFakeRegistry(t)
	body := `{"schemaVersion":2,"manifests":[{"digest":"sha256:aa"}]}`
	f.manifests["acme/web:1.2"] = body
	res := reg.ResolveImage(context.Background(), f.host()+"/acme/web:1.2")
	want := sumOf(body)
	if res.Status != ImageResolved || res.Digest != want || res.Pinned != f.host()+"/acme/web@"+want {
		t.Fatalf("%+v", res)
	}
	if res.Tag != "1.2" || res.Registry != f.host() || res.Repository != "acme/web" || res.ReadAt != "2026-12-16T10:00:00Z" || res.Reason != "" {
		t.Fatalf("%+v", res)
	}
	// No tag means latest.
	f.manifests["acme/web:latest"] = body
	if r := reg.ResolveImage(context.Background(), f.host()+"/acme/web"); r.Status != ImageResolved || r.Tag != "latest" {
		t.Fatalf("%+v", r)
	}
}

func TestResolveFollowsAnonymousTokenChallenge(t *testing.T) {
	f, reg := newFakeRegistry(t)
	f.manifests["private/app:v1"] = `{"a":1}`
	res := reg.ResolveImage(context.Background(), f.host()+"/private/app:v1")
	if res.Status != ImageResolved || res.Digest != sumOf(`{"a":1}`) {
		t.Fatalf("%+v", res)
	}
}

func TestResolveGivenDigestIsCheckedAsItIs(t *testing.T) {
	f, reg := newFakeRegistry(t)
	body := `{"digest":"given"}`
	d := sumOf(body)
	f.manifests["acme/web:"+d] = body
	res := reg.ResolveImage(context.Background(), f.host()+"/acme/web:1.0@"+d)
	if res.Status != ImageChecked || res.Digest != d || res.Pinned != f.host()+"/acme/web@"+d || res.Tag != "" {
		t.Fatalf("%+v", res)
	}
	// The registry has other bytes under that digest: not checked, no digest.
	other := sumOf("other")
	f.manifests["acme/web:"+other] = body
	res = reg.ResolveImage(context.Background(), f.host()+"/acme/web@"+other)
	if res.Status != ImageNotResolved || res.Reason != ReasonMismatch || res.Digest != "" || res.Pinned != "" {
		t.Fatalf("%+v", res)
	}
	// A digest the registry does not have.
	res = reg.ResolveImage(context.Background(), f.host()+"/acme/web@"+sumOf("none"))
	if res.Status != ImageNotResolved || res.Reason != ReasonNotFound {
		t.Fatalf("%+v", res)
	}
}

func TestResolveNeverInventsADigest(t *testing.T) {
	f, reg := newFakeRegistry(t)
	f.manifests["html/page:1"] = "<html>"
	f.manifests["lying/app:1"] = `{"a":1}`
	for image, reason := range map[string]string{
		f.host() + "/acme/missing:1": ReasonNotFound,
		f.host() + "/locked/app:1":   ReasonAuth,
		f.host() + "/down/app:1":     ReasonUnreach,
		f.host() + "/huge/app:1":     ReasonTooLarge,
		f.host() + "/html/page:1":    ReasonUnreadable,
		f.host() + "/lying/app:1":    ReasonMismatch,
		"Not A Ref":                  ReasonBadRef,
		"":                           ReasonBadRef,
		"acme/web:${TAG}":            ReasonBadRef,
		"acme/web@sha256:abc":        ReasonBadRef,
		"acme/Web:1":                 ReasonBadRef,
	} {
		res := reg.ResolveImage(context.Background(), image)
		if res.Status != ImageNotResolved || res.Reason != reason || res.Digest != "" || res.Pinned != "" {
			t.Errorf("%q: %+v, want %s", image, res, reason)
		}
	}
}

func TestResolveUnreachableRegistryAndTimeout(t *testing.T) {
	_, reg := newFakeRegistry(t)
	res := reg.ResolveImage(context.Background(), "127.0.0.1:1/acme/web:1")
	if res.Status != ImageNotResolved || res.Reason != ReasonUnreach || res.Digest != "" {
		t.Fatalf("%+v", res)
	}
	slow := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer slow.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	res = (&Registry{Client: slow.Client()}).ResolveImage(ctx, strings.TrimPrefix(slow.URL, "https://")+"/acme/web:1")
	if res.Status != ImageNotResolved || res.Reason != ReasonUnreach {
		t.Fatalf("%+v", res)
	}
}

func TestDefaultClientRefusesTheHubsOwnNetwork(t *testing.T) {
	f, _ := newFakeRegistry(t) // listens on 127.0.0.1
	res := (&Registry{}).ResolveImage(context.Background(), f.host()+"/acme/web:1")
	if res.Status != ImageNotResolved || res.Reason != ReasonBlocked || f.hits != 0 {
		t.Fatalf("%+v hits=%d", res, f.hits)
	}
}

func TestParseImage(t *testing.T) {
	for in, want := range map[string]string{
		"nginx":                      "docker.io/library/nginx:latest",
		"postgres:16":                "docker.io/library/postgres:16",
		"acme/web:1":                 "docker.io/acme/web:1",
		"ghcr.io/acme/web:v1":        "ghcr.io/acme/web:v1",
		"quay.io/a/b/c:2":            "quay.io/a/b/c:2",
		"localhost:5000/x:1":         "localhost:5000/x:1",
		"index.docker.io/acme/web:3": "docker.io/acme/web:3",
	} {
		r, bad := parseImage(in)
		got := r.registry + "/" + r.repository + ":" + r.tag
		if bad != "" || got != want {
			t.Errorf("%s: %q %q, want %s", in, got, bad, want)
		}
	}
	if r, _ := parseImage("nginx"); r.host != "registry-1.docker.io" || r.name() != "nginx" {
		t.Errorf("%+v", r)
	}
}

type countingImages struct{ n int }

func (c *countingImages) ResolveImage(_ context.Context, image string) ImageResolution {
	c.n++
	return fakeImages{}.ResolveImage(context.Background(), image)
}

func TestResolveAnalysisSetsDigestAndBoundsTheReads(t *testing.T) {
	a, err := Analyze(Input{Compose: "services:\n  web:\n    image: ghcr.io/acme/web:1\n  worker:\n    build: ./w\n", ComposeDir: "."})
	if err != nil {
		t.Fatal(err)
	}
	ResolveAnalysis(context.Background(), a, fakeImages{})
	var web, worker Component
	for _, c := range a.Components {
		if c.Service == "web" {
			web = c
		} else {
			worker = c
		}
	}
	if web.ImageInfo == nil || web.ImageInfo.Status != ImageResolved {
		t.Fatalf("%+v", web.ImageInfo)
	}
	if got := fieldByID(t, a, "image.web").Value; got != web.ImageInfo.Pinned || !strings.Contains(got, "@sha256:") {
		t.Fatalf("the field must install the digest: %q", got)
	}
	// A service with only build: has no image, the field is required and empty (ECO-3).
	if worker.ImageInfo == nil || worker.ImageInfo.Status != ImageNone || worker.ImageInfo.Reason != ReasonNoImage {
		t.Fatalf("%+v", worker.ImageInfo)
	}
	if f := fieldByID(t, a, "image.worker"); !f.Required || f.Value != "" {
		t.Fatalf("%+v", f)
	}

	// More images than the bound: the rest are not read.
	var sb strings.Builder
	sb.WriteString("services:\n")
	for i := 0; i < maxImagesPerRead+3; i++ {
		sb.WriteString("  s" + string(rune('a'+i)) + ":\n    image: ghcr.io/acme/x:1\n")
	}
	big, err := Analyze(Input{Compose: sb.String(), ComposeDir: "."})
	if err != nil {
		t.Fatal(err)
	}
	c := &countingImages{}
	ResolveAnalysis(context.Background(), big, c)
	if c.n != maxImagesPerRead {
		t.Fatalf("read %d", c.n)
	}
	last := big.Components[len(big.Components)-1].ImageInfo
	if last.Status != ImageNotResolved || last.Reason != ReasonTooMany {
		t.Fatalf("%+v", last)
	}
}

func TestResolveAnalysisUnresolvedKeepsTheImageAsWritten(t *testing.T) {
	f, reg := newFakeRegistry(t)
	image := f.host() + "/acme/missing:1"
	a, _ := Analyze(Input{Compose: "services:\n  web:\n    image: " + image + "\n", ComposeDir: "."})
	ResolveAnalysis(context.Background(), a, reg)
	info := a.Components[0].ImageInfo
	if info.Status != ImageNotResolved || info.Reason != ReasonNotFound || info.Digest != "" {
		t.Fatalf("%+v", info)
	}
	if got := fieldByID(t, a, "image.web").Value; got != image {
		t.Fatalf("an unresolved image must stay as written, not get a digest: %q", got)
	}
	// When rendered, an automated app with an unresolved image (still a tag)
	// is refused (#1202), while a hand-written custom app keeps its tag warning.
	text, err := RenderAutomated(RenderInput{Name: "web", Template: a.Template, Values: map[string]string{"image.web": image}})
	if err != nil {
		t.Fatal(err)
	}
	if chk := Parse([]byte(text), Automated, "web"); chk.OK() {
		t.Fatalf("an automated app with an unresolved image must be refused:\n%s", text)
	}
	if chk := Parse([]byte(text), Custom, "web"); !chk.OK() {
		t.Fatalf("a custom app with a tag must still pass with a warning: %+v", chk.Findings)
	}
}

// An automated app goes through the validator of a custom app (ECO-4): the
// resolved image passes the digest rule, a service with only build: is refused.
func TestResolvedImageGoesThroughTheCustomValidator(t *testing.T) {
	a, err := Analyze(Input{Compose: "services:\n  web:\n    image: ghcr.io/acme/web:1\n", ComposeDir: "."})
	if err != nil {
		t.Fatal(err)
	}
	ResolveAnalysis(context.Background(), a, fakeImages{})
	values := map[string]string{}
	for _, f := range a.Fields {
		values[f.ID] = f.Value
	}
	text, err := RenderAutomated(RenderInput{Name: "web", Template: a.Template, Values: values})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "@sha256:") || strings.Contains(text, "ghcr.io/acme/web:1") {
		t.Fatalf("the digest must be installed, not the tag:\n%s", text)
	}
	chk := Parse([]byte(text), Custom, "web")
	for _, f := range chk.Findings {
		if f.Code == CodeImageNotPinned || f.Code == CodeImageMissing {
			t.Fatalf("a resolved image must pass the digest rule: %+v\n%s", f, text)
		}
	}
	if !chk.OK() {
		t.Fatalf("%+v", chk.Findings)
	}

	// Only build:, no image given: the validator refuses (no image).
	b, _ := Analyze(Input{Compose: "services:\n  w:\n    build: ./w\n", ComposeDir: "."})
	ResolveAnalysis(context.Background(), b, fakeImages{})
	if b.Components[0].ImageInfo.Status != ImageNone {
		t.Fatalf("%+v", b.Components[0].ImageInfo)
	}
	if strings.Contains(b.Template, "build") {
		t.Fatalf("build must never reach the template:\n%s", b.Template)
	}
	// Rendered with the image field left empty, the same validator refuses it.
	text, err = RenderAutomated(RenderInput{Name: "w", Template: b.Template, Values: map[string]string{"image.w": ""}})
	if err == nil {
		if chk := Parse([]byte(text), Custom, "w"); chk.OK() {
			t.Fatalf("a service with only build: and no image must not pass:\n%s", text)
		}
	}
}
