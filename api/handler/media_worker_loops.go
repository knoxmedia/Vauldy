package handler

import (
	"context"
	"database/sql"
	"log"
	"time"

	"knox-media/internal/transcode"
)

const transcodeWorkerInterval = 20 * time.Second

// StartTranscodeTaskLoop drains waiting HLS transcode and package tasks in the background.
func (h *Handler) StartTranscodeTaskLoop(ctx context.Context) {
	h.runTranscodeWorkerOnce(ctx)
	tk := time.NewTicker(transcodeWorkerInterval)
	defer tk.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tk.C:
			h.runTranscodeWorkerOnce(ctx)
		}
	}
}

func (h *Handler) runTranscodeWorkerOnce(ctx context.Context) {
	if h == nil || h.App == nil || h.App.DB == nil {
		return
	}
	if h.Worker == nil && h.PackageWorker == nil {
		return
	}
	_, _ = h.App.DB.Exec(`
		UPDATE package_task SET status = 'waiting', progress = 0, updated_at = CURRENT_TIMESTAMP
		WHERE status = 'running'
		  AND updated_at < datetime('now', '-20 minutes')
	`)

	var waiting int
	_ = h.App.DB.QueryRow(`
		SELECT (
			(SELECT COUNT(1) FROM transcode_task WHERE status = 'waiting' AND COALESCE(task_type,'batch') = 'batch') +
			(SELECT COUNT(1) FROM package_task WHERE status = 'waiting')
		)
	`).Scan(&waiting)
	if waiting == 0 {
		return
	}

	settings := h.loadTranscoderSettings()
	running := h.countRunningBackgroundTranscodeJobs()
	slots := transcode.BackgroundSlots(settings, running, waiting)
	if slots <= 0 {
		return
	}

	started := 0
	if h.Worker != nil && slots > 0 {
		n := h.Worker.StartWaiting(ctx, slots)
		started += n
		slots -= n
	}
	if h.PackageWorker != nil && slots > 0 {
		n := h.PackageWorker.StartWaiting(ctx, slots)
		started += n
	}
	if started > 0 {
		log.Printf("transcode worker: started=%d running_bg=%d max_bg=%d waiting=%d",
			started, running+started, settings.MaxBackgroundConcurrent, waiting)
	}
}

func (h *Handler) loadTranscoderSettings() transcode.Settings {
	if h == nil || h.App == nil || h.App.DB == nil {
		return transcode.DefaultSettings()
	}
	var raw sql.NullString
	if err := h.App.DB.QueryRow(`SELECT options_json FROM system_options WHERE id = 1`).Scan(&raw); err != nil {
		return transcode.DefaultSettings()
	}
	return transcode.SettingsFromOptionsJSON(raw.String)
}

func (h *Handler) kickTranscodeWorker() {
	h.runTranscodeWorkerOnce(context.Background())
}

func (h *Handler) countRunningBackgroundTranscodeJobs() int {
	var n int
	_ = h.App.DB.QueryRow(`
		SELECT (
			(SELECT COUNT(1) FROM transcode_task WHERE status = 'running' AND COALESCE(task_type,'batch') = 'batch') +
			(SELECT COUNT(1) FROM package_task WHERE status = 'running')
		)
	`).Scan(&n)
	return n
}

func (h *Handler) instantTranscodeSlotsAvailable() bool {
	if h == nil || h.SessionManager == nil {
		return true
	}
	settings := h.loadTranscoderSettings()
	return transcode.InstantSlots(settings, h.SessionManager.ActiveSessionCount())
}
