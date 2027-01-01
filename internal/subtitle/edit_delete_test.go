package subtitle

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestDeleteSubtitleRemovesImportedRowAndFile(t *testing.T) {
	db := newSubtitleTestDB(t)
	dir := t.TempDir()
	vtt := filepath.Join(dir, "imported-demo.vtt")
	if err := os.WriteFile(vtt, []byte("WEBVTT\n\n00:00:01.000 --> 00:00:02.000\nHi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := db.Exec(`INSERT INTO media_subtitle(media_id,dedupe_key,source_kind,vtt_path,status,lang)
		VALUES(1,'import:demo.vtt','imported',?,'ready','en')`, vtt)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	s := &Service{DB: db, SubtitleDir: dir}

	if err := s.DeleteSubtitle(context.Background(), 1, id); err != nil {
		t.Fatalf("DeleteSubtitle: %v", err)
	}
	var n int
	if err := db.QueryRow(`SELECT COUNT(1) FROM media_subtitle WHERE id=?`, id).Scan(&n); err != nil || n != 0 {
		t.Fatalf("row still present: n=%d err=%v", n, err)
	}
	if _, err := os.Stat(vtt); !os.IsNotExist(err) {
		t.Fatalf("vtt file should be gone: %v", err)
	}
}

func TestDeleteSubtitleRejectsNonImported(t *testing.T) {
	db := newSubtitleTestDB(t)
	res, err := db.Exec(`INSERT INTO media_subtitle(media_id,dedupe_key,source_kind,vtt_path,status,lang)
		VALUES(1,'emb:0','embedded','/tmp/x.vtt','ready','en')`)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	s := &Service{DB: db, SubtitleDir: t.TempDir()}

	err = s.DeleteSubtitle(context.Background(), 1, id)
	if err == nil || !errors.Is(err, ErrSubtitleNotImported) {
		t.Fatalf("want ErrSubtitleNotImported, got %v", err)
	}
	var n int
	_ = db.QueryRow(`SELECT COUNT(1) FROM media_subtitle WHERE id=?`, id).Scan(&n)
	if n != 1 {
		t.Fatalf("non-imported row must remain, n=%d", n)
	}
}

func TestDeleteSubtitleNotFound(t *testing.T) {
	db := newSubtitleTestDB(t)
	s := &Service{DB: db, SubtitleDir: t.TempDir()}
	err := s.DeleteSubtitle(context.Background(), 1, 999)
	if err == nil || !errors.Is(err, ErrSubtitleNotFound) {
		t.Fatalf("want ErrSubtitleNotFound, got %v", err)
	}
	// Wrong media_id for an existing row should also be not found.
	res, err := db.Exec(`INSERT INTO media_subtitle(media_id,dedupe_key,source_kind,vtt_path,status,lang)
		VALUES(2,'import:a.vtt','imported','/tmp/a.vtt','ready','en')`)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	err = s.DeleteSubtitle(context.Background(), 1, id)
	if err == nil || !errors.Is(err, ErrSubtitleNotFound) {
		t.Fatalf("want ErrSubtitleNotFound for media mismatch, got %v", err)
	}
}

func TestDeleteSubtitleSucceedsWhenFileAlreadyMissing(t *testing.T) {
	db := newSubtitleTestDB(t)
	missing := filepath.Join(t.TempDir(), "gone.vtt")
	res, err := db.Exec(`INSERT INTO media_subtitle(media_id,dedupe_key,source_kind,vtt_path,status,lang)
		VALUES(1,'import:gone.vtt','imported',?,'ready','en')`, missing)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	s := &Service{DB: db, SubtitleDir: t.TempDir()}
	if err := s.DeleteSubtitle(context.Background(), 1, id); err != nil {
		t.Fatalf("DeleteSubtitle: %v", err)
	}
}
