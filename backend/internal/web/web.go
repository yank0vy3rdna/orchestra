// Package web serves the statically exported Next.js UI embedded in the binary.
package web

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

//go:embed all:dist
var dist embed.FS

// Handler serves the UI. Next.js static export (trailingSlash) produces
// /<route>/index.html; unknown paths fall back to the root index.
func Handler() http.Handler {
	sub, _ := fs.Sub(dist, "dist")
	files := http.FileServer(http.FS(sub))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if p == "" || p == "." {
			p = "index.html"
		}
		if st, err := fs.Stat(sub, p); err == nil && st.IsDir() {
			p = path.Join(p, "index.html")
		}
		if _, err := fs.Stat(sub, p); err != nil {
			if _, err := fs.Stat(sub, p+".html"); err == nil {
				r.URL.Path = "/" + p + ".html"
			} else {
				r.URL.Path = "/"
			}
		}
		if strings.HasPrefix(r.URL.Path, "/_next/static/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		files.ServeHTTP(w, r)
	})
}
