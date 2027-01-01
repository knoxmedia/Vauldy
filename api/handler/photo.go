package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"knox-media/internal/imagethumb"
	"knox-media/internal/photoparse"
	"knox-media/internal/storage"
	"knox-media/internal/store"
)

func (h *Handler) photoCacheDir() string {
	if h == nil || h.App == nil || h.App.Config == nil {
		return ""
	}
	return filepath.Join(h.App.Config.Data.Preview, "photos")
}

func (h *Handler) ServePhotoThumb(c *gin.Context) {
	h.servePhotoVariant(c, "thumb")
}

func (h *Handler) ServePhotoMedium(c *gin.Context) {
	h.servePhotoVariant(c, "medium")
}

func (h *Handler) servePhotoVariant(c *gin.Context, variant string) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}
	if _, ok := h.requireMediaAccess(c, id, false); !ok {
		return
	}
	var filePath, fileType sql.NullString
	if err := h.App.DB.QueryRow(`SELECT file_path, file_type FROM media WHERE id = ?`, id).Scan(&filePath, &fileType); err != nil {
		if err == sql.ErrNoRows {
			c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if fileType.String != "image" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "not an image"})
		return
	}
	target := h.resolvePhotoVariantFile(id, variant)
	if target == "" {
		c.JSON(http.StatusNotFound, gin.H{"error": "photo variant not ready"})
		return
	}
	h.serveDerivedAsset(c, id, target, "image/jpeg")
}

func (h *Handler) PhotoPreviewInfo(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}
	if _, ok := h.requireMediaAccess(c, id, false); !ok {
		return
	}
	var fileType sql.NullString
	var metaJSON sql.NullString
	var w, hei sql.NullInt64
	if err := h.App.DB.QueryRow(`
		SELECT file_type, COALESCE(meta_json,''), width, height
		FROM media WHERE id = ?`, id).Scan(&fileType, &metaJSON, &w, &hei); err != nil {
		if err == sql.ErrNoRows {
			c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if fileType.String != "image" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "not an image"})
		return
	}
	base := h.absoluteBase(c)
	token := strings.TrimSpace(c.Query("access_token"))
	qs := ""
	if token != "" {
		qs = "?access_token=" + token
	}
	thumbReady := h.resolvePhotoVariantFile(id, "thumb") != ""
	mediumReady := h.resolvePhotoVariantFile(id, "medium") != ""
	resp := gin.H{
		"thumb_url":    base + "/api/v1/media/" + c.Param("id") + "/photo/thumb.jpg" + qs,
		"medium_url":   base + "/api/v1/media/" + c.Param("id") + "/photo/medium.jpg" + qs,
		"original_url": base + "/api/v1/media/" + c.Param("id") + "/play" + qs,
		"thumb_ready":  thumbReady,
		"medium_ready": mediumReady,
		"width":        w.Int64,
		"height":       hei.Int64,
	}
	if photo := decodePhotoMeta(metaJSON.String); photo != nil {
		if photo.TakenAt != "" {
			resp["taken_at"] = photo.TakenAt
		}
		if photo.CameraMake != "" {
			resp["camera_make"] = photo.CameraMake
		}
		if photo.CameraModel != "" {
			resp["camera_model"] = photo.CameraModel
		}
	}
	c.JSON(http.StatusOK, resp)
}

func (h *Handler) ensurePhotoVariants(mediaID int64, srcPath string) error {
	ffmpegPath := ""
	if h.App != nil && h.App.Config != nil {
		ffmpegPath = strings.TrimSpace(h.App.Config.FFmpeg.FFmpegPath)
	}
	// Bounded: this now runs inline on the upload request path; a hung ffmpeg
	// must not stall the upload response forever.
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	paths, err := imagethumb.Ensure(ctx, h.App.DB, h.KeyVault, h.DerivedStore, ffmpegPath, srcPath, h.photoCacheDir(), mediaID)
	if err != nil {
		return err
	}
	var metaJSON sql.NullString
	_ = h.App.DB.QueryRow(`SELECT COALESCE(meta_json,'') FROM media WHERE id = ?`, mediaID).Scan(&metaJSON)
	var root map[string]any
	if strings.TrimSpace(metaJSON.String) != "" {
		_ = json.Unmarshal([]byte(metaJSON.String), &root)
	}
	if root == nil {
		root = map[string]any{}
	}
	photo, _ := root["photo"].(map[string]any)
	if photo == nil {
		photo = map[string]any{}
	}
	photo["thumb_path"] = paths.Thumb
	photo["medium_path"] = paths.Medium
	root["photo"] = photo
	b, _ := json.Marshal(root)
	if err := store.UpdateMediaMetaAndPhotoTime(context.Background(), h.App.DB, mediaID, string(b)); err != nil {
		return err
	}
	h.scheduleLibraryPreviewRefreshForMedia(mediaID)
	return nil
}

// photoMetaVariantPath returns photo.thumb_path / photo.medium_path from media
// meta_json. Generation-scoped thumbnails live under preview/photos/generation-*/
// rather than the legacy {id}/thumb.jpg layout.
func (h *Handler) photoMetaVariantPath(mediaID int64, variant string) string {
	if h == nil || h.App == nil || h.App.DB == nil || mediaID <= 0 {
		return ""
	}
	key := "thumb_path"
	if variant == "medium" {
		key = "medium_path"
	}
	var raw string
	if err := h.App.DB.QueryRow(`SELECT COALESCE(meta_json,'') FROM media WHERE id=?`, mediaID).Scan(&raw); err != nil || strings.TrimSpace(raw) == "" {
		return ""
	}
	var root map[string]any
	if json.Unmarshal([]byte(raw), &root) != nil {
		return ""
	}
	photo, _ := root["photo"].(map[string]any)
	if photo == nil {
		return ""
	}
	p, _ := photo[key].(string)
	return strings.TrimSpace(p)
}

// resolvePhotoVariantFile finds an existing on-disk thumb/medium for a photo.
// Order: encrypted derived asset → meta_json pointer → legacy ExpectedPaths.
func (h *Handler) resolvePhotoVariantFile(mediaID int64, variant string) string {
	if h == nil || h.App == nil || h.App.DB == nil || mediaID <= 0 {
		return ""
	}
	kind, name := "photo_thumb", "thumb.jpg"
	if variant == "medium" {
		kind, name = "photo_medium", "medium.jpg"
	}
	try := func(abs string) string {
		if strings.TrimSpace(abs) == "" {
			return ""
		}
		st, err := os.Stat(abs)
		if err != nil || st.IsDir() || st.Size() == 0 {
			return ""
		}
		return abs
	}
	if enc, ok := storage.LookupEncPath(h.App.DB, mediaID, kind, name); ok {
		if p := try(enc); p != "" {
			return p
		}
	}
	if p := try(h.photoMetaVariantPath(mediaID, variant)); p != "" {
		return p
	}
	paths := imagethumb.ResolvedPaths(h.App.DB, h.photoCacheDir(), mediaID)
	if variant == "medium" {
		return try(paths.Medium)
	}
	return try(paths.Thumb)
}

func decodePhotoMeta(raw string) *photoparse.PhotoMeta {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var root struct {
		Photo photoparse.PhotoMeta `json:"photo"`
	}
	if err := json.Unmarshal([]byte(raw), &root); err != nil {
		return nil
	}
	if root.Photo.TakenAt == "" && root.Photo.Width == 0 {
		return nil
	}
	return &root.Photo
}

func fileExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir() && st.Size() > 0
}

// resolvePhotoThumbSource returns a readable JPEG path for face crop / detection.
// Encrypted Knox .enc thumbs are materialized to a temp file when needed.
func (h *Handler) resolvePhotoThumbSource(mediaID int64, _ string) (workPath string, cleanup func(), err error) {
	cleanup = func() {}
	if h == nil || mediaID <= 0 {
		return "", cleanup, fmt.Errorf("invalid media id")
	}
	thumb := h.resolvePhotoVariantFile(mediaID, "thumb")
	if thumb == "" {
		return "", cleanup, fmt.Errorf("photo thumb unavailable")
	}
	return storage.MaterializeCLIFile(h.App.DB, h.KeyVault, mediaID, thumb)
}

// GeneratePhotoVariants creates cached thumb/medium JPEGs for an image media item.
func (h *Handler) GeneratePhotoVariants(mediaID int64) {
	if h == nil || h.App == nil || h.App.DB == nil || mediaID <= 0 {
		return
	}
	var filePath, fileType sql.NullString
	if err := h.App.DB.QueryRow(`SELECT file_path, file_type FROM media WHERE id = ?`, mediaID).Scan(&filePath, &fileType); err != nil {
		return
	}
	if fileType.String != "image" || !filePath.Valid || strings.TrimSpace(filePath.String) == "" {
		return
	}
	_ = h.ensurePhotoVariants(mediaID, filePath.String)
}
