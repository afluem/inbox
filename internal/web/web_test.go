package web

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestHandler(t *testing.T) {
	built := fstest.MapFS{
		"index.html":      {Data: []byte("<title>Inbox</title>")},
		"icon.svg":        {Data: []byte("<svg/>")},
		"assets/app-1.js": {Data: []byte("app()")},
		".gitkeep":        {Data: []byte("kept")},
		"assets/.gitkeep": {Data: []byte("kept")},
	}
	for name, tt := range map[string]struct {
		files             fstest.MapFS
		method, path      string
		status            int
		contains, caching string
	}{
		"page":              {built, "GET", "/", 200, "<title>", "no-cache"},
		"route":             {built, "GET", "/inboxes/support@example.com", 200, "<title>", "no-cache"},
		"index by name":     {built, "GET", "/index.html", 200, "<title>", "no-cache"},
		"file":              {built, "GET", "/icon.svg", 200, "<svg/>", ""},
		"asset":             {built, "GET", "/assets/app-1.js", 200, "app()", "public, max-age=31536000, immutable"},
		"asset of old page": {built, "GET", "/assets/app-0.js", 404, "not found", ""},
		"directory":         {built, "GET", "/assets", 200, "<title>", "no-cache"},
		"dot file":          {built, "GET", "/.gitkeep", 200, "<title>", "no-cache"},
		"outside":           {built, "GET", "/../web.go", 200, "<title>", "no-cache"},
		"write":             {built, "POST", "/", 405, "not allowed", ""},
		"not built":         {fstest.MapFS{".gitkeep": {}}, "GET", "/", 404, "just build", ""},
	} {
		t.Run(name, func(t *testing.T) {
			w := httptest.NewRecorder()
			r := httptest.NewRequestWithContext(t.Context(), tt.method, "/", nil)
			r.URL.Path = tt.path
			handler(tt.files).ServeHTTP(w, r)
			if w.Code != tt.status || !strings.Contains(w.Body.String(), tt.contains) {
				t.Errorf("answered %d %q, want %d with %q", w.Code, w.Body, tt.status, tt.contains)
			}
			if got := w.Header().Get("Cache-Control"); got != tt.caching {
				t.Errorf("Cache-Control is %q, want %q", got, tt.caching)
			}
			if tt.method == http.MethodGet && !strings.Contains(w.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'") {
				t.Error("no Content-Security-Policy")
			}
		})
	}
}

func TestScriptsArePacked(t *testing.T) {
	script := strings.Repeat("app();", 1000)
	h := handler(fstest.MapFS{"index.html": {}, "assets/app-1.js": {Data: []byte(script)}, "assets/font-1.woff2": {Data: []byte("font")}})
	get := func(path, encoding string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequestWithContext(t.Context(), "GET", path, nil)
		r.Header.Set("Accept-Encoding", encoding)
		h.ServeHTTP(w, r)
		return w
	}
	for range 2 {
		w := get("/assets/app-1.js", "gzip, br")
		z, err := gzip.NewReader(w.Body)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := io.ReadAll(z); err != nil || string(got) != script {
			t.Errorf("unpacked %d bytes, %v; want %d", len(got), err, len(script))
		}
		if h := w.Header(); h.Get("Content-Encoding") != "gzip" || h.Get("Vary") != "Accept-Encoding" || !strings.HasPrefix(h.Get("Content-Type"), "text/javascript") {
			t.Errorf("headers %v", h)
		}
	}
	if w := get("/assets/app-1.js", ""); w.Body.String() != script || w.Header().Get("Content-Encoding") != "" || w.Header().Get("Vary") != "Accept-Encoding" {
		t.Errorf("without gzip: %v", w.Header())
	}
	if w := get("/assets/font-1.woff2", "gzip"); w.Body.String() != "font" || w.Header().Get("Content-Encoding") != "" {
		t.Errorf("a font: %v", w.Header())
	}
}
