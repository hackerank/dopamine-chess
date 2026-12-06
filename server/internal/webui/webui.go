// Package webui serves the built React app from an embedded filesystem.
//
// go:embed cannot reach outside this package, so `make build` (and the
// Dockerfile) copies web/dist into ./dist before compiling. Only
// dist/.gitkeep is committed, which keeps `go build` and `go test` working
// before the web app has been built.
package webui

import (
	"bytes"
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"
)

//go:embed all:dist
var embedded embed.FS

// Dist returns the embedded web build, rooted at dist/.
func Dist() fs.FS {
	sub, err := fs.Sub(embedded, "dist")
	if err != nil {
		// fs.Sub only fails for an invalid path name, and "dist" is valid.
		panic("webui: " + err.Error())
	}
	return sub
}

const (
	// Vite puts content-hashed bundles under /assets/: a new build means a new
	// file name, so browsers can keep them forever.
	cacheImmutable = "public, max-age=31536000, immutable"
	// index.html points at the current bundles, so browsers must revalidate it.
	cacheNoCache = "no-cache"
	// Other files (piece SVGs, favicon) are not hashed: cache them briefly.
	cacheShort = "public, max-age=3600"
)

// Handler serves files from fsys. Paths that don't match a file get
// index.html, so client-side routes work on reload. A missing file under
// /assets/ is a real 404: answering with HTML would only hide the problem.
func Handler(fsys fs.FS) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if name == "" {
			name = "index.html"
		}

		if data, err := fs.ReadFile(fsys, name); err == nil {
			serve(w, r, name, data)
			return
		}

		if strings.HasPrefix(name, "assets/") {
			http.NotFound(w, r)
			return
		}

		index, err := fs.ReadFile(fsys, "index.html")
		if err != nil {
			http.Error(w, "web app not built: index.html is missing (run `make build`)",
				http.StatusServiceUnavailable)
			return
		}
		serve(w, r, "index.html", index)
	})
}

func serve(w http.ResponseWriter, r *http.Request, name string, data []byte) {
	w.Header().Set("Cache-Control", cacheControl(name))
	// ServeContent sets Content-Type from the extension and handles HEAD and Range.
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(data))
}

func cacheControl(name string) string {
	switch {
	case name == "index.html":
		return cacheNoCache
	case strings.HasPrefix(name, "assets/"):
		return cacheImmutable
	default:
		return cacheShort
	}
}
