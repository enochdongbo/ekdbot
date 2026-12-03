package website

import (
	"bytes"
	"embed"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"
	"time"
)

//go:embed all:public
var embeddedAssets embed.FS

type handler struct {
	files fs.FS
}

func New() (http.Handler, error) {
	files, err := fs.Sub(embeddedAssets, "public")
	if err != nil {
		return nil, err
	}
	return NewWithFS(files), nil
}

func NewWithFS(files fs.FS) http.Handler {
	return handler{files: files}
}

func (h handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if r.URL.Path != "/" && strings.HasSuffix(r.URL.Path, "/") {
		target := strings.TrimRight(r.URL.Path, "/")
		if r.URL.RawQuery != "" {
			target += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, target, http.StatusPermanentRedirect)
		return
	}

	relativePath := strings.TrimPrefix(r.URL.Path, "/")
	if relativePath != "" && (!fs.ValidPath(relativePath) || strings.Contains(relativePath, "\\")) {
		http.NotFound(w, r)
		return
	}
	relativePath = path.Clean(relativePath)
	if relativePath == "." {
		relativePath = ""
	}

	if relativePath != "" {
		if body, err := fs.ReadFile(h.files, path.Join("assets", relativePath)); err == nil {
			serve(w, r, relativePath, body, false)
			return
		}
	}
	if body, ok := h.readPage(relativePath); ok {
		serve(w, r, pageFileName(relativePath), body, true)
		return
	}
	if relativePath == "" {
		http.NotFound(w, r)
		return
	}
	if !strings.Contains(path.Base(relativePath), ".") {
		if body, err := fs.ReadFile(h.files, "pages/index.html"); err == nil {
			serve(w, r, "index.html", body, true)
			return
		}
	}
	http.NotFound(w, r)
}

func (h handler) readPage(name string) ([]byte, bool) {
	if name == "" {
		body, err := fs.ReadFile(h.files, "pages/index.html")
		return body, err == nil
	}
	if !strings.Contains(path.Base(name), ".") {
		body, err := fs.ReadFile(h.files, path.Join("pages", name, "index.html"))
		if err == nil {
			return body, true
		}
	}
	body, err := fs.ReadFile(h.files, path.Join("pages", name))
	return body, err == nil
}

func pageFileName(name string) string {
	if name == "" {
		return "index.html"
	}
	if !strings.Contains(path.Base(name), ".") {
		return path.Join(name, "index.html")
	}
	return name
}

func serve(w http.ResponseWriter, r *http.Request, name string, body []byte, isPage bool) {
	contentType := mime.TypeByExtension(strings.ToLower(path.Ext(name)))
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if isPage {
		w.Header().Set("Cache-Control", "no-cache")
	} else if strings.HasPrefix(name, "_app/immutable/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "public, max-age=3600")
	}
	http.ServeContent(w, r, path.Base(name), time.Time{}, bytes.NewReader(body))
}
