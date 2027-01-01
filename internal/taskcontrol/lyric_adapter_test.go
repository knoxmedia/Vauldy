package taskcontrol

import (
	"context"
	"testing"
)

func TestLyricTaskAdapterListAndRead(t *testing.T) {
	db, b := setupProjectionTestDB(t)
	defer db.Close()
	stmts := []string{
		`CREATE TABLE lyric_task(id INTEGER PRIMARY KEY AUTOINCREMENT,media_id INTEGER NOT NULL,status TEXT,message TEXT,vtt_path TEXT,lrc_path TEXT,priority INTEGER NOT NULL DEFAULT 0,created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,started_at TIMESTAMP,finished_at TIMESTAMP,updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP)`,
		`INSERT INTO media(id,library_id,title,file_path) VALUES(90,4,'Song Title','/data/musics/song.m4a')`,
		`INSERT INTO lyric_task(id,media_id,status,priority,created_at,updated_at) VALUES(71,90,'pending',0,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)`,
		`INSERT INTO lyric_task(id,media_id,status,message,created_at,updated_at) VALUES(72,90,'failed','boom',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)`, // will conflict media_id unique - use different media
	}
	// fix: only one lyric per media
	stmts = []string{
		`CREATE TABLE lyric_task(id INTEGER PRIMARY KEY AUTOINCREMENT,media_id INTEGER NOT NULL UNIQUE,status TEXT,message TEXT,vtt_path TEXT,lrc_path TEXT,priority INTEGER NOT NULL DEFAULT 0,created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,started_at TIMESTAMP,finished_at TIMESTAMP,updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP)`,
		`INSERT INTO media(id,library_id,title,file_path) VALUES(90,4,'Song Title','/data/musics/song.m4a')`,
		`INSERT INTO media(id,library_id,title,file_path) VALUES(91,4,'Other','/data/musics/other.m4a')`,
		`INSERT INTO lyric_task(id,media_id,status,priority,created_at,updated_at) VALUES(71,90,'pending',0,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)`,
		`INSERT INTO lyric_task(id,media_id,status,message,created_at,updated_at) VALUES(72,91,'failed','boom',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)`,
	}
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	b.RegisterAdapter(NewLyricTaskAdapter(db))
	q := NewQueryService(b)
	got, err := q.List(context.Background(), QueryFilter{TaskType: "lyric_recognize"}, "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if got.Total != 2 || len(got.Items) != 2 {
		t.Fatalf("total/items=%d/%d want 2/2: %+v", got.Total, len(got.Items), got)
	}
	detail, err := q.Detail(context.Background(), "lyric_task:71")
	if err != nil || detail == nil {
		t.Fatalf("detail=%+v err=%v", detail, err)
	}
	if detail.Row.TaskType != "lyric_recognize" || detail.Row.MediaTitle != "Song Title" {
		t.Fatalf("detail row=%+v", detail.Row)
	}
}