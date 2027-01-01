package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"knox-media/internal/app"
)

func TestMusicAndTVGETHandlersDoNotWrite(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, writes := openPhotoGETWriteCountingDB(t)
	_, err := db.Exec(`
        INSERT INTO library(id,name,type,path,enabled) VALUES
            (2,'music','music','E:/music',1),
            (3,'tv','tv','E:/tv',1);
        INSERT INTO music_artist(id,library_id,name,name_norm) VALUES(30,2,'Artist','artist');
        INSERT INTO music_album(id,library_id,title,title_norm,album_artist_id) VALUES(40,2,'Album','album',30);
        INSERT INTO media(id,library_id,file_id,title,file_path,file_type,meta_json,status) VALUES
            (50,2,'audio-50','Track','E:/music/Track.mp3','audio','{"music":{"title":"Track","artist":"Artist","album_artist":"Artist","album":"Album","track_number":1}}','active'),
            (60,3,'video-60','Show S01E01','E:/tv/Show/Season 01/Show.S01E01.mkv','video','{"tv":{"series_title":"Show","season":1,"episode":1}}','active'),
            (61,3,'video-61','Show S01E02','E:/tv/Show/Season 01/Show.S01E02.mkv','video','{"tv":{"series_title":"Show","season":1,"episode":2}}','active');
        INSERT INTO music_track(id,album_id,media_id,track_number,title,sort_order) VALUES(51,40,50,NULL,'Track',1);
        INSERT INTO series(id,library_id,title,title_norm) VALUES(70,3,'Show','show');
        INSERT INTO season(id,tv_id,season_num,name) VALUES(71,70,1,'Season 01');
        INSERT INTO episode(id,season_id,episode_num,title) VALUES(72,71,1,'Pilot');
        INSERT INTO episode_media(id,episode_id,media_id,sort_order) VALUES(73,72,60,0);
    `)
	if err != nil {
		t.Fatal(err)
	}
	h := &Handler{App: &app.App{DB: db}, runningScans: map[int64]scanRuntime{}}

	tests := []struct {
		name, target, id string
		call             func(*gin.Context)
	}{
		{"albums", "/api/v1/library/2/albums", "2", h.ListLibraryAlbums},
		{"artists", "/api/v1/library/2/artists", "2", h.ListLibraryArtists},
		{"genres", "/api/v1/library/2/genres", "2", h.ListLibraryGenres},
		{"tracks", "/api/v1/library/2/tracks", "2", h.ListLibraryTracks},
		{"album detail", "/api/v1/album/40", "40", h.GetAlbum},
		{"artist detail", "/api/v1/artist/30", "30", h.GetArtist},
		{"artist albums", "/api/v1/artist/30/albums", "30", h.ListArtistAlbums},
		{"genre albums", "/api/v1/library/2/genre/albums?genre=Album", "2", h.ListGenreAlbums},
		{"series", "/api/v1/library/3/series", "3", h.ListLibrarySeries},
		{"series detail", "/api/v1/series/70", "70", h.GetSeries},
		{"episodes", "/api/v1/season/71/episodes", "71", h.ListSeasonEpisodes},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			writes.Store(0)
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodGet, tc.target, nil)
			c.Params = gin.Params{{Key: "id", Value: tc.id}}
			setUserCtx(c, 2, "admin", "admin")
			tc.call(c)
			if w.Code != http.StatusOK {
				t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
			}
			if got := writes.Load(); got != 0 {
				t.Fatalf("GET %s performed %d Exec/Begin writes", tc.target, got)
			}
		})
	}
}

func TestFolderScopedUserReadsMusicAndTVInsideAllowedFolders(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, _ := openPhotoGETWriteCountingDB(t)
	_, err := db.Exec(`INSERT INTO library(id,name,type,path,enabled) VALUES(2,'music','music','E:/music',1),(3,'tv','tv','E:/tv',1);
		INSERT INTO user(id,username,password,role,can_play,library_scope) VALUES
			(9,'folder','x','user',1,'selected'),(8,'full','x','user',1,'selected'),(7,'outsider','x','user',1,'selected');
		INSERT INTO user_library_permission(user_id,library_id) VALUES(9,2),(9,3),(8,2),(8,3);
		INSERT INTO user_library_folder_permission(user_id,library_id,folder_path) VALUES(9,2,'E:/music/allowed'),(9,3,'E:/tv/allowed');
		INSERT INTO music_artist(id,library_id,name,name_norm) VALUES(30,2,'Hidden Artist','hidden'),(31,2,'Ada','ada');
		INSERT INTO music_album(id,library_id,title,title_norm,album_artist_id,genre) VALUES
			(40,2,'Secret','secret',30,'HiddenGenre'),(41,2,'Visible','visible',31,'Pop');
		INSERT INTO media(id,library_id,file_id,title,file_path,file_type,duration,status) VALUES
			(50,2,'audio-50','Secret','E:/music/hidden/secret.mp3','audio',10,'active'),
			(51,2,'audio-51','Song','E:/music/allowed/song.mp3','audio',20,'active'),
			(52,2,'audio-52','Nope','E:/music/allowed-extra/nope.mp3','audio',30,'active'),
			(90,3,'video-90','Secret Ep','E:/tv/hidden/a.mkv','video',0,'active'),
			(91,3,'video-91','Shown Ep','E:/tv/allowed/a.mkv','video',0,'active'),
			(92,3,'video-92','Hidden Ep','E:/tv/secret/b.mkv','video',0,'active');
		INSERT INTO music_track(id,album_id,media_id,track_number,title,sort_order) VALUES
			(60,40,50,1,'Secret',0),(61,41,51,1,'Song',1),(62,41,52,2,'Nope',0);
		INSERT INTO series(id,library_id,title,title_norm,folder_paths) VALUES
			(70,3,'Hidden Show','hidden show','[]'),
			(80,3,'Visible Show','visible show','["E:/tv/hidden/Show","E:/tv/allowed/Show"]');
		INSERT INTO season(id,tv_id,season_num,name) VALUES(71,70,1,'Secret Season'),(81,80,1,'Shown Season');
		INSERT INTO episode(id,season_id,episode_num,title) VALUES(72,71,1,'Secret Ep'),(83,81,1,'Hidden Ep'),(82,81,2,'Shown Ep');
		INSERT INTO episode_media(id,episode_id,media_id,sort_order) VALUES(100,72,90,0),(101,82,91,0),(102,83,92,0)`)
	if err != nil {
		t.Fatal(err)
	}
	h := &Handler{App: &app.App{DB: db}}
	call := func(user int64, id string, fn func(*gin.Context)) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/library/"+id, nil)
		c.Params = gin.Params{{Key: "id", Value: id}}
		setUserCtx(c, user, "user", "user")
		fn(c)
		return w
	}
	denied := call(7, "2", h.ListLibraryAlbums)
	if denied.Code != http.StatusForbidden || !strings.Contains(denied.Body.String(), "library access denied") {
		t.Fatalf("outsider status=%d body=%s", denied.Code, denied.Body.String())
	}

	albums := call(9, "2", h.ListLibraryAlbums)
	if albums.Code != http.StatusOK || strings.Contains(albums.Body.String(), "Secret") || !strings.Contains(albums.Body.String(), `"title":"Visible"`) || !strings.Contains(albums.Body.String(), `"track_count":1`) || !strings.Contains(albums.Body.String(), `"total_duration":20`) {
		t.Fatalf("albums=%d %s", albums.Code, albums.Body.String())
	}
	artists := call(9, "2", h.ListLibraryArtists)
	if artists.Code != http.StatusOK || strings.Contains(artists.Body.String(), "Hidden Artist") || !strings.Contains(artists.Body.String(), `"name":"Ada"`) || !strings.Contains(artists.Body.String(), `"track_count":1`) {
		t.Fatalf("artists=%d %s", artists.Code, artists.Body.String())
	}
	genres := call(9, "2", h.ListLibraryGenres)
	if genres.Code != http.StatusOK || strings.Contains(genres.Body.String(), "HiddenGenre") || !strings.Contains(genres.Body.String(), `"genre":"Pop"`) {
		t.Fatalf("genres=%d %s", genres.Code, genres.Body.String())
	}
	tracks := call(9, "2", h.ListLibraryTracks)
	if tracks.Code != http.StatusOK || strings.Contains(tracks.Body.String(), "secret.mp3") || strings.Contains(tracks.Body.String(), "nope.mp3") || !strings.Contains(tracks.Body.String(), "song.mp3") {
		t.Fatalf("tracks=%d %s", tracks.Code, tracks.Body.String())
	}
	hiddenAlbum := call(9, "40", h.GetAlbum)
	if hiddenAlbum.Code != http.StatusNotFound {
		t.Fatalf("hidden album=%d %s", hiddenAlbum.Code, hiddenAlbum.Body.String())
	}
	visibleAlbum := call(9, "41", h.GetAlbum)
	if visibleAlbum.Code != http.StatusOK || strings.Contains(visibleAlbum.Body.String(), "Nope") || !strings.Contains(visibleAlbum.Body.String(), "Song") {
		t.Fatalf("album=%d %s", visibleAlbum.Code, visibleAlbum.Body.String())
	}
	play := call(9, "41", h.GetAlbumPlayTarget)
	if play.Code != http.StatusOK || !strings.Contains(play.Body.String(), `"media_id":51`) {
		t.Fatalf("play=%d %s", play.Code, play.Body.String())
	}
	for _, tc := range []struct {
		id string
		fn func(*gin.Context)
	}{{"40", h.ServeAlbumArtwork}, {"31", h.ServeArtistArtwork}, {"30", h.ServeArtistArtwork}} {
		got := call(9, tc.id, tc.fn)
		if got.Code == http.StatusForbidden {
			t.Fatalf("artwork %s status=%d body=%s", tc.id, got.Code, got.Body.String())
		}
	}

	series := call(9, "3", h.ListLibrarySeries)
	if series.Code != http.StatusOK || strings.Contains(series.Body.String(), "Hidden Show") || strings.Contains(series.Body.String(), "E:/tv/hidden/Show") || !strings.Contains(series.Body.String(), "Visible Show") || !strings.Contains(series.Body.String(), "E:/tv/allowed/Show") {
		t.Fatalf("series=%d %s", series.Code, series.Body.String())
	}
	var seriesBody struct {
		Items []struct {
			Title        string `json:"title"`
			EpisodeCount int64  `json:"episode_count"`
		} `json:"items"`
	}
	if err = json.Unmarshal(series.Body.Bytes(), &seriesBody); err != nil {
		t.Fatal(err)
	}
	if len(seriesBody.Items) != 1 || seriesBody.Items[0].Title != "Visible Show" || seriesBody.Items[0].EpisodeCount != 1 {
		t.Fatalf("series items=%s", series.Body.String())
	}
	if hiddenSeries := call(9, "70", h.GetSeries); hiddenSeries.Code != http.StatusNotFound {
		t.Fatalf("hidden series=%d %s", hiddenSeries.Code, hiddenSeries.Body.String())
	}
	episodes := call(9, "81", h.ListSeasonEpisodes)
	if episodes.Code != http.StatusOK || strings.Contains(episodes.Body.String(), "Hidden Ep") || !strings.Contains(episodes.Body.String(), "Shown Ep") {
		t.Fatalf("episodes=%d %s", episodes.Code, episodes.Body.String())
	}
	target := call(9, "80", h.GetSeriesPlayTarget)
	if target.Code != http.StatusOK || !strings.Contains(target.Body.String(), `"media_id":91`) {
		t.Fatalf("series play=%d %s", target.Code, target.Body.String())
	}

	fullAlbums := call(8, "2", h.ListLibraryAlbums)
	fullSeries := call(8, "3", h.ListLibrarySeries)
	if fullAlbums.Code != http.StatusOK || !strings.Contains(fullAlbums.Body.String(), "Secret") || fullSeries.Code != http.StatusOK || !strings.Contains(fullSeries.Body.String(), "Hidden Show") {
		t.Fatalf("full albums=%d %s series=%d %s", fullAlbums.Code, fullAlbums.Body.String(), fullSeries.Code, fullSeries.Body.String())
	}

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPatch, "/album/41", strings.NewReader(`{"title":"Renamed"}`))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Params = gin.Params{{Key: "id", Value: "41"}}
	setUserCtx(c, 9, "user", "folder")
	h.UpdateAlbum(c)
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "folder-scoped media aggregate unavailable") {
		t.Fatalf("update status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestMusicGETAndTVPlayTargetHonorCancelledRequestContext(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, _ := openPhotoGETWriteCountingDB(t)
	_, err := db.Exec(`INSERT INTO library(id,name,type,path) VALUES(2,'music','music','E:/music'),(3,'tv','tv','E:/tv');INSERT INTO music_artist(id,library_id,name,name_norm) VALUES(30,2,'Artist','artist');INSERT INTO music_album(id,library_id,title,title_norm,album_artist_id) VALUES(40,2,'Album','album',30);INSERT INTO series(id,library_id,title,title_norm) VALUES(70,3,'Show','show')`)
	if err != nil {
		t.Fatal(err)
	}
	h := &Handler{App: &app.App{DB: db}}
	tests := []struct {
		id, target string
		call       func(*gin.Context)
	}{{"2", "/library/2/albums", h.ListLibraryAlbums}, {"2", "/library/2/artists", h.ListLibraryArtists}, {"2", "/library/2/genres", h.ListLibraryGenres}, {"2", "/library/2/tracks", h.ListLibraryTracks}, {"40", "/album/40", h.GetAlbum}, {"40", "/album/40/play-target", h.GetAlbumPlayTarget}, {"40", "/album/40/artwork", h.ServeAlbumArtwork}, {"30", "/artist/30", h.GetArtist}, {"30", "/artist/30/albums", h.ListArtistAlbums}, {"2", "/library/2/genre/albums?genre=x", h.ListGenreAlbums}, {"70", "/series/70/play-target", h.GetSeriesPlayTarget}}
	for _, tc := range tests {
		t.Run(tc.target, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodGet, tc.target, nil).WithContext(ctx)
			c.Params = gin.Params{{Key: "id", Value: tc.id}}
			setUserCtx(c, 2, "admin", "admin")
			tc.call(c)
			if w.Code == http.StatusOK {
				t.Fatalf("status=200 body=%s", w.Body.String())
			}
			if strings.Contains(w.Body.String(), `"items"`) {
				t.Fatalf("partial body=%s", w.Body.String())
			}
		})
	}
}

func TestAlbumPlayTargetHidesUnpublishedMedia(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, _ := openPhotoGETWriteCountingDB(t)
	if _, err := db.Exec(`INSERT INTO library(id,name,type,path,enabled) VALUES(2,'music','music','E:/music',1);
		INSERT INTO user(id,username,password,role,can_play,library_scope) VALUES(1,'viewer','x','user',1,'all');
		INSERT INTO music_artist(id,library_id,name,name_norm) VALUES(30,2,'Artist','artist');
		INSERT INTO music_album(id,library_id,title,title_norm,album_artist_id) VALUES(40,2,'Album','album',30);
		INSERT INTO media(id,library_id,file_id,title,file_path,file_type,publication_state) VALUES
		(50,2,'audio-processing','Hidden','E:/music/hidden.mp3','audio','processing'),
		(51,2,'audio-degraded','Visible','E:/music/visible.mp3','audio','degraded');
		INSERT INTO music_track(id,album_id,media_id,track_number,title,sort_order) VALUES
		(60,40,50,1,'Hidden',1),(61,40,51,2,'Visible',2)`); err != nil {
		t.Fatal(err)
	}
	h := &Handler{App: &app.App{DB: db}}
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/album/40/play-target", nil)
	c.Params = gin.Params{{Key: "id", Value: "40"}}
	setUserCtx(c, 1, "user", "viewer")
	h.GetAlbumPlayTarget(c)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"media_id":51`) {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestSeriesPlayTargetHidesUnpublishedResumeAndFallbackMedia(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, _ := openPhotoGETWriteCountingDB(t)
	if _, err := db.Exec(`INSERT INTO library(id,name,type,path,enabled) VALUES(3,'tv','tv','E:/tv',1);
		INSERT INTO user(id,username,password,role,can_play,library_scope) VALUES(1,'viewer','x','user',1,'all');
		INSERT INTO series(id,library_id,title,title_norm) VALUES(70,3,'Show','show');
		INSERT INTO season(id,tv_id,season_num,name) VALUES(71,70,1,'Season 1');
		INSERT INTO episode(id,season_id,episode_num,title) VALUES(72,71,1,'Hidden'),(73,71,2,'Visible');
		INSERT INTO media(id,library_id,file_id,title,file_path,file_type,publication_state) VALUES
		(80,3,'video-processing','Hidden','E:/tv/hidden.mkv','video','processing'),
		(81,3,'video-degraded','Visible','E:/tv/visible.mkv','video','degraded');
		INSERT INTO episode_media(id,episode_id,media_id,sort_order) VALUES(90,72,80,0),(91,73,81,0);
		INSERT INTO play_progress(user_id,file_id,position,play_count,update_at) VALUES(1,'video-processing',120,1,'2026-07-21 12:00:00')`); err != nil {
		t.Fatal(err)
	}
	h := &Handler{App: &app.App{DB: db}}
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/series/70/play-target", nil)
	c.Params = gin.Params{{Key: "id", Value: "70"}}
	setUserCtx(c, 1, "user", "viewer")
	h.GetSeriesPlayTarget(c)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"media_id":81`) {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
}
