package scancoord

import (
	"context"
	"path/filepath"
	"testing"

	"knox-media/internal/store"
)

// 扫描收口后的 TV 关系回填：
//  1. 严格命名可解析的文件（01.1080p....mkv）直接补链；
//  2. 完全不可解析的文件按文件夹分组自动编号兜底；
//  3. 非 TV 库是 no-op。
func TestBackfillTVLibraryRelationships(t *testing.T) {
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "tv-backfill.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()

	res, err := db.Exec(`INSERT INTO library(name,type,path) VALUES('剧','tv','/tv')`)
	if err != nil {
		t.Fatal(err)
	}
	tvLib, _ := res.LastInsertId()
	paths := []string{
		`/tv/大明王朝1566/大明王朝1566/01.1080p.HD国语中字无水印[www.5266ys.com].mkv`,
		`/tv/大明王朝1566/大明王朝1566/02.1080p.HD国语中字无水印[www.5266ys.com].mkv`,
		`/tv/Opaque.Show/Title.1080p.mkv`,
	}
	for i, p := range paths {
		if _, err := db.Exec(`INSERT INTO media(library_id,file_id,title,file_path,file_type,status) VALUES(?,?,?,?, 'video','active')`, tvLib, "f"+string(rune('a'+i)), "t"+string(rune('a'+i)), p); err != nil {
			t.Fatal(err)
		}
	}
	// 非 TV 库：不应回填
	res, _ = db.Exec(`INSERT INTO library(name,type,path) VALUES('影','movie','/movie')`)
	movieLib, _ := res.LastInsertId()
	if _, err := db.Exec(`INSERT INTO media(library_id,file_id,title,file_path,file_type,status) VALUES(?, 'mf','mt','/movie/Opaque/Title.1080p.mkv','video','active')`, movieLib); err != nil {
		t.Fatal(err)
	}

	if err := backfillTVLibraryRelationships(ctx, db, tvLib); err != nil {
		t.Fatalf("backfill: %v", err)
	}
	if err := backfillTVLibraryRelationships(ctx, db, movieLib); err != nil {
		t.Fatalf("movie backfill: %v", err)
	}

	var seriesCount, linked, movieSeries int
	_ = db.QueryRow(`SELECT COUNT(*) FROM series WHERE library_id=?`, tvLib).Scan(&seriesCount)
	_ = db.QueryRow(`SELECT COUNT(*) FROM episode_media em JOIN media m ON m.id=em.media_id WHERE m.library_id=?`, tvLib).Scan(&linked)
	_ = db.QueryRow(`SELECT COUNT(*) FROM series WHERE library_id=?`, movieLib).Scan(&movieSeries)
	if seriesCount != 2 {
		t.Fatalf("tv series=%d want 2 (大明王朝1566 + Opaque.Show)", seriesCount)
	}
	if linked != 3 {
		t.Fatalf("tv linked=%d want 3", linked)
	}
	if movieSeries != 0 {
		t.Fatalf("movie series=%d want 0", movieSeries)
	}

	// 集号校验：严格解析的两集应为 1、2；兜底文件夹自动编号为 1。
	rows, err := db.Query(`SELECT s.title, se.season_num, ep.episode_num FROM series s JOIN season se ON se.tv_id=s.id JOIN episode ep ON ep.season_id=se.id WHERE s.library_id=? ORDER BY s.id`, tvLib)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	got := map[string][]int{}
	for rows.Next() {
		var title string
		var season, ep int
		if err := rows.Scan(&title, &season, &ep); err != nil {
			t.Fatal(err)
		}
		if season != 1 {
			t.Errorf("series %q season=%d want 1", title, season)
		}
		got[title] = append(got[title], ep)
	}
	if eps := got["大明王朝1566"]; len(eps) != 2 || eps[0] != 1 || eps[1] != 2 {
		t.Errorf("大明王朝1566 eps=%v want [1 2]", eps)
	}
	if eps := got["Opaque.Show"]; len(eps) != 1 || eps[0] != 1 {
		t.Errorf("Opaque.Show eps=%v want [1]", eps)
	}
}
