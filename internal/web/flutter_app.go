package web

import (
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path"
	"strings"
)

const appContentSecurityPolicy = "default-src 'self'; " +
	"script-src 'self' 'wasm-unsafe-eval'; " +
	"style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' data: blob:; " +
	"font-src 'self' data: https://fonts.gstatic.com; " +
	"connect-src 'self' https://fonts.gstatic.com; " +
	"worker-src 'self' blob:; " +
	"frame-src 'self'; " +
	"object-src 'none'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'"

type FlutterApp struct {
	Dir      string
	NotReady http.Handler
}

func (a *FlutterApp) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rel := strings.TrimPrefix(r.URL.Path, "/track/")
	name := strings.TrimPrefix(path.Clean("/"+rel), "/")
	if name == "" {
		name = "index.html"
	}
	if strings.ContainsAny(name, `\:`) || !fs.ValidPath(name) {
		http.NotFound(w, r)
		return
	}

	root, err := os.OpenRoot(a.Dir)
	if err != nil {
		a.NotReady.ServeHTTP(w, r)
		return
	}
	defer root.Close()

	file, err := root.Open(name)
	if err == nil {
		if info, statErr := file.Stat(); statErr == nil && !info.IsDir() {
			defer file.Close()
			setAppHeaders(w)
			http.ServeContent(w, r, name, info.ModTime(), file)
			return
		}
		file.Close()
	} else if !errors.Is(err, fs.ErrNotExist) {
		http.NotFound(w, r)
		return
	}

	if path.Ext(name) != "" {
		http.NotFound(w, r)
		return
	}
	index, err := root.Open("index.html")
	if err != nil {
		a.NotReady.ServeHTTP(w, r)
		return
	}
	defer index.Close()
	info, err := index.Stat()
	if err != nil {
		a.NotReady.ServeHTTP(w, r)
		return
	}
	setAppHeaders(w)
	http.ServeContent(w, r, "index.html", info.ModTime(), index)
}

func setAppHeaders(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Cache-Control", "no-cache")
	h.Set("Content-Security-Policy", appContentSecurityPolicy)
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Frame-Options", "DENY")
}
