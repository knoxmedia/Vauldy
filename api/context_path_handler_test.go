package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/gin-gonic/gin"
)

func newCtxPathApp(prefix string) http.Handler {
	gin.SetMode(gin.TestMode)
	fsys := fstest.MapFS{
		"index.html":    {Data: []byte(`<!doctype html><html><head><script src="/assets/app.js"></script></head><body>spa</body></html>`)},
		"assets/app.js": {Data: []byte("js")},
	}
	r := gin.New()
	r.GET("/health", func(c *gin.Context) { c.String(http.StatusOK, "ok") })
	r.GET("/api/v1/ping", func(c *gin.Context) { c.String(http.StatusOK, "ping") })
	r.POST("/api/v1/ping", func(c *gin.Context) { c.String(http.StatusOK, "pong") })
	mountWebFrontend(r, webBundle{embedFS: fsys}, prefix)
	return wrapContextPath(r, prefix)
}

const spaBodyPrefix = `<!doctype html><html><head>`
const spaBodyRest = `<script src=`

func TestContextPathRootPassthrough(t *testing.T) {
	h := newCtxPathApp("")
	for _, tc := range []struct{ method, path, want string }{
		{http.MethodGet, "/health", "ok"},
		{http.MethodGet, "/api/v1/ping", "ping"},
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(tc.method, tc.path, nil)
		h.ServeHTTP(w, req)
		if w.Code != http.StatusOK || w.Body.String() != tc.want {
			t.Fatalf("%s %s → %d %q, want 200 %q", tc.method, tc.path, w.Code, w.Body.String(), tc.want)
		}
	}
	// Root SPA keeps original HTML (no context injection).
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/settings", nil))
	if w.Code != http.StatusOK || !contains(w.Body.String(), `src="/assets/app.js"`) {
		t.Fatalf("root spa: code=%d body=%q", w.Code, w.Body.String())
	}
	if contains(w.Body.String(), `__CONTEXT_PATH__`) {
		t.Fatalf("root deploy must not inject context path: %q", w.Body.String())
	}
}

func TestContextPathStripsPrefix(t *testing.T) {
	h := newCtxPathApp("/powermedia")
	cases := []struct {
		method, path string
		code         int
		wantSub      string
	}{
		{http.MethodGet, "/powermedia/health", http.StatusOK, "ok"},
		{http.MethodGet, "/powermedia/api/v1/ping", http.StatusOK, "ping"},
		{http.MethodPost, "/powermedia/api/v1/ping", http.StatusOK, "pong"},
		{http.MethodGet, "/powermedia", http.StatusOK, "__CONTEXT_PATH__"},
		{http.MethodGet, "/powermedia/", http.StatusOK, "__CONTEXT_PATH__"},
		{http.MethodGet, "/powermedia/settings", http.StatusOK, "__CONTEXT_PATH__"},
		// Origin-root health for probes.
		{http.MethodGet, "/health", http.StatusOK, "ok"},
	}
	for _, tc := range cases {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(tc.method, tc.path, nil)
		h.ServeHTTP(w, req)
		if w.Code != tc.code || !contains(w.Body.String(), tc.wantSub) {
			t.Fatalf("%s %s → %d %q, want %d containing %q", tc.method, tc.path, w.Code, w.Body.String(), tc.code, tc.wantSub)
		}
	}
}

func TestContextPathHTMLInjectsRuntime(t *testing.T) {
	h := newCtxPathApp("/powermedia")
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/powermedia/settings", nil)
	h.ServeHTTP(w, req)
	body := w.Body.String()
	if !contains(body, `window.__CONTEXT_PATH__="/powermedia"`) {
		t.Fatalf("missing __CONTEXT_PATH__ injection:\n%s", body)
	}
	if !contains(body, `src="/powermedia/assets/app.js"`) {
		t.Fatalf("assets not rewritten:\n%s", body)
	}
}

func TestContextPathRedirectsRootAndGet(t *testing.T) {
	h := newCtxPathApp("/powermedia")

	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
	if w.Code != http.StatusFound || w.Header().Get("Location") != "/powermedia/" {
		t.Fatalf("GET / → %d %q", w.Code, w.Header().Get("Location"))
	}

	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/browse?lib=1", nil))
	if w.Code != http.StatusMovedPermanently || w.Header().Get("Location") != "/powermedia/browse?lib=1" {
		t.Fatalf("GET /browse → %d %q", w.Code, w.Header().Get("Location"))
	}

	// Non-GET outside prefix is not redirected.
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/ping", nil))
	if w.Code != http.StatusOK || w.Body.String() != "pong" {
		t.Fatalf("POST /api/v1/ping → %d %q", w.Code, w.Body.String())
	}
}

func contains(s, sub string) bool {
	return strings.Contains(s, sub)
}

func TestContextPathEscapedInHTML(t *testing.T) {
	page := []byte(`<head><script src="/assets/app.js"></script></head>`)
	got := string(injectContextPathHTML(page, `/a"></script><script>`))
	if strings.Contains(got, `/a">`) || strings.Count(got, "<script") != 2 {
		t.Fatal(got)
	}
}
