package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"
)

type libraryPathStatusItem struct {
	ID            int64  `json:"id"`
	Path          string `json:"path"`
	PathAvailable *bool  `json:"path_available"`
	PathError     string `json:"path_error"`
}

func callListLibrariesRaw(t *testing.T, h *Handler, rawQuery string) (*httptest.ResponseRecorder, []libraryPathStatusItem) {
	t.Helper()
	target := "/api/v1/library"
	if rawQuery != "" {
		target += "?" + rawQuery
	}
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, target, nil).WithContext(context.Background())
	setUserCtx(c, 2, "admin", "admin")
	h.ListLibraries(c)
	var body struct {
		Items []libraryPathStatusItem `json:"items"`
	}
	if w.Code == http.StatusOK {
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode: %v body=%s", err, w.Body.String())
		}
	}
	return w, body.Items
}

// Regression (2026-09-12): PowerCMS' default-library probe must be able to skip a
// library whose drive/mount is gone instead of selecting a dead path. Knox exposes
// that on demand via with_path_status=1.
func TestListLibrariesAnnotatesPathAvailabilityOnDemand(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := setupAccessTestDB(t)

	// Deterministic "reachable" target regardless of which drives exist.
	good := filepath.Join(t.TempDir(), "movies")
	if _, err := h.App.DB.Exec(`UPDATE library SET path = ? WHERE id = 1`, good); err != nil {
		t.Fatalf("update library 1: %v", err)
	}
	// "Unreachable" target: a path nested under a regular file.
	file := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatalf("write file: %v", err)
	}
	brokenPath := filepath.Join(file, "movies", "4K")
	brokenID := insertLibraryWithPath(t, h, "broken", brokenPath)

	// Opt-out: payload stays byte-for-byte compatible (no new keys).
	w, items := callListLibrariesRaw(t, h, "")
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	for _, it := range items {
		if it.PathAvailable != nil {
			t.Fatalf("library %d should not carry path_available without the flag", it.ID)
		}
	}

	// Opt-in: each library reports whether its upload root is usable.
	w, items = callListLibrariesRaw(t, h, "with_path_status=1")
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	if len(items) == 0 {
		t.Fatal("expected libraries in response")
	}
	byID := map[int64]libraryPathStatusItem{}
	for _, it := range items {
		byID[it.ID] = it
	}
	goodItem, ok := byID[1]
	if !ok {
		t.Fatal("library 1 missing from response")
	}
	if goodItem.PathAvailable == nil || !*goodItem.PathAvailable {
		t.Fatalf("library 1 should be available, got %s", w.Body.String())
	}
	if goodItem.PathError != "" {
		t.Fatalf("available library should not report path_error: %q", goodItem.PathError)
	}

	brokenItem, ok := byID[brokenID]
	if !ok {
		t.Fatalf("library %d missing from response", brokenID)
	}
	if brokenItem.PathAvailable == nil || *brokenItem.PathAvailable {
		t.Fatalf("library %d should be unavailable, got %s", brokenID, w.Body.String())
	}
	if brokenItem.PathError == "" {
		t.Fatalf("unavailable library must explain why: %s", w.Body.String())
	}
}
