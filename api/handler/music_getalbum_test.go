package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/gin-gonic/gin"

	"knox-media/internal/app"
	"knox-media/internal/store"
)

func TestGetAlbumReturnsTracksFromRealDB(t *testing.T) {
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "music.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(`
 INSERT INTO library(id,name,type,path,enabled) VALUES(1,'Music','music','/music',1);
 INSERT INTO user(id,username,password,role,can_play,library_scope) VALUES(1,'viewer','x','user',1,'all');
 INSERT INTO music_artist(id,library_id,name,name_norm) VALUES(1,1,'Artist','artist');
 INSERT INTO music_album(id,library_id,title,title_norm,album_artist_id) VALUES
 (1,1,'One','one',1),(2,1,'Two','two',1),(5,1,'Five','five',1);
 INSERT INTO media(id,library_id,file_id,title,file_path,file_type,publication_state) VALUES
 (11,1,'one','One','/music/one.mp3','audio','published'),
 (12,1,'two','Two','/music/two.mp3','audio','published'),
 (15,1,'five','Five','/music/five.mp3','audio','degraded');
 INSERT INTO music_track(album_id,media_id,track_number,title,sort_order) VALUES
 (1,11,1,'One',1),(2,12,1,'Two',1),(5,15,1,'Five',1);`); err != nil {
		t.Fatal(err)
	}

	h := &Handler{App: &app.App{DB: db}}
	gin.SetMode(gin.TestMode)

	for _, albumID := range []int64{1, 2, 5} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Params = gin.Params{{Key: "id", Value: strconv.FormatInt(albumID, 10)}}
		c.Request = httptest.NewRequest(http.MethodGet, "/album/"+strconv.FormatInt(albumID, 10), nil)

		setUserCtx(c, 1, "user", "viewer")
		h.GetAlbum(c)
		if w.Code != http.StatusOK {
			t.Fatalf("album %d status=%d body=%s", albumID, w.Code, w.Body.String())
		}
		var resp map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		tracks, _ := resp["tracks"].([]any)
		tc, _ := resp["track_count"].(float64)
		if len(tracks) != 1 || tc != 1 {
			t.Fatalf("album %d expected tracks, got track_count=%v tracks=%v body=%s", albumID, tc, len(tracks), w.Body.String())
		}
	}
}
