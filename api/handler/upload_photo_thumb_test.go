package handler

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"knox-media/internal/app"
	"knox-media/internal/config"
	"knox-media/internal/store"
)

// writeFakeFFmpeg drops a stub executable that behaves like ffmpeg for
// imagethumb.Ensure: it writes its last argument (the output path).
func writeFakeFFmpeg(t *testing.T, dir string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		p := filepath.Join(dir, "fake-ffmpeg.bat")
		script := "@echo off\r\nset last=\r\n:loop\r\nif \"%~1\"==\"\" goto done\r\nset last=%~1\r\nshift\r\ngoto loop\r\n:done\r\necho jpeg>\"%last%\"\r\n"
		if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	p := filepath.Join(dir, "fake-ffmpeg")
	script := "#!/bin/sh\nlast=\"\"\nfor a in \"$@\"; do last=\"$a\"; done\necho jpeg > \"$last\"\n"
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

// Regression: uploaded images never got thumb/medium variants because
// EnqueueMedia only plans video work and GeneratePhotoVariants had no caller,
// so the media library list preview 404'd forever.
func TestEnqueuePostIngestForNewMediaImageGeneratesThumbVariants(t *testing.T) {
	dir := t.TempDir()
	db, err := store.OpenSQLite(filepath.Join(dir, "test.sqlite"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	src := filepath.Join(dir, "source.jpg")
	if err := os.WriteFile(src, []byte("fake-image-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	ffmpegPath := writeFakeFFmpeg(t, dir)

	if _, err := db.Exec(`INSERT INTO library(id,name,type,path,enabled) VALUES(1,'photos','photo',?,1)`, dir); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO media(id,library_id,file_id,title,file_path,file_type,meta_json,status) VALUES(10,1,'f10','Photo',?,'image','{}','active')`, src); err != nil {
		t.Fatal(err)
	}

	previewDir := filepath.Join(dir, "preview")
	h := &Handler{
		App: &app.App{DB: db, Config: &config.Config{
			FFmpeg: config.FFmpegConfig{FFmpegPath: ffmpegPath},
			Data:   config.DataConfig{Preview: previewDir},
		}},
		PostIngestEnqueuer: &postIngestEnqueuerSpy{},
	}
	if err := h.EnqueuePostIngestForNewMedia(10, "image"); err != nil {
		t.Fatalf("enqueue: %v", err)
	}

	thumb := filepath.Join(previewDir, "photos", "10", "thumb.jpg")
	medium := filepath.Join(previewDir, "photos", "10", "medium.jpg")
	for _, p := range []string{thumb, medium} {
		st, err := os.Stat(p)
		if err != nil {
			t.Fatalf("missing %s: %v", p, err)
		}
		if st.Size() == 0 {
			t.Fatalf("empty %s", p)
		}
	}
	var meta string
	if err := db.QueryRow(`SELECT meta_json FROM media WHERE id=10`).Scan(&meta); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(meta, "thumb_path") || !strings.Contains(meta, "medium_path") {
		t.Fatalf("meta_json missing variant paths: %s", meta)
	}
}

// Video uploads must not pay for image variant generation.
func TestEnqueuePostIngestForNewMediaVideoSkipsThumbGeneration(t *testing.T) {
	dir := t.TempDir()
	db, err := store.OpenSQLite(filepath.Join(dir, "test.sqlite"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	if _, err := db.Exec(`INSERT INTO library(id,name,type,path,enabled) VALUES(1,'movies','movie',?,1)`, dir); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO media(id,library_id,file_id,file_path,file_type,meta_json,status) VALUES(11,1,'v11',?,'video','{}','active')`, filepath.Join(dir, "movie.mp4")); err != nil {
		t.Fatal(err)
	}

	previewDir := filepath.Join(dir, "preview")
	h := &Handler{
		App: &app.App{DB: db, Config: &config.Config{
			FFmpeg: config.FFmpegConfig{FFmpegPath: writeFakeFFmpeg(t, dir)},
			Data:   config.DataConfig{Preview: previewDir},
		}},
		PostIngestEnqueuer: &postIngestEnqueuerSpy{},
	}
	if err := h.EnqueuePostIngestForNewMedia(11, "video"); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	if _, err := os.Stat(filepath.Join(previewDir, "photos")); !os.IsNotExist(err) {
		t.Fatalf("photo cache dir created for video upload: %v", err)
	}
}
