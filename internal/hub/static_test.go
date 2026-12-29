package hub

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"
)

func TestStaticHandlerServesThePrecompressedCopyTheBrowserAccepts(t *testing.T) {
	t.Parallel()
	ui := fstest.MapFS{
		"index.html":       {Data: []byte("<html>plain</html>")},
		"index.html.br":    {Data: []byte("BR-INDEX")},
		"assets/app.js":    {Data: []byte("plain js")},
		"assets/app.js.br": {Data: []byte("BR-JS")},
		"assets/app.js.gz": {Data: []byte("GZ-JS")},
		"assets/app.css":   {Data: []byte("plain css")},
		"assets/f.woff2":   {Data: []byte("font")},
	}
	h := staticHandler(ui)
	get := func(target, accept string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, target, nil)
		if accept != "" {
			req.Header.Set("Accept-Encoding", accept)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	for _, c := range []struct {
		name, target, accept, body, enc, ctype string
	}{
		{"brotli preferred", "/assets/app.js", "gzip, deflate, br", "BR-JS", "br", "text/javascript"},
		{"gzip when no brotli", "/assets/app.js", "gzip", "GZ-JS", "gzip", "text/javascript"},
		{"plain without the header", "/assets/app.js", "", "plain js", "", ""},
		{"plain when q is 0", "/assets/app.js", "br;q=0, gzip;q=0", "plain js", "", ""},
		{"plain when no compressed copy exists", "/assets/app.css", "br, gzip", "plain css", "", ""},
		{"the page at /", "/", "br", "BR-INDEX", "br", "text/html"},
		{"a font is never touched", "/assets/f.woff2", "br, gzip", "font", "", ""},
	} {
		rec := get(c.target, c.accept)
		body, _ := io.ReadAll(rec.Body)
		if rec.Code != http.StatusOK || string(body) != c.body || rec.Header().Get("Content-Encoding") != c.enc {
			t.Errorf("%s: %d %q (Content-Encoding %q), want %q (%q)", c.name, rec.Code, body, rec.Header().Get("Content-Encoding"), c.body, c.enc)
		}
		if c.ctype != "" && !startsWith(rec.Header().Get("Content-Type"), c.ctype) {
			t.Errorf("%s: Content-Type %q, want %s", c.name, rec.Header().Get("Content-Type"), c.ctype)
		}
	}
	if rec := get("/assets/app.js", "br"); rec.Header().Get("Vary") != "Accept-Encoding" {
		t.Errorf("Vary = %q", rec.Header().Get("Vary"))
	}
	if rec := get("/assets/missing.js", "br"); rec.Code != http.StatusNotFound {
		t.Errorf("missing file: %d", rec.Code)
	}
}

func startsWith(s, p string) bool { return len(s) >= len(p) && s[:len(p)] == p }
