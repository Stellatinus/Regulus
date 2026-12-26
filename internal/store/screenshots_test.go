package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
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
