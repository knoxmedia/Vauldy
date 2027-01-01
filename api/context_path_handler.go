package api

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

// contextPathHandler rewrites request paths before they reach the gin router.
// gin matches routes before running Use() middleware, so stripping must happen
// in an outer http.Handler wrapper.
type contextPathHandler struct {
	prefix string // normalized: "" or "/powermedia"
	next   http.Handler
}

func (h *contextPathHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h.prefix == "" {
		h.next.ServeHTTP(w, r)
		return
	}
	p := h.prefix
	path := r.URL.Path
	raw := r.URL.RawPath

	switch {
	case path == p || path == p+"/":
		r2 := r.Clone(r.Context())
		url := *r.URL
		url.Path = "/"
		if raw != "" {
			url.RawPath = ""
		}
		r2.URL = &url
		h.next.ServeHTTP(w, r2)
		return
	case strings.HasPrefix(path, p+"/"):
		r2 := r.Clone(r.Context())
		url := *r.URL
		url.Path = path[len(p):]
		if raw != "" && strings.HasPrefix(raw, p) {
			url.RawPath = raw[len(p):]
			if url.RawPath == "" {
				url.RawPath = "/"
			}
		}
		r2.URL = &url
		h.next.ServeHTTP(w, r2)
		return
	}

	// Origin-root health probe keeps working for systemd/docker.
	if path == "/health" || path == "/health/" {
		h.next.ServeHTTP(w, r)
		return
	}

	if path == "/" {
		target := p + "/"
		if r.URL.RawQuery != "" {
			target += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, target, http.StatusFound)
		return
	}

	// Browser GET/HEAD deep links and assets move under the context path.
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		target := p + path
		if r.URL.RawQuery != "" {
			target += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, target, http.StatusMovedPermanently)
		return
	}
	// Non-GET outside the prefix: pass through so a misconfigured client gets
	// a normal router miss instead of a redirected POST that drops the body.
	h.next.ServeHTTP(w, r)
}

// wrapContextPath returns an http.Handler that applies server.context_path
// before gin routing. Empty prefix returns the engine unchanged.
func wrapContextPath(engine *gin.Engine, prefix string) http.Handler {
	if prefix == "" {
		return engine
	}
	return &contextPathHandler{prefix: prefix, next: engine}
}
