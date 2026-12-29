package hub

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/store"
)

type fakeSheetStore struct {
	cat  store.CatalogueJSON
	meta map[string][]store.AppScreenshot
}

func (f *fakeSheetStore) Catalogue(_ context.Context) store.CatalogueJSON {
	return f.cat
}

func (f *fakeSheetStore) AppScreenshot(_ context.Context, id string, idx int) (store.AppScreenshot, bool) {
	list := f.meta[id]
	if idx < 0 || idx >= len(list) {
		return store.AppScreenshot{}, false
	}
	return list[idx], true
}

func TestStoreAppSheetAndVerifiedScreenshotOrigin(t *testing.T) {
	t.Parallel()
	pngBytes := []byte{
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
	sum := sha256.Sum256(pngBytes)
	validHex := hex.EncodeToString(sum[:])

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(pngBytes)
	}))
	defer upstream.Close()

	fs := &fakeSheetStore{
		cat: store.CatalogueJSON{
			Apps: []store.AppJSON{
				{
					ID:         "ntfy",
					Title:      store.Text{EN: "ntfy", IT: "ntfy"},
					Integrated: true,
					Sheet: &store.AppSheetView{
						Tagline: store.Text{EN: "Push notifications", IT: "Notifiche push"},
						Screenshots: []store.AppScreenshotView{
							{Index: 0, Available: true, Src: "/api/store/apps/ntfy/screenshots/0"},
						},
					},
				},
			},
		},
		meta: map[string][]store.AppScreenshot{
			"ntfy": {
				{URL: upstream.URL + "/ok.png", SHA256: validHex},
				{URL: upstream.URL + "/bad.png", SHA256: strings.Repeat("0", 64)},
			},
		},
	}

	cache := store.NewScreenshotCache(upstream.Client())
	cache.AllowHTTP = true

	h := startRemoteHub(t)
	ctx := context.Background()
	_, session, _, err := h.auth.Setup(ctx, h.auth.SetupToken(), "admin", "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	handler := NewHandler(Deps{
		UI:                  fstest.MapFS{},
		Log:                 quiet(),
		Auth:                h.auth,
		Store:               fs,
		StoreAppScreenshots: fs,
		Screenshots:         cache,
	})

	// Detail endpoint returns hub-origin src and never leaks the upstream URL.
	req := httptest.NewRequest(http.MethodGet, "/api/store/apps/ntfy", nil)
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: session})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/store/apps/ntfy = %d %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), upstream.URL) {
		t.Fatal("app detail leaked upstream third-party screenshot URL")
	}

	// Verified screenshot is served from hub's own origin.
	sreq := httptest.NewRequest(http.MethodGet, "/api/store/apps/ntfy/screenshots/0", nil)
	sreq.AddCookie(&http.Cookie{Name: auth.CookieName, Value: session})
	srec := httptest.NewRecorder()
	handler.ServeHTTP(srec, sreq)
	if srec.Code != http.StatusOK || !bytes.Equal(srec.Body.Bytes(), pngBytes) {
		t.Fatalf("GET screenshot 0 = %d len=%d", srec.Code, srec.Body.Len())
	}

	// Tampered/mismatched screenshot returns 404.
	breq := httptest.NewRequest(http.MethodGet, "/api/store/apps/ntfy/screenshots/1", nil)
	breq.AddCookie(&http.Cookie{Name: auth.CookieName, Value: session})
	brec := httptest.NewRecorder()
	handler.ServeHTTP(brec, breq)
	if brec.Code != http.StatusNotFound {
		t.Fatalf("GET bad screenshot = %d, want 404", brec.Code)
	}
}
