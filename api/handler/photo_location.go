package handler

import (
	"context"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
)

const (
	photoLocationInterval = 2 * time.Second
	photoLocationBatchMax = 4
)

// StartPhotoLocationLoop drains pending photo location tasks.
func (h *Handler) StartPhotoLocationLoop(ctx context.Context) {
	h.runPhotoLocationOnce(ctx)
	tk := time.NewTicker(photoLocationInterval)
	defer tk.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tk.C:
			h.runPhotoLocationOnce(ctx)
		}
	}
}

func (h *Handler) runPhotoLocationOnce(ctx context.Context) {
	if h == nil || h.PhotoLocationWorker == nil || h.App == nil || h.App.DB == nil {
		return
	}
	var n int
	_ = h.App.DB.QueryRow(`SELECT COUNT(1) FROM photo_location_task WHERE status IN ('pending', 'failed', 'running')`).Scan(&n)
	if n == 0 {
		return
	}
	limit := n
	if limit > photoLocationBatchMax {
		limit = photoLocationBatchMax
	}
	done, failed := h.PhotoLocationWorker.RunBatch(ctx, limit)
	if done+failed > 0 {
		log.Printf("photo location worker: processed=%d ok=%d fail=%d", done+failed, done, failed)
	}
}

func (h *Handler) PhotoLocationProgress(c *gin.Context) {
	if h.PhotoLocationWorker == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "photo location worker disabled"})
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
	var total, located, pending int64
	if len(folders) == 0 {
		total, located, pending, err = h.PhotoLocationWorker.LibraryProgress(libraryID)
	} else {
		total, located, pending, err = h.photoLocationProgressInFolders(c.Request.Context(), libraryID, folders)
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"total":   total,
		"located": located,
		"pending": pending,
		"percent": progressPercent(located, total),
	})
}

func (h *Handler) photoLocationProgressInFolders(ctx context.Context, libraryID int64, folders []string) (total, located, pending int64, err error) {
	rows, err := h.App.DB.QueryContext(ctx, `
		SELECT COALESCE(m.file_path, ''),
		       CASE WHEN NULLIF(json_extract(m.meta_json, '$.photo.place_id'), '') IS NOT NULL THEN 1 ELSE 0 END,
		       COALESCE(t.status, '')
		FROM media m
		LEFT JOIN photo_location_task t ON t.media_id = m.id
		WHERE m.library_id = ? AND m.file_type = 'image' AND m.status = 'active'
	`, libraryID)
	if err != nil {
		return 0, 0, 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var filePath, status string
		var hasPlace int
		if err = rows.Scan(&filePath, &hasPlace, &status); err != nil {
			return 0, 0, 0, err
		}
		if !folderAllowsMedia(folders, filePath) {
			continue
		}
		total++
		if hasPlace > 0 {
			located++
		}
		switch status {
		case "pending", "running", "failed":
			pending++
		}
	}
	err = rows.Err()
	return
}
