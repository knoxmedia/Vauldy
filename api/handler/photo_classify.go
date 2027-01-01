package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"knox-media/internal/photoclass"
)

const (
	photoClassifyInterval = 6 * time.Second
	photoClassifyBatchMax = 8
)

// StartPhotoClassifyLoop drains pending photo classification tasks.
func (h *Handler) StartPhotoClassifyLoop(ctx context.Context) {
	h.runPhotoClassifyOnce(ctx)
	tk := time.NewTicker(photoClassifyInterval)
	defer tk.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tk.C:
			h.runPhotoClassifyOnce(ctx)
		}
	}
}

func (h *Handler) runPhotoClassifyOnce(ctx context.Context) {
	if h == nil || h.PhotoClassifyWorker == nil || h.App == nil || h.App.DB == nil {
		return
	}
	var n int
	_ = h.App.DB.QueryRow(`SELECT COUNT(1) FROM photo_classify_task WHERE status IN ('pending', 'failed', 'running')`).Scan(&n)
	if n == 0 {
		return
	}
	limit := n
	if limit > photoClassifyBatchMax {
		limit = photoClassifyBatchMax
	}
	done, failed := h.PhotoClassifyWorker.RunBatch(ctx, limit)
	if done+failed > 0 {
		log.Printf("photo classify worker: processed=%d ok=%d fail=%d", done+failed, done, failed)
	}
}

func (h *Handler) ListPhotoCategories(c *gin.Context) {
	libraryID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || libraryID <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid library id"})
		return
	}
	folders, ok := h.photoAggregateReadFolders(c, libraryID)
	if !ok {
		return
	}
	rows, err := h.App.DB.QueryContext(c.Request.Context(), `
		SELECT COALESCE(file_path, ''), COALESCE(json_extract(meta_json, '$.photo.tags'), '[]')
		FROM media
		WHERE library_id = ? AND file_type = 'image' AND status = 'active'
	`, libraryID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	defer rows.Close()

	counts := map[string]int64{} // keyed by category id
	var total int64
	for rows.Next() {
		var filePath string
		var raw sql.NullString
		if rows.Scan(&filePath, &raw) != nil {
			continue
		}
		if !folderAllowsMedia(folders, filePath) {
			continue
		}
		total++
		for _, tag := range parseJSONStringArray(raw.String) {
			id, _ := photoclass.ResolveTag(tag)
			if id == "" {
				id = "custom:" + tag
			}
			counts[id]++
		}
	}
	if err := rows.Err(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	type cat struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Type  string `json:"type"`
		Count int64  `json:"count"`
	}
	items := make([]cat, 0, len(counts)+1)
	items = append(items, cat{ID: "all", Name: "全部", Type: "all", Count: total})
	for _, def := range photoclass.CategoryCatalog {
		if counts[def.ID] > 0 {
			items = append(items, cat{ID: def.ID, Name: def.Name, Type: def.Kind, Count: counts[def.ID]})
		}
	}
	for id, cnt := range counts {
		if strings.HasPrefix(id, "custom:") {
			name := strings.TrimPrefix(id, "custom:")
			items = append(items, cat{ID: id, Name: name, Type: "custom", Count: cnt})
		}
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": total})
}

func parseJSONStringArray(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "[]" {
		return nil
	}
	var arr []string
	if err := json.Unmarshal([]byte(raw), &arr); err != nil {
		return nil
	}
	return photoclass.NormalizeTags(arr)
}

func (h *Handler) PhotoClassifyProgress(c *gin.Context) {
	if h.PhotoClassifyWorker == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "photo classify disabled"})
		return
	}
	libraryID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || libraryID <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid library id"})
		return
	}
	folders, ok := h.photoAggregateReadFolders(c, libraryID)
	if !ok {
		return
	}
	var total, classified, pending int64
	if len(folders) == 0 {
		total, classified, pending, err = h.PhotoClassifyWorker.LibraryProgress(libraryID)
	} else {
		total, classified, pending, err = h.photoClassifyProgressInFolders(c.Request.Context(), libraryID, folders)
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"total":      total,
		"classified": classified,
		"pending":    pending,
		"percent":    progressPercent(classified, total),
	})
}

func (h *Handler) photoClassifyProgressInFolders(ctx context.Context, libraryID int64, folders []string) (total, classified, pending int64, err error) {
	rows, err := h.App.DB.QueryContext(ctx, `
		SELECT COALESCE(m.file_path, ''),
		       CASE WHEN COALESCE(json_array_length(json_extract(m.meta_json, '$.photo.tags')), 0) > 0 THEN 1 ELSE 0 END,
		       COALESCE(t.status, '')
		FROM media m
		LEFT JOIN photo_classify_task t ON t.media_id = m.id
		WHERE m.library_id = ? AND m.file_type = 'image' AND m.status = 'active'
	`, libraryID)
	if err != nil {
		return 0, 0, 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var filePath, status string
		var tagged int
		if err = rows.Scan(&filePath, &tagged, &status); err != nil {
			return 0, 0, 0, err
		}
		if !folderAllowsMedia(folders, filePath) {
			continue
		}
		total++
		if tagged > 0 {
			classified++
		}
		switch status {
		case "pending", "running", "failed":
			pending++
		}
	}
	err = rows.Err()
	return
}

func progressPercent(done, total int64) int {
	if total <= 0 {
		return 100
	}
	p := int(done * 100 / total)
	if p > 100 {
		return 100
	}
	return p
}

func (h *Handler) EnqueuePhotoLibraryClassify(c *gin.Context) {
	if h.PhotoClassifyWorker == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "photo classify disabled"})
		return
	}
	libraryID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || libraryID <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid library id"})
		return
	}
	force := c.Query("force") == "1" || strings.EqualFold(c.Query("force"), "true")
	var n int64
	if force {
		n, err = h.PhotoClassifyWorker.EnqueueLibraryAll(libraryID)
	} else {
		n, err = h.PhotoClassifyWorker.EnqueueLibrary(libraryID)
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "queued": n})
}

type updatePhotoTagsBody struct {
	Tags []string `json:"tags"`
}

func (h *Handler) UpdatePhotoTags(c *gin.Context) {
	mediaID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || mediaID <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}
	if _, ok := h.requireMediaAccess(c, mediaID, false); !ok {
		return
	}
	var body updatePhotoTagsBody
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err := photoclass.ApplyManualTags(h.App.DB, mediaID, body.Tags); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "tags": body.Tags})
}
