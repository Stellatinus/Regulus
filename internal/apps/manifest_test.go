package apps

import (
	"strings"
	"testing"
)

const digest = "@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

const officialOK = `
name: radarr
services:
  radarr:
    image: lscr.io/linuxserver/radarr` + digest + `
    environment:
      PUID: "{{ app.uid }}"
      PGID: "{{ app.gid }}"
      API_KEY: "{{ secret.api_key }}"
    ports: ["7878:7878"]
    volumes:
      - "{{ volume.config }}:/config"
    restart: unless-stopped
x-regulus:
  id: radarr
  version: 1.4.0
  title: { en: Radarr, it: Radarr }
  description: { en: Movie collection manager., it: Gestore di film. }
  requires: [container-runtime]
  regulus: ">=0.4.0"
  volumes:
    config: { role: configuration, size_hint: 1GiB }
  secrets:
    api_key: { generate: 32 }
  permissions: [network.lan]
  publish: { host: radarr, port: 7878, path: / }
  limits: { memory: 1GiB, cpus: 1.0 }
  backup: { consistency: stop }
`

func codes(c Check, level Level) []string {
	var out []string
	for _, f := range c.Findings {
		if f.Level == level {
			out = append(out, f.Code)
		}
	}
	return out
}

func has(c Check, level Level, code string) bool {
	for _, x := range codes(c, level) {
		if x == code {
			return true
		}
	}
	return false
}

func TestOfficialManifestIsAccepted(t *testing.T) {
	c := Parse([]byte(officialOK), Official, "")
	if !c.OK() {
		t.Fatalf("refused: %v", c.Findings)
	}
	if c.ID != "radarr" || c.Manifest == nil || c.Manifest.Regulus.Version != "1.4.0" {
		t.Fatalf("manifest = %+v", c.Manifest)
	}
	if len(c.Summary.Ports) != 1 || c.Summary.Ports[0].Host != "7878" || c.Summary.Ports[0].Protocol != "tcp" {
		t.Errorf("ports = %+v", c.Summary.Ports)
	}
	if len(c.Summary.Volumes) != 1 || c.Summary.Volumes[0].Kind != "volume" || c.Summary.Volumes[0].Source != "config" {
		t.Errorf("volumes = %+v", c.Summary.Volumes)
	}
	if len(c.Summary.Requires) != 1 || c.Summary.Requires[0] != RequireContainerRuntime {
		t.Errorf("requires = %v", c.Summary.Requires)
	}
}

func custom(body string) Check {
	return Parse([]byte(body), Custom, "app")
}

func TestCustomRefusals(t *testing.T) {
	base := "services:\n  s:\n    image: nginx" + digest + "\n"
	cases := []struct {
		name, extra, code string
	}{
		{"privileged", "    privileged: true\n", CodeRefusedKey},
		{"host network", "    network_mode: host\n", CodeNetworkMode},
		{"service network", "    network_mode: \"service:other\"\n", CodeNetworkMode},
		{"pid host", "    pid: host\n", CodeRefusedKey},
		{"ipc host", "    ipc: host\n", CodeRefusedKey},
		{"build", "    build: .\n", CodeRefusedKey},
		{"devices", "    devices: [\"/dev/sda:/dev/sda\"]\n", CodeRefusedKey},
		{"cap SYS_ADMIN", "    cap_add: [SYS_ADMIN]\n", CodeCapability},
		{"cap ALL", "    cap_add: [ALL]\n", CodeCapability},
		{"security_opt", "    security_opt: [\"seccomp=unconfined\"]\n", CodeSecurityOpt},
		{"docker socket", "    volumes: [\"/var/run/docker.sock:/var/run/docker.sock\"]\n", CodeSocketMount},
		{"podman socket", "    volumes: [\"/run/podman/podman.sock:/s\"]\n", CodeSocketMount},
		{"host path", "    volumes: [\"/etc:/host-etc:ro\"]\n", CodeHostPath},
		{"home path", "    volumes: [\"~/x:/x\"]\n", CodeHostPath},
		{"escaping relative", "    volumes: [\"../x:/x\"]\n", CodeHostPath},
		{"undeclared named", "    volumes: [\"data:/data\"]\n", CodeVolumeUndeclared},
		{"anonymous", "    volumes: [\"/data\"]\n", CodeVolumeSyntax},
		{"env_file", "    env_file: /etc/passwd\n", CodeRefusedKey},
		{"unknown key", "    frobnicate: yes\n", CodeServiceKey},
		{"bad port", "    ports: [\"99999:80\"]\n", CodePortSyntax},
		{"bad protocol", "    ports: [\"80:80/sctp\"]\n", CodePortSyntax},
		{"unknown template", "    environment:\n      A: \"{{ nope.x }}\"\n", CodeTemplateUnknown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := custom(base + tc.extra)
			if c.OK() {
				t.Fatalf("accepted: %+v", c.Findings)
			}
			if !has(c, LevelError, tc.code) {
				t.Errorf("errors = %v, want %s", codes(c, LevelError), tc.code)
			}
			if c.Manifest != nil {
				t.Error("a refused manifest must not be returned")
			}
		})
	}
}

func TestCapabilityNetBindServiceAllowed(t *testing.T) {
	c := custom("services:\n  s:\n    image: nginx" + digest + "\n    cap_add: [NET_BIND_SERVICE]\n    cap_drop: [ALL]\n")
	if !c.OK() {
		t.Fatalf("refused: %v", c.Findings)
	}
}

func TestTopLevelAndStructure(t *testing.T) {
	for name, body := range map[string]string{
		"top-level key":      "services:\n  s:\n    image: a" + digest + "\nconfigs: {}\n",
		"no services":        "name: x\n",
		"not yaml":           "services: [\n",
		"two documents":      "services:\n  s:\n    image: a" + digest + "\n---\nservices: {}\n",
		"service not a map":  "services:\n  s: nginx\n",
		"x-regulus unknown":  "services:\n  s:\n    image: a" + digest + "\nx-regulus:\n  banana: 1\n",
		"volume driver_opts": "services:\n  s:\n    image: a" + digest + "\nvolumes:\n  v:\n    driver_opts: {type: none, device: /etc, o: bind}\n",
		"external network":   "services:\n  s:\n    image: a" + digest + "\nnetworks:\n  n:\n    external: true\n",
		"too large":          "services: {}\n#" + strings.Repeat("x", MaxManifest),
	} {
		t.Run(name, func(t *testing.T) {
			if c := custom(body); c.OK() {
				t.Fatalf("accepted: %+v", c.Findings)
			}
		})
	}
}

func TestCustomImageTagIsAWarning(t *testing.T) {
	c := custom("services:\n  s:\n    image: traefik/whoami:v1.10\n    ports: [\"18080:80\"]\n")
	if !c.OK() {
		t.Fatalf("refused: %v", c.Findings)
	}
	if !has(c, LevelWarning, CodeImageNotPinned) {
		t.Errorf("no warning for an image pinned by a tag: %v", c.Findings)
	}
	if c.ID != "app" {
		t.Errorf("id = %q", c.ID)
	}
}

func TestOfficialIsStricter(t *testing.T) {
	cases := map[string]string{
		"tag only":        strings.Replace(officialOK, digest, ":1.4", 1),
		"bad digest":      strings.Replace(officialOK, digest, "@sha256:abc", 1),
		"no x-regulus":    "services:\n  s:\n    image: a" + digest + "\n",
		"no italian":      strings.Replace(officialOK, "it: Gestore di film.", "it: \"\"", 1),
		"bad version":     strings.Replace(officialOK, "version: 1.4.0", "version: 1.4", 1),
		"id mismatch":     strings.Replace(officialOK, "  id: radarr", "  id: sonarr", 1),
		"secret value":    strings.Replace(officialOK, `API_KEY: "{{ secret.api_key }}"`, "API_KEY: hunter2", 1),
		"named volume":    strings.Replace(officialOK, `"{{ volume.config }}:/config"`, `"data:/config"`, 1) + "volumes:\n  data: {}\n",
		"undeclared vol":  strings.Replace(officialOK, `{{ volume.config }}`, `{{ volume.cfg }}`, 1),
		"resource":        strings.Replace(officialOK, `"{{ volume.config }}:/config"`, `"{{ resource.media }}:/media"`, 1),
		"unknown require": strings.Replace(officialOK, "[container-runtime]", "[gpu]", 1),
		"unknown perm":    strings.Replace(officialOK, "[network.lan]", "[root]", 1),
		"bad role":        strings.Replace(officialOK, "role: configuration", "role: shared", 1),
		"bad id":          strings.ReplaceAll(officialOK, "radarr\n", "../x\n"),
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			if c := Parse([]byte(body), Official, ""); c.OK() {
				t.Fatalf("accepted: %+v", c.Findings)
			}
		})
	}
}

func TestCustomSecretValueIsAWarning(t *testing.T) {
	c := custom("services:\n  s:\n    image: a" + digest + "\n    environment:\n      DB_PASSWORD: hunter2\n")
	if !c.OK() || !has(c, LevelWarning, CodeSecretValue) {
		t.Fatalf("findings = %v", c.Findings)
	}
}

func TestCustomVolumes(t *testing.T) {
	c := custom(`
services:
  s:
    image: a` + digest + `
    volumes:
      - data:/data
      - ./conf:/conf:ro
      - type: volume
        source: data
        target: /more
    tmpfs: ["/tmp"]
volumes:
  data: {}
`)
	if !c.OK() {
		t.Fatalf("refused: %v", c.Findings)
	}
	kinds := map[string]int{}
	for _, v := range c.Summary.Volumes {
		kinds[v.Kind]++
	}
	if kinds["named"] != 2 || kinds["path"] != 1 || kinds["tmpfs"] != 1 {
		t.Errorf("volumes = %+v", c.Summary.Volumes)
	}
}

func TestPortForms(t *testing.T) {
	c := custom(`
services:
  s:
    image: a` + digest + `
    ports:
      - "127.0.0.1:8080:80"
      - "53:53/udp"
      - 3000
      - target: 443
        published: 8443
        protocol: tcp
`)
	if !c.OK() {
		t.Fatalf("refused: %v", c.Findings)
	}
	p := c.Summary.Ports
	if len(p) != 4 || p[0].BindAddress != "127.0.0.1" || p[1].Protocol != "udp" || p[2].Container != "3000" || p[3].Host != "8443" {
		t.Errorf("ports = %+v", p)
	}
}

func TestNameRules(t *testing.T) {
	if c := Parse([]byte("services:\n  s:\n    image: a"+digest+"\n"), Custom, ""); c.OK() {
		t.Error("a custom app with no name was accepted")
	}
	for _, bad := range []string{"A", "a", "-x", "x y", "../x", strings.Repeat("a", 40)} {
		if ValidID(bad) {
			t.Errorf("%q accepted as an id", bad)
		}
	}
	for _, good := range []string{"ntfy", "my-app_2", "ab"} {
		if !ValidID(good) {
			t.Errorf("%q refused as an id", good)
		}
	}
}

// The requests of the design are accepted and checked: publish, limits and
// backup, and the range of Regulus releases (#760). The manifest of
// docs/apps.md, "The app manifest", is the one officialOK copies.
func TestTheRequestsOfTheDesignAreAccepted(t *testing.T) {
	c := Parse([]byte(officialOK), Official, "")
	if !c.OK() || c.Manifest == nil {
		t.Fatalf("refused: %v", c.Findings)
	}
	r := c.Manifest.Regulus
	if r.Regulus != ">=0.4.0" {
		t.Errorf("regulus = %q", r.Regulus)
	}
	if r.Publish == nil || r.Publish.Host != "radarr" || r.Publish.Port != 7878 || r.Publish.Path != "/" {
		t.Errorf("publish = %+v", r.Publish)
	}
	if r.Limits == nil || r.Limits.Memory != "1GiB" || r.Limits.CPUs != 1 {
		t.Errorf("limits = %+v", r.Limits)
	}
	if r.Backup == nil || r.Backup.Consistency != "stop" {
		t.Errorf("backup = %+v", r.Backup)
	}
	if r.Volumes["config"].SizeHint != "1GiB" {
		t.Errorf("volumes = %+v", r.Volumes)
	}
}

// A request the design allows is checked and refused when it does not make
// sense: a host name, a port, a path, a size, a range and the way a backup
// reads the data.
func TestTheRequestsOfTheDesignAreChecked(t *testing.T) {
	cases := []struct {
		name, from, to, code string
	}{
		{"no host", "host: radarr", "host: ''", CodePublishInvalid},
		{"host with a scheme", "host: radarr", "host: https://radarr", CodePublishInvalid},
		{"host with a port", "host: radarr", "host: radarr:7878", CodePublishInvalid},
		{"port zero", "port: 7878", "port: 0", CodePublishInvalid},
		{"port too large", "port: 7878", "port: 70000", CodePublishInvalid},
		{"path without a slash", "path: /", "path: home", CodePublishInvalid},
		{"memory without a unit", "memory: 1GiB", "memory: a lot", CodeLimitsInvalid},
		{"memory zero", "memory: 1GiB", "memory: 0", CodeLimitsInvalid},
		{"memory too large", "memory: 1GiB", "memory: 2TiB", CodeLimitsInvalid},
		{"negative cpus", "cpus: 1.0", "cpus: -1", CodeLimitsInvalid},
		{"cpus too many", "cpus: 1.0", "cpus: 999", CodeLimitsInvalid},
		{"limits empty", "limits: { memory: 1GiB, cpus: 1.0 }", "limits: {}", CodeLimitsInvalid},
		{"backup unknown", "consistency: stop", "consistency: pause", CodeBackupInvalid},
		{"backup missing", "backup: { consistency: stop }", "backup: {}", CodeBackupInvalid},
		{"bad range", `regulus: ">=0.4.0"`, `regulus: "0.4"`, CodeRegulusRange},
		{"bad size hint", "size_hint: 1GiB", "size_hint: plenty", CodeSizeHint},
		{"unknown publish key", "publish: { host: radarr, port: 7878, path: / }", "publish:\n    host: radarr\n    port: 7878\n    expose: true", CodeRegulusKey},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := strings.Replace(officialOK, tc.from, tc.to, 1)
			if src == officialOK {
				t.Fatal("the test did not change the manifest")
			}
			c := Parse([]byte(src), Official, "")
			if c.OK() {
				t.Fatalf("accepted: %+v", c.Findings)
			}
			if !has(c, LevelError, tc.code) {
				t.Errorf("errors = %v, want %s", codes(c, LevelError), tc.code)
			}
		})
	}
}

func TestParseSize(t *testing.T) {
	for in, want := range map[string]int64{"1GiB": 1 << 30, "512MiB": 512 << 20, "1g": 1 << 30, "2k": 2 << 10, "4096": 4096, " 1 GiB ": 1 << 30} {
		if got, err := parseSize(in); err != nil || got != want {
			t.Errorf("%q = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "1.5GiB", "0", "-1GiB", "plenty", "1TiB"} {
		if n, err := parseSize(bad); err == nil {
			t.Errorf("%q accepted as %d", bad, n)
		}
	}
}

func TestRender(t *testing.T) {
	out, err := Render(`a: "{{ volume.config }}" b: "{{ app.uid }}"`, map[string]string{"volume.config": "/x/config", "app.uid": "20000"})
	if err != nil || out != `a: "/x/config" b: "20000"` {
		t.Fatalf("out = %q, err = %v", out, err)
	}
	if _, err := Render("{{ secret.x }}", nil); err == nil {
		t.Error("a template with no value was rendered")
	}
}
