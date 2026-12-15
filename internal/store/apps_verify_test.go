package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CodexCircle/Regulus/internal/update"
)

func TestAppVerifierChecksSignatureAntiRollbackAndPackage(t *testing.T) {
	index, pkg := appsFixture(t)
	v := newVirtualVerifier(t)
	signed := v.sign(t, appsSigner, officialIssuer, index)

	stageAndVerify := func(t *testing.T, dataDir, stateDir string, now time.Time, ix, bundle, pkgTGZ []byte, version string) (string, string, error) {
		t.Helper()
		if err := StageApp(dataDir, "ntfy", "0.1.0-alpha.1", ix, bundle, pkgTGZ); err != nil {
			t.Fatal(err)
		}
		av := &AppVerifier{
			DataDir:  dataDir,
			StateDir: stateDir,
			Verifier: v,
			Version:  version,
			Now:      func() time.Time { return now },
		}
		return av.VerifyStagedApp(context.Background(), AppsName, "ntfy", "0.1.0-alpha.1")
	}

	t.Run("accepts a valid staged app and records issued_at", func(t *testing.T) {
		dataDir, stateDir := t.TempDir(), t.TempDir()
		manifest, code, err := stageAndVerify(t, dataDir, stateDir, fixtureNow, index, signed, pkg, "0.7.0-beta.4")
		if err != nil || code != "" || !strings.Contains(manifest, "id: ntfy") {
			t.Fatalf("got manifest=%d code=%q err=%v", len(manifest), code, err)
		}
		av := &AppVerifier{StateDir: stateDir}
		if got := av.lastIssued(AppsName); !got.Equal(fixtureIssued) {
			t.Errorf("lastIssued = %v, want %v", got, fixtureIssued)
		}
	})

	t.Run("refuses a package with one changed byte (same size)", func(t *testing.T) {
		tampered := append([]byte{}, pkg...)
		tampered[len(tampered)/2] ^= 0xff
		_, code, err := stageAndVerify(t, t.TempDir(), t.TempDir(), fixtureNow, index, signed, tampered, "0.7.0-beta.4")
		if err == nil || code != CodeChecksum {
			t.Fatalf("got code=%q err=%v, want %s", code, err, CodeChecksum)
		}
	})

	t.Run("refuses a package with a different size", func(t *testing.T) {
		longer := append(append([]byte{}, pkg...), 0)
		_, code, err := stageAndVerify(t, t.TempDir(), t.TempDir(), fixtureNow, index, signed, longer, "0.7.0-beta.4")
		if err == nil || code != CodeChecksum {
			t.Fatalf("got code=%q err=%v, want %s", code, err, CodeChecksum)
		}
	})

	t.Run("refuses a signature made by the wrong identity", func(t *testing.T) {
		wrongSig := v.sign(t, officialSigner, officialIssuer, index)
		_, code, err := stageAndVerify(t, t.TempDir(), t.TempDir(), fixtureNow, index, wrongSig, pkg, "0.7.0-beta.4")
		if err == nil || code != CodeNotVerified {
			t.Fatalf("got code=%q err=%v, want %s", code, err, CodeNotVerified)
		}
	})

	t.Run("refuses an index older than the last accepted one", func(t *testing.T) {
		dataDir, stateDir := t.TempDir(), t.TempDir()
		if _, code, err := stageAndVerify(t, dataDir, stateDir, fixtureNow, index, signed, pkg, "0.7.0-beta.4"); err != nil {
			t.Fatalf("initial verify: code=%q err=%v", code, err)
		}
		older := []byte(strings.Replace(string(index), `"issued_at": "2026-12-01T09:00:00Z"`, `"issued_at": "2026-11-28T09:00:00Z"`, 1))
		olderSig := v.sign(t, appsSigner, officialIssuer, older)
		_, code, err := stageAndVerify(t, dataDir, stateDir, fixtureNow, older, olderSig, pkg, "0.7.0-beta.4")
		if err == nil || code != CodeNotVerified || !strings.Contains(err.Error(), "older") {
			t.Fatalf("got code=%q err=%v, want older/%s", code, err, CodeNotVerified)
		}
	})

	t.Run("refuses an expired index", func(t *testing.T) {
		_, code, err := stageAndVerify(t, t.TempDir(), t.TempDir(), fixtureExpires.Add(time.Hour), index, signed, pkg, "0.7.0-beta.4")
		if err == nil || code != CodeNotVerified || !strings.Contains(err.Error(), "expired") {
			t.Fatalf("got code=%q err=%v, want expired/%s", code, err, CodeNotVerified)
		}
	})

	t.Run("refuses a yanked version", func(t *testing.T) {
		yanked := []byte(strings.Replace(string(index), `"yanked": false`, `"yanked": true`, 1))
		yankedSig := v.sign(t, appsSigner, officialIssuer, yanked)
		_, code, err := stageAndVerify(t, t.TempDir(), t.TempDir(), fixtureNow, yanked, yankedSig, pkg, "0.7.0-beta.4")
		if err == nil || code != CodeYanked {
			t.Fatalf("got code=%q err=%v, want %s", code, err, CodeYanked)
		}
	})

	t.Run("refuses a swapped staged file between hub and helper", func(t *testing.T) {
		dataDir, stateDir := t.TempDir(), t.TempDir()
		if err := StageApp(dataDir, "ntfy", "0.1.0-alpha.1", index, signed, pkg); err != nil {
			t.Fatal(err)
		}
		other := tarball(t, map[string]string{"other/app.yaml": "name: x\n"})
		sum := sha256.Sum256(other)
		altIndex := []byte(strings.Replace(string(index), `"size": 1515`, `"size": `+itoa(len(other)), 1))
		altIndex = []byte(strings.Replace(string(altIndex), `"sha256": "d4b3f5ac9ab89bc07b20d555f108b2268105159960c5c38b428db03c9fbb08b1"`, `"sha256": "`+hex.EncodeToString(sum[:])+`"`, 1))
		if err := os.WriteFile(filepath.Join(appStagedDir(dataDir, "ntfy", "0.1.0-alpha.1"), stagedIndex), altIndex, 0o600); err != nil {
			t.Fatal(err)
		}
		av := &AppVerifier{DataDir: dataDir, StateDir: stateDir, Verifier: v, Version: "0.7.0-beta.4", Now: func() time.Time { return fixtureNow }}
		_, code, err := av.VerifyStagedApp(context.Background(), AppsName, "ntfy", "0.1.0-alpha.1")
		if err == nil || code != CodeNotVerified {
			t.Fatalf("got code=%q err=%v, want %s", code, err, CodeNotVerified)
		}
	})
}

func TestAppsCatalogueFleetInstallationsAndUpdatePolicy(t *testing.T) {
	data, _ := appsFixture(t)
	withConfirm := []byte(strings.Replace(string(data), `"yanked": false`, `"yanked": false, "update": {"confirm": true}`, 1))
	ix, err := ParseAppsIndex(withConfirm, fixtureNow)
	if err != nil {
		t.Fatal(err)
	}
	env := hub(t, "0.7.0-beta.4")
	env.InstalledAppsFleet = map[string][]InstalledAppNode{
		"ntfy": {{Node: "node-1", Name: "test-3", Version: "0.1.0-alpha.1", ConfirmUpdate: true}},
	}
	got := AppsCatalogue(ix, AppsName, update.Alpha, env)
	if len(got) != 1 || len(got[0].Installations) != 1 {
		t.Fatalf("got = %+v", got)
	}
	if got[0].Installations[0].Name != "test-3" || !got[0].Installations[0].ConfirmUpdate {
		t.Errorf("installations = %+v", got[0].Installations)
	}
	if got[0].Installed == nil || got[0].Installed.Version != "0.1.0-alpha.1" {
		t.Errorf("installed = %+v", got[0].Installed)
	}
	if got[0].Versions[0].Update == nil || !got[0].Versions[0].Update.Confirm {
		t.Errorf("update policy = %+v", got[0].Versions[0].Update)
	}

	// Service.Catalogue propagates AppNodes and InstalledAppsFleet and AppCatalogInfo.
	src := DefaultAppSources()[0]
	v := newVirtualVerifier(t)
	files := map[string][]byte{src.URL: withConfirm, src.URL + bundleSuffix: v.sign(t, appsSigner, officialIssuer, withConfirm)}
	c := &clock{fixtureNow}
	s := New(Options{
		AppSources: DefaultAppSources(),
		Verifier:   v,
		Now:        c.Now,
		HubChannel: func(context.Context) update.Channel { return update.Alpha },
		Fetch: func(_ context.Context, url string) ([]byte, error) {
			if b, ok := files[url]; ok {
				return b, nil
			}
			return nil, os.ErrNotExist
		},
		Env: func() Env { return hub(t, "0.7.0-beta.4") },
		InstalledAppsFleet: func(context.Context) AppInstallSummary {
			return AppInstallSummary{
				ByApp:        env.InstalledAppsFleet,
				ReadyNodes:   2,
				UnknownNodes: []string{"node-offline"},
			}
		},
	})
	cat := s.Catalogue(context.Background())
	if cat.AppNodes == nil || cat.AppNodes.Ready != 2 || len(cat.AppNodes.Unknown) != 1 || cat.AppNodes.Unknown[0] != "node-offline" {
		t.Fatalf("app_nodes = %+v", cat.AppNodes)
	}
	if len(cat.Apps) != 1 || len(cat.Apps[0].Installations) != 1 || cat.Apps[0].Installations[0].Node != "node-1" {
		t.Fatalf("apps = %+v", cat.Apps)
	}
	info, ok := s.AppCatalogInfo(context.Background(), "ntfy")
	if !ok || info.Latest != "0.1.0-alpha.1" || !info.AuthorConfirm || !info.VersionConfirm["0.1.0-alpha.1"] {
		t.Fatalf("AppCatalogInfo = %+v, ok=%v", info, ok)
	}
}
