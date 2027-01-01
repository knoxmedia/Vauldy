package handler

import (
	"strings"

	"github.com/gin-gonic/gin"
)

// requestOrigin returns the external origin (scheme://host) for absolute URL
// construction. X-Forwarded-Proto is honoured when present so TLS terminators
// produce https links.
func requestOrigin(c *gin.Context) string {
	scheme := "http"
	if c.Request.TLS != nil || strings.EqualFold(c.GetHeader("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	return scheme + "://" + c.Request.Host
}

// absoluteBase includes the configured mount path.
func (h *Handler) absoluteBase(c *gin.Context) string {
	return requestOrigin(c) + h.contextPath()
}

// contextPath returns the normalized server context path ("" or "/prefix").
func (h *Handler) contextPath() string {
	if h == nil || h.App == nil || h.App.Config == nil {
		return ""
	}
	return h.App.Config.NormalizedContextPath()
}

// pathWithPrefix prepends the context path to a root-absolute path.
// Path-relative inputs and empty prefix are returned unchanged.
func pathWithPrefix(ctxPath, path string) string {
	if ctxPath == "" || path == "" {
		return path
	}
	if !strings.HasPrefix(path, "/") {
		return path
	}
	if path == ctxPath || strings.HasPrefix(path, ctxPath+"/") {
		return path
	}
	return ctxPath + path
}

// withContextPath prefixes a root-absolute URL path with the handler context path.
func (h *Handler) withContextPath(path string) string {
	return pathWithPrefix(h.contextPath(), path)
}
