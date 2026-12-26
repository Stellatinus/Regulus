package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/CodexCircle/Regulus/internal/update"
)

// minimal 1x1 PNG
var testPNG = []byte{
	0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a,
	0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
	0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
	0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4,
	0x89, 0x00, 0x00, 0x00, 0x0a, 0x49, 0x44, 0x41,
	0x54, 0x78, 0x9c, 0x63, 0x00, 0x01, 0x00, 0x00,
	0x05, 0x00, 0x01, 0x0d, 0x0a, 0x2d, 0xb4, 0x00,
	0x00, 0x00, 0x00, 0x49, 0x45, 0x4e, 0x44, 0xae,
	0x42, 0x60, 0x82,
}

func sha256Hex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func TestScreenshotCacheVerificationAndCaps(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok.png":
			_, _ = w.Write(testPNG)
		case "/html":
			_, _ = w.Write([]byte("<html><script>alert(1)</script></html>"))
		case "/big":
			_, _ = w.Write(bytes.Repeat([]byte("A"), MaxScreenshotBytes+10))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cache := NewScreenshotCache(srv.Client())
	cache.AllowHTTP = true

	// Valid PNG with matching SHA-256 succeeds.
	vs, err := cache.Get(context.Background(), "ntfy", 0, AppScreenshot{
		URL:    srv.URL + "/ok.png",
		SHA256: sha256Hex(testPNG),
	})
	if err != nil {
		t.Fatalf("Get valid: %v", err)
	}
	if vs.ContentType != "image/png" || !bytes.Equal(vs.Data, testPNG) {
		t.Fatalf("unexpected screenshot: type=%s len=%d", vs.ContentType, len(vs.Data))
	}

	// Mismatched SHA-256 is refused (SEC-8).
	if _, err := cache.Get(context.Background(), "ntfy", 1, AppScreenshot{
		URL:    srv.URL + "/ok.png",
		SHA256: stringsRepeat("0", 64),
	}); !errors.Is(err, ErrScreenshotMismatch) {
		t.Fatalf("mismatch err = %v, want ErrScreenshotMismatch", err)
	}

	// Non-image content-type is refused even if hash matches.
	htmlBytes := []byte("<html><script>alert(1)</script></html>")
	if _, err := cache.Get(context.Background(), "ntfy", 2, AppScreenshot{
		URL:    srv.URL + "/html",
		SHA256: sha256Hex(htmlBytes),
	}); !errors.Is(err, ErrScreenshotType) {
		t.Fatalf("html err = %v, want ErrScreenshotType", err)
	}

	// Oversized screenshot is refused (ENG-6).
	if _, err := cache.Get(context.Background(), "ntfy", 3, AppScreenshot{
		URL:    srv.URL + "/big",
		SHA256: stringsRepeat("a", 64),
	}); !errors.Is(err, ErrScreenshotTooLarge) {
		t.Fatalf("oversized err = %v, want ErrScreenshotTooLarge", err)
	}

	// Index >= MaxAppScreenshots is refused (ENG-6).
	if _, err := cache.Get(context.Background(), "ntfy", MaxAppScreenshots, AppScreenshot{
		URL:    srv.URL + "/ok.png",
		SHA256: sha256Hex(testPNG),
	}); !errors.Is(err, ErrScreenshotInvalid) {
		t.Fatalf("over count err = %v, want ErrScreenshotInvalid", err)
	}
}

func stringsRepeat(s string, n int) string {
	return string(bytes.Repeat([]byte(s), n))
}

// The sheet of a real index (docs/app-sheet.md of Regulus-Apps): nothing is
// dropped, a screenshot without a checksum is listed as not available, and the
// cap is reported.
func TestSheetOfARealIndexEntry(t *testing.T) {
	var a IndexApp
	shot := `{"url":"https://example.org/a.png","source":"https://example.org/docs","caption":{"en":"c","it":"c"},"alt":{"en":"a","it":"a"}}`
	raw := `{"id":"ntfy","integrated":true,
		"sheet":{"tagline":{"en":"t","it":"t"},"description":{"en":"d","it":"d"},"license":"Apache-2.0",
			"links":{"home":"https://ntfy.sh","docs":"javascript:alert(1)"},"logo":{"file":"icon.svg"},
			"screenshots":[` + strings.Repeat(shot+",", MaxAppScreenshots) + shot + `]},
		"internet":{"runtime":"optional","why":{"en":"w","it":"w"}},
		"access":{"interfaces":[{"kind":"web","name":{"en":"Web","it":"Web"},"provided_by":"upstream","auth":"user"}]},
		"requirements":{"architectures":["arm64"],"memory_mib":256},
		"versions":[{"version":"1.0.0","instructions":[{"en":"i","it":"i"}],"companions":[{"kind":"mobile","rule":"same-minor","name":{"en":"m","it":"m"}}]}]}`
	if err := json.Unmarshal([]byte(raw), &a); err != nil {
		t.Fatal(err)
	}
	got := AppsCatalogue(AppsIndex{Apps: []IndexApp{a}}, "regulus-apps", update.Stable, Env{})[0]
	sv := got.Sheet
	if sv.License != "Apache-2.0" || sv.Links.Home != "https://ntfy.sh" || sv.Links.Docs != "" {
		t.Fatalf("sheet = %+v", sv)
	}
	if len(sv.Screenshots) != MaxAppScreenshots || sv.ScreenshotsTotal != MaxAppScreenshots+1 || !sv.ScreenshotsTruncated {
		t.Fatalf("screenshots = %d of %d, truncated=%t", len(sv.Screenshots), sv.ScreenshotsTotal, sv.ScreenshotsTruncated)
	}
	if s := sv.Screenshots[0]; s.Available || s.Src != "" || s.Alt.IT != "a" || s.Source != "https://example.org/docs" {
		t.Fatalf("screenshot without a checksum = %+v", s)
	}
	if got.Internet.Runtime != "optional" || got.Access.Interfaces[0].ProvidedBy != "upstream" || got.Requirements.MemoryMiB != 256 {
		t.Fatalf("internet, access, requirements = %+v %+v %+v", got.Internet, got.Access, got.Requirements)
	}
	if v := got.Versions[0]; len(v.Instructions) != 1 || len(v.Companions) != 1 {
		t.Fatalf("version = %+v", v)
	}
}
