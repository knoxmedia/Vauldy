package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestNormalizeContextPathHelpers(t *testing.T) {
	if got := pathWithPrefix("", "/api/v1/x"); got != "/api/v1/x" {
		t.Fatalf("empty prefix: %q", got)
	}
	if got := pathWithPrefix("/powermedia", "/api/v1/x"); got != "/powermedia/api/v1/x" {
		t.Fatalf("prefix: %q", got)
	}
	if got := pathWithPrefix("/powermedia", "/powermedia/api/v1/x"); got != "/powermedia/api/v1/x" {
		t.Fatalf("already prefixed: %q", got)
	}
	if got := pathWithPrefix("/powermedia", "relative"); got != "relative" {
		t.Fatalf("relative: %q", got)
	}
}

func TestHandlerAbsolutePathsWithContext(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodGet, "http://example.com/powermedia/api/v1/ping", nil)
	// No App config → empty context path.
	h := &Handler{}
	if got := h.absoluteBase(c); got != "http://example.com" {
		t.Fatalf("absoluteBase no config: %q", got)
	}
}
