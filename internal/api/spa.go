package api

import (
	"io/fs"
	"net/http"
	"path"
	"strings"
)

// spa serves files from fsys, and index.html for any path that is not a file,
// so the client's own routes load the app.
func spa(fsys fs.FS) http.HandlerFunc {
	files := http.FileServerFS(fsys)
	return func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if info, err := fs.Stat(fsys, name); err != nil || info.IsDir() {
			http.ServeFileFS(w, r, fsys, "index.html")
			return
		}
		files.ServeHTTP(w, r)
	}
}
