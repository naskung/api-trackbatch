package web

import (
	"bytes"
	"errors"
	"io"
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
	"frame-src 'none'; " +
	"object-src 'none'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'"

type FlutterApp struct {
	Dir      string
	NotReady http.Handler
	Head     []byte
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
			a.serve(w, r, name, info, file)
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
	a.serve(w, r, "index.html", info, index)
}

func (a *FlutterApp) serve(w http.ResponseWriter, r *http.Request, name string, info fs.FileInfo, file io.ReadSeeker) {
	if name == "index.html" && len(a.Head) > 0 {
		page, err := io.ReadAll(file)
		if err != nil {
			a.NotReady.ServeHTTP(w, r)
			return
		}
		file = bytes.NewReader(bytes.Replace(page, []byte("</head>"), append(bytes.Clone(a.Head), "</head>"...), 1))
	}
	setAppHeaders(w)
	http.ServeContent(w, r, name, info.ModTime(), file)
}

func setAppHeaders(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Cache-Control", "no-cache")
	h.Set("Content-Security-Policy", appContentSecurityPolicy)
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Frame-Options", "DENY")
}
