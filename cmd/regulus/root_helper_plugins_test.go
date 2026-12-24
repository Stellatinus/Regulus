package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"time"

	"github.com/CodexCircle/Regulus/internal/roothelper"
	"github.com/CodexCircle/Regulus/internal/store"
)

type acceptSignature struct{ identity string }

func (a *acceptSignature) Verify(_ context.Context, _, _ []byte, identity, _ string) error {
	a.identity = identity
	return nil
}

// stageDemo leaves in dataDir what the hub stages before it asks the helper.
func stageDemo(t *testing.T, dataDir string) {
	t.Helper()
	var pkg bytes.Buffer
	gz := gzip.NewWriter(&pkg)
	tw := tar.NewWriter(gz)
	// No entry for ui/: the helper creates it on its own.
	for name, body := range map[string]string{
		"demo/plugin.yaml": "id: demo\nversion: 0.1.0\nname: Demo\napi: 1\ncomponents:\n  ui:\n    module: ui/demo.js\n",
		"demo/ui/demo.js":  "export {}",
	} {
		if err := tw.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(body))}); err != nil {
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
	sum := sha256.Sum256(pkg.Bytes())
	index, err := json.Marshal(store.Index{
		Format: 1, Source: "mine", IssuedAt: time.Now().Add(-time.Hour), Expires: time.Now().Add(time.Hour),
		Plugins: []store.IndexPlugin{{ID: "demo", Name: "Demo", Versions: []store.IndexVersion{{
			Version: "0.1.0", API: 1,
			Artifacts: []store.Artifact{{OS: runtime.GOOS, Arch: runtime.GOARCH, URL: "https://example.org/demo.tar.gz",
				SHA256: hex.EncodeToString(sum[:]), Size: int64(pkg.Len())}},
		}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(store.StageDir(dataDir), "demo_0.1.0")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"index.json": index, "index.json.sigstore.json": []byte("{}"), "package.tar.gz": pkg.Bytes()} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// The wiring of `regulus root-helper`: the data directory, the plugins
// directory and a custom source come from the hub's files, and what is
// installed is readable by the hub although the unit has UMask=0077.
func TestRootHelperPluginWiring(t *testing.T) {
	root := t.TempDir()
	data, plugins := filepath.Join(root, "custom-data"), filepath.Join(root, "custom", "plugins")
	configFile, envFile := filepath.Join(root, "config.yaml"), filepath.Join(root, "regulus.env")
	for path, body := range map[string]string{
		configFile: "data_dir: " + data + "\nplugin_sources:\n  - name: mine\n    trust: custom\n    url: https://example.org/index.json\n    signer: https://github.com/me/repo/.github/workflows/release.yml@refs/heads/main\n",
		envFile:    "REGULUS_PLUGINS_DIR=" + plugins + "\n",
	} {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, 0o640); err != nil {
			t.Fatal(err)
		}
	}
	stageDemo(t, data)

	cfg := pluginHelper{
		configFile: configFile, envFile: envFile, ownerUID: os.Getuid(),
		dataDir: filepath.Join(root, "unused"), pluginsDir: filepath.Join(root, "unused"), stateDir: filepath.Join(root, "state"),
	}.config()
	verifier := &acceptSignature{}
	cfg.Verifier = verifier
	sock := filepath.Join(root, "h.sock")
	srv := roothelper.NewServer(roothelper.Options{SocketPath: sock, AllowedUIDs: []uint32{uint32(os.Getuid())}})
	store.RegisterHelperOps(srv, cfg)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = srv.ListenAndServe(ctx) }()
	for deadline := time.Now().Add(2 * time.Second); !roothelper.Available(sock) && time.Now().Before(deadline); {
		time.Sleep(10 * time.Millisecond)
	}

	old := syscall.Umask(0o077)
	defer syscall.Umask(old)
	call := func() roothelper.Response {
		t.Helper()
		resp, err := roothelper.NewClient(sock).Call(ctx, store.OpPluginInstall, "demo", store.HelperArgs{Version: "0.1.0", Source: "mine"})
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	if resp := call(); !resp.OK {
		t.Fatalf("install = %+v", resp)
	}
	if verifier.identity == "" {
		t.Error("the signer of the custom source was not checked")
	}
	for _, p := range []string{filepath.Dir(plugins), plugins, plugins + "/demo", plugins + "/demo/0.1.0", plugins + "/demo/0.1.0/ui",
		plugins + "/demo/0.1.0/plugin.yaml", plugins + "/demo/0.1.0/ui/demo.js", plugins + "/demo/source.json"} {
		info, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		want := os.FileMode(0o644)
		if info.IsDir() {
			want = 0o755
		}
		if info.Mode().Perm() != want {
			t.Errorf("%s has mode %o, want %o", p, info.Mode().Perm(), want)
		}
	}

	// A configuration that somebody else can write is not believed.
	if err := os.Chmod(configFile, 0o666); err != nil {
		t.Fatal(err)
	}
	if resp := call(); resp.OK || resp.Code != roothelper.CodeOperationFailed {
		t.Fatalf("writable configuration: %+v", resp)
	}
}
