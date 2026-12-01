package hub

import (
	"bytes"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"
	"time"
)

// compressedExt are the files of the dashboard that the build writes a
// compressed copy of (dashboard/vite.config.ts): the fonts and images are
// compressed already.
var compressedExt = map[string]bool{".js": true, ".css": true, ".html": true, ".svg": true, ".json": true}

// staticHandler serves the embedded dashboard. The build writes a brotli and a
// gzip copy of every script, style sheet and page next to the file (`app.js.br`,
// `app.js.gz`); the hub sends the one the browser accepts and the original
// otherwise, so nothing is compressed at run time, which matters on a small
// machine (#602). Everything else is http.FileServerFS as before.
func staticHandler(ui fs.FS) http.Handler {
	plain := http.FileServerFS(ui)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := path.Clean("/" + r.URL.Path)[1:]
		if name == "" {
			name = "index.html"
		}
		ext := path.Ext(name)
		if !compressedExt[ext] {
			plain.ServeHTTP(w, r)
			return
		}
		// The answer depends on the header whether or not it is compressed.
		w.Header().Add("Vary", "Accept-Encoding")
		for _, enc := range []struct{ token, suffix string }{{"br", ".br"}, {"gzip", ".gz"}} {
			if !acceptsEncoding(r.Header.Get("Accept-Encoding"), enc.token) {
				continue
			}
			data, err := fs.ReadFile(ui, name+enc.suffix)
			if err != nil {
				continue
			}
			if ct := mime.TypeByExtension(ext); ct != "" {
				w.Header().Set("Content-Type", ct)
			}
			w.Header().Set("Content-Encoding", enc.token)
			http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(data))
			return
		}
		// "/" and "/index.html" go through the file server, which redirects the
		// second to the first.
		plain.ServeHTTP(w, r)
	})
}

// acceptsEncoding reports whether an Accept-Encoding header allows a coding:
// it is listed (or * is) and its q is not 0.
func acceptsEncoding(header, coding string) bool {
	for _, part := range strings.Split(header, ",") {
		token, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		token = strings.ToLower(strings.TrimSpace(token))
		if token != coding && token != "*" {
			continue
		}
		q := strings.ReplaceAll(strings.ToLower(params), " ", "")
		if strings.HasPrefix(q, "q=0") && strings.Trim(strings.TrimPrefix(q, "q=0"), ".0") == "" {
			continue
		}
		return true
	}
	return false
}
