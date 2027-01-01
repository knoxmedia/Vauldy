package handler

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/gin-gonic/gin"

	"knox-media/internal/app"
	"knox-media/internal/config"
	"knox-media/internal/store"
)

// buildLibraryUploadRequest posts a single-file upload targeting library_id.
func buildLibraryUploadRequest(t *testing.T, libraryID int64, filename string, content []byte) *http.Request {
	t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	if err := w.WriteField("library_id", strconv.FormatInt(libraryID, 10)); err != nil {
		t.Fatalf("write library_id: %v", err)
	}
	part, err := w.CreateFormFile("file", filename)
	if err != nil {
		t.Fatalf("create form file: %v", err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatalf("write content: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("close writer: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/upload", &body)
	req.Header.Set("Content-Type", w.FormDataContentType())
	return req
}

// insertLibraryWithPath registers a library row pointing at an arbitrary path.
func insertLibraryWithPath(t *testing.T, h *Handler, name, path string) int64 {
	t.Helper()
	res, err := h.App.DB.Exec(
		`INSERT INTO library (name, type, path, enabled) VALUES (?, 'movie', ?, 1)`,
		name, path)
	if err != nil {
		t.Fatalf("insert library %s: %v", name, err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("last insert id: %v", err)
	}
	return id
}

// Regression (2026-09-12): uploading into a library whose root is on a dead drive
// must answer 409 STORAGE_UNAVAILABLE with the offending path — not 500, which made
// PowerCMS report an opaque "Knox upload failed http 500" and mistake an operational
// misconfiguration for an internal Knox fault.
func TestUploadSingleReportsUnreachableLibraryPathAsStorageUnavailable(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := newStorageUploadHandler(t)

	// A path below a regular file can never be created, so the library root is
	// genuinely unusable on every platform.
	file := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatalf("write file: %v", err)
	}
	libID := insertLibraryWithPath(t, h, "dead-drive", filepath.Join(file, "movies", "4K"))

	req := buildLibraryUploadRequest(t, libID, "logo.png", []byte("png"))
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = req

	h.UploadSingle(c)

	if w.Code != http.StatusConflict {
		t.Fatalf("status=%d body=%s (want 409)", w.Code, w.Body.String())
	}
	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v body=%s", err, w.Body.String())
	}
	if resp["code"] != storageUnavailableCode {
		t.Fatalf("code=%v body=%s", resp["code"], w.Body.String())
	}
	if resp["path"] == nil || resp["reason"] == nil {
		t.Fatalf("expected path and reason, got %s", w.Body.String())
	}
	// Nothing may be persisted when the target is unusable.
	var count int
	if err := h.App.DB.QueryRow(`SELECT COUNT(*) FROM media`).Scan(&count); err != nil {
		t.Fatalf("count media: %v", err)
	}
	if count != 0 {
		t.Fatalf("expected no media rows, got %d", count)
	}
}

// A usable library path keeps working (no regression from the new pre-check).
func TestUploadSingleStillAcceptsReachableLibraryPath(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := newStorageUploadHandler(t)
	libID := insertLibraryWithPath(t, h, "good", filepath.Join(t.TempDir(), "movies"))

	req := buildLibraryUploadRequest(t, libID, "logo.png", []byte("png"))
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = req

	h.UploadSingle(c)

	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v body=%s", err, w.Body.String())
	}
	path, _ := resp["path"].(string)
	if path == "" {
		t.Fatalf("empty path: %s", w.Body.String())
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("uploaded file missing at %s: %v", path, err)
	}
}

// An unknown library is still a plain 400 (request problem, not storage problem).
func TestUploadSingleKeepsBadRequestForUnknownLibrary(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := newStorageUploadHandler(t)

	req := buildLibraryUploadRequest(t, 987654, "logo.png", []byte("png"))
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = req

	h.UploadSingle(c)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s (want 400)", w.Code, w.Body.String())
	}
}

func newStorageUploadHandler(t *testing.T) *Handler {
	t.Helper()
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "upload.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	cfg := &config.Config{}
	cfg.Data.Upload = t.TempDir()
	cfg.FFmpeg.FFprobePath = "ffprobe-not-used"
	return &Handler{App: &app.App{DB: db, Config: cfg}}
}
