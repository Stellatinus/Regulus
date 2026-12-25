package store

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/CodexCircle/Regulus/internal/update"
)

// testdata/apps is made by `appctl index` of Stellatinus/Regulus-Apps from a
// package made by its scripts/package-app.sh (testdata/README.md). It was
// issued at 2026-12-01T09:00:00Z, lists ntfy 0.1.0-alpha.1 for Regulus
// >=0.7.0-beta.4, and the package is the real ntfy_0.1.0-alpha.1.tar.gz.

func appsFixture(t *testing.T) (index, pkg []byte) {
	t.Helper()
	index, err := os.ReadFile("testdata/apps/index.json")
	if err != nil {
		t.Fatal(err)
	}
	pkg, err = os.ReadFile("testdata/apps/ntfy_0.1.0-alpha.1.tar.gz")
	if err != nil {
		t.Fatal(err)
	}
	return index, pkg
}

func TestTheIndexOfRegulusAppsIsAccepted(t *testing.T) {
	data, _ := appsFixture(t)
	ix, err := ParseAppsIndex(data, fixtureNow)
	if err != nil {
		t.Fatal(err)
	}
	if ix.Format != 1 || ix.Source != "regulus-apps" || !ix.IssuedAt.Equal(fixtureIssued) || !ix.Expires.Equal(fixtureExpires) || len(ix.Apps) != 1 {
		t.Fatalf("header = %+v", ix)
	}
	a := ix.Apps[0]
	if a.ID != "ntfy" || a.Title.EN != "ntfy" || a.Description.IT == "" || a.Category != "tools" || !a.Suggested || a.Upstream != "https://ntfy.sh" || len(a.Versions) != 1 {
		t.Fatalf("app = %+v", a)
	}
	v := a.Versions[0]
	if v.Version != "0.1.0-alpha.1" || v.Channel != "alpha" || v.Regulus != ">=0.7.0-beta.4" || v.Yanked ||
		len(v.Images) != 1 || len(v.Permissions) != 1 || v.Permissions[0] != "network.lan" ||
		len(v.Artifact.SHA256) != 64 || v.Artifact.Size != 1515 || !strings.HasSuffix(v.Artifact.URL, "/ntfy_0.1.0-alpha.1.tar.gz") {
		t.Fatalf("version = %+v", v)
	}
}

func TestParseAppsIndexRefuses(t *testing.T) {
	data, _ := appsFixture(t)
	alter := func(from, to string) []byte {
		out := strings.Replace(string(data), from, to, 1)
		if out == string(data) {
			t.Fatalf("the fixture has no %q", from)
		}
		return []byte(out)
	}
	cases := map[string]struct {
		data []byte
		want string
		is   error
	}{
		"unknown format": {data: alter(`"format": 1`, `"format": 2`), want: "format", is: ErrFormat},
		"bad id":         {data: alter(`"id": "ntfy"`, `"id": "Bad_ID"`), want: "bad id"},
		"bad version":    {data: alter(`"version": "0.1.0-alpha.1"`, `"version": "one"`), want: "not a version"},
		"not json":       {data: []byte("{"), want: "not valid JSON"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := ParseAppsIndex(c.data, fixtureNow)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want %q", err, c.want)
			}
			if c.is != nil && !errors.Is(err, c.is) {
				t.Errorf("err = %v, want %v", err, c.is)
			}
		})
	}
	if _, err := ParseAppsIndex(data, fixtureExpires.Add(time.Hour)); !errors.Is(err, ErrExpired) {
		t.Errorf("an expired index: %v", err)
	}
}

func TestAppsCatalogue(t *testing.T) {
	data, _ := appsFixture(t)
	ix, err := ParseAppsIndex(data, fixtureNow)
	if err != nil {
		t.Fatal(err)
	}
	env := hub(t, "0.7.0-beta.4")
	env.InstalledApps = map[string]string{"ntfy": "0.1.0-alpha.1"}

	// An alpha version is offered to a hub on the alpha channel only.
	// It is still listed on stable, with nothing to install and a reason.
	if got := AppsCatalogue(ix, AppsName, update.Stable, env); len(got) != 1 || got[0].Latest != nil || len(got[0].Versions) != 1 || got[0].Versions[0].Compatible || got[0].Versions[0].IncompatibleReason == "" {
		t.Errorf("stable channel: %+v", got)
	}
	got := AppsCatalogue(ix, AppsName, update.Alpha, env)
	if len(got) != 1 || got[0].Latest == nil || *got[0].Latest != "0.1.0-alpha.1" || got[0].Installed == nil || got[0].Installed.Version != "0.1.0-alpha.1" || got[0].Source != AppsName {
		t.Fatalf("alpha channel: %+v", got)
	}
	if !got[0].Versions[0].Compatible || len(got[0].Versions[0].Images) != 1 {
		t.Errorf("version = %+v", got[0].Versions[0])
	}

	// A Regulus older than the range cannot run it, and says why.
	old := hub(t, "0.4.1")
	got = AppsCatalogue(ix, AppsName, update.Alpha, old)
	if len(got) != 1 || got[0].Latest != nil || got[0].Versions[0].Compatible || !strings.Contains(got[0].Versions[0].IncompatibleReason, "needs Regulus") || got[0].Installed != nil {
		t.Fatalf("old hub: %+v", got)
	}

	// A development build runs any version.
	if got := AppsCatalogue(ix, AppsName, update.Alpha, Env{}); len(got) != 1 || got[0].Latest == nil {
		t.Errorf("unknown hub: %+v", got)
	}

	// A yanked version stays listed and cannot be installed.
	yanked := ix
	yanked.Apps = []IndexApp{ix.Apps[0]}
	yanked.Apps[0].Versions = []IndexAppVersion{ix.Apps[0].Versions[0]}
	yanked.Apps[0].Versions[0].Yanked = true
	got = AppsCatalogue(yanked, AppsName, update.Alpha, env)
	if got[0].Latest != nil || got[0].Versions[0].Compatible || !got[0].Versions[0].Yanked || got[0].Versions[0].IncompatibleReason == "" {
		t.Errorf("yanked: %+v", got)
	}
}

// appsService is a Service with the official apps source only, reading the
// index, its bundle and the package from a map.
func appsService(t *testing.T, v Verifier, files map[string][]byte) *Service {
	t.Helper()
	c := &clock{fixtureNow}
	return New(Options{
		AppSources: DefaultAppSources(), Verifier: v, Now: c.Now,
		HubChannel: func(context.Context) update.Channel { return update.Alpha },
		Fetch: func(_ context.Context, url string) ([]byte, error) {
			if b, ok := files[url]; ok {
				return b, nil
			}
			return nil, errors.New("404 " + url)
		},
		Env:           func() Env { return hub(t, "0.7.0-beta.4") },
		InstalledApps: func() map[string]string { return map[string]string{} },
	})
}

func TestTheSignedAppsIndexIsOfferedOnlyFromItsIdentity(t *testing.T) {
	src := DefaultAppSources()[0]
	if src.Signer == officialSigner || !strings.Contains(src.Signer, "Regulus-Apps/.github/workflows/publish-index.yml@refs/heads/main") {
		t.Fatalf("the apps source pins %q", src.Signer)
	}
	good, _ := appsFixture(t)
	v := newVirtualVerifier(t)
	read := func(s *Service) CatalogueJSON {
		cat := s.Catalogue(context.Background())
		// A Service with no plugin source reads the official one too; only the
		// source of apps matters here.
		if len(cat.Sources) != 2 || cat.Sources[1].Type != "apps" || cat.Sources[1].Name != AppsName {
			t.Fatalf("sources = %+v", cat.Sources)
		}
		cat.Sources = cat.Sources[1:]
		return cat
	}

	t.Run("signed by the pinned identity", func(t *testing.T) {
		s := appsService(t, v, map[string][]byte{src.URL: good, src.URL + bundleSuffix: v.sign(t, appsSigner, officialIssuer, good)})
		cat := read(s)
		if cat.Sources[0].State != StateOK || cat.Sources[0].Error != "" || len(cat.Apps) != 1 || cat.Apps[0].ID != "ntfy" || len(cat.Plugins) != 0 {
			t.Fatalf("cat = %+v", cat)
		}
	})
	t.Run("signed by the identity of the plugin index", func(t *testing.T) {
		s := appsService(t, v, map[string][]byte{src.URL: good, src.URL + bundleSuffix: v.sign(t, officialSigner, officialIssuer, good)})
		cat := read(s)
		if cat.Sources[0].State != StateError || !strings.Contains(cat.Sources[0].Error, ErrWrongSigner.Error()) || len(cat.Apps) != 0 {
			t.Fatalf("cat = %+v", cat)
		}
	})
	t.Run("a changed checksum", func(t *testing.T) {
		changed := bytes.Replace(good, []byte(`"size": 1515`), []byte(`"size": 1516`), 1)
		s := appsService(t, v, map[string][]byte{src.URL: changed, src.URL + bundleSuffix: v.sign(t, appsSigner, officialIssuer, good)})
		cat := read(s)
		if cat.Sources[0].State != StateError || !strings.Contains(cat.Sources[0].Error, "signature of the index is not valid") || len(cat.Apps) != 0 {
			t.Fatalf("cat = %+v", cat)
		}
	})
	t.Run("an unsigned index", func(t *testing.T) {
		s := appsService(t, v, map[string][]byte{src.URL: good, src.URL + bundleSuffix: []byte("{}")})
		if cat := read(s); cat.Sources[0].State != StateError || len(cat.Apps) != 0 {
			t.Fatalf("cat = %+v", cat)
		}
	})
}

func TestAnAppPackageIsDownloadedAndChecked(t *testing.T) {
	src := DefaultAppSources()[0]
	index, pkg := appsFixture(t)
	v := newVirtualVerifier(t)
	url := "https://github.com/Stellatinus/Regulus-Apps/releases/download/app/ntfy/v0.1.0-alpha.1/ntfy_0.1.0-alpha.1.tar.gz"
	files := func(p []byte) map[string][]byte {
		return map[string][]byte{src.URL: index, src.URL + bundleSuffix: v.sign(t, appsSigner, officialIssuer, index), url: p}
	}

	t.Run("the real package", func(t *testing.T) {
		s := appsService(t, v, files(pkg))
		for _, version := range []string{"", "0.1.0-alpha.1"} {
			got, err := s.AppPackage(context.Background(), "ntfy", version)
			if err != nil {
				t.Fatalf("version %q: %v", version, err)
			}
			if got.ID != "ntfy" || got.Version != "0.1.0-alpha.1" || got.Source != AppsName || !strings.Contains(got.Manifest, "id: ntfy") || !strings.Contains(got.Manifest, "services:") {
				t.Errorf("package = %+v", got)
			}
		}
	})

	code := func(err error) string {
		var e *Error
		if !errors.As(err, &e) {
			t.Fatalf("err = %v, want a store error", err)
		}
		return e.Code()
	}
	t.Run("refused", func(t *testing.T) {
		tampered := append([]byte{}, pkg...)
		tampered[len(tampered)/2] ^= 0xff
		sameSize := files(tampered)
		cases := map[string]struct {
			files   map[string][]byte
			id, ver string
			code    string
		}{
			"a package of another size":        {files(append(append([]byte{}, pkg...), 0)), "ntfy", "", ErrCodeDownload},
			"a package that does not match":    {sameSize, "ntfy", "", ErrCodeDownload},
			"a package that cannot be fetched": {func() map[string][]byte { m := files(pkg); delete(m, url); return m }(), "ntfy", "", ErrCodeDownload},
			"an app no source offers":          {files(pkg), "nothing", "", ErrCodeAppNotFound},
			"a version that is not offered":    {files(pkg), "ntfy", "9.9.9", ErrCodeVersionNotOffer},
		}
		for name, c := range cases {
			t.Run(name, func(t *testing.T) {
				_, err := appsService(t, v, c.files).AppPackage(context.Background(), c.id, c.ver)
				if err == nil || code(err) != c.code {
					t.Fatalf("err = %v, want code %s", err, c.code)
				}
			})
		}
	})

	t.Run("a package whose manifest is not the one of the app", func(t *testing.T) {
		other := tarball(t, map[string]string{"other/app.yaml": "name: x\n"})
		sum := sha256.Sum256(other)
		idx := bytes.Replace(index, []byte(`"size": 1515`), []byte(`"size": `+itoa(len(other))), 1)
		idx = bytes.Replace(idx, []byte(`"sha256": "d4b3f5ac9ab89bc07b20d555f108b2268105159960c5c38b428db03c9fbb08b1"`), []byte(`"sha256": "`+hex.EncodeToString(sum[:])+`"`), 1)
		m := map[string][]byte{src.URL: idx, src.URL + bundleSuffix: v.sign(t, appsSigner, officialIssuer, idx), url: other}
		_, err := appsService(t, v, m).AppPackage(context.Background(), "ntfy", "")
		if err == nil || code(err) != ErrCodeDownload || !strings.Contains(err.Error(), "ntfy/app.yaml") {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestManifestOfReadsOnlyTheManifestOfTheApp(t *testing.T) {
	if got, err := manifestOf(tarball(t, map[string]string{"ntfy/catalog.yaml": "x", "ntfy/app.yaml": "name: ntfy\n"}), "ntfy"); err != nil || got != "name: ntfy\n" {
		t.Errorf("got %q, %v", got, err)
	}
	if _, err := manifestOf(tarball(t, map[string]string{"ntfy/sub/app.yaml": "x", "../app.yaml": "x"}), "ntfy"); err == nil {
		t.Error("an app.yaml in another place was accepted")
	}
	if _, err := manifestOf(tarball(t, map[string]string{"ntfy/app.yaml": strings.Repeat("a", maxManifest+1)}), "ntfy"); err == nil || !strings.Contains(err.Error(), "larger") {
		t.Errorf("a huge manifest: %v", err)
	}
	if _, err := manifestOf([]byte("not gzip"), "ntfy"); err == nil {
		t.Error("not gzip was accepted")
	}
}

func TestAnAppsSourceNameCannotBeTakenByAPluginSource(t *testing.T) {
	err := ValidateSources([]Source{{Name: AppsName, URL: "https://x/index.json", Trust: TrustCustom, Signer: "s"}})
	if err == nil || !strings.Contains(err.Error(), "used already") {
		t.Errorf("err = %v", err)
	}
}

func tarball(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func itoa(n int) string { return strconv.Itoa(n) }

// The names are the ones appctl of Regulus-Apps writes in the index.
func TestIndexAppVersionQuickDeployFields(t *testing.T) {
	var v IndexAppVersion
	raw := `{"version":"1.0.0","tested":"partial","tested_on":"2026-12-10","quick_deploy":false,"required_inputs":["base_url"]}`
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		t.Fatal(err)
	}
	if v.Tested != "partial" || v.TestedOn != "2026-12-10" || v.QuickDeploy || len(v.RequiredInputs) != 1 {
		t.Fatalf("v = %+v", v)
	}
}
