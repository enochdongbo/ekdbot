package website

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"
)

func TestHandlerServesAssetsAndApplicationFallback(t *testing.T) {
	t.Parallel()

	handler := NewWithFS(fstest.MapFS{
		"pages/index.html":                       &fstest.MapFile{Data: []byte("<html>app</html>")},
		"pages/about/index.html":                 &fstest.MapFile{Data: []byte("<html>about</html>")},
		"assets/favicon.ico":                     &fstest.MapFile{Data: []byte("icon")},
		"assets/_app/immutable/entry.js":         &fstest.MapFile{Data: []byte("export {};")},
		"assets/_app/immutable/chunks/shared.js": &fstest.MapFile{Data: []byte("export {};")},
	})
	tests := []struct {
		name       string
		path       string
		wantStatus int
		wantBody   string
	}{
		{name: "root", path: "/", wantStatus: http.StatusOK, wantBody: "<html>app</html>"},
		{name: "prerendered page", path: "/about", wantStatus: http.StatusOK, wantBody: "<html>about</html>"},
		{name: "client route", path: "/tasks/active", wantStatus: http.StatusOK, wantBody: "<html>app</html>"},
		{name: "static asset", path: "/favicon.ico", wantStatus: http.StatusOK, wantBody: "icon"},
		{name: "missing asset", path: "/missing.js", wantStatus: http.StatusNotFound, wantBody: "404 page not found\n"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, test.path, nil))
			if response.Code != test.wantStatus || response.Body.String() != test.wantBody {
				t.Fatalf("got status %d and body %q, want %d and %q",
					response.Code, response.Body.String(), test.wantStatus, test.wantBody)
			}
		})
	}
}

func TestHandlerRejectsUnsafePathsAndMethods(t *testing.T) {
	t.Parallel()
	handler := NewWithFS(fstest.MapFS{"pages/index.html": &fstest.MapFile{Data: []byte("app")}})

	for _, request := range []*http.Request{
		httptest.NewRequest(http.MethodGet, "/%2e%2e/secret", nil),
		httptest.NewRequest(http.MethodPost, "/", nil),
	} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusNotFound && response.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s %s returned %d", request.Method, request.URL.Path, response.Code)
		}
	}
}

func TestHandlerRedirectsTrailingSlash(t *testing.T) {
	t.Parallel()
	handler := NewWithFS(fstest.MapFS{"pages/index.html": &fstest.MapFile{Data: []byte("app")}})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/tasks/?source=campaign", nil))

	if response.Code != http.StatusPermanentRedirect || response.Header().Get("Location") != "/tasks?source=campaign" {
		t.Fatalf("got status %d and location %q", response.Code, response.Header().Get("Location"))
	}
}
