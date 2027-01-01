package handler

import (
	"context"
	"sort"
	"strings"

	"github.com/gin-gonic/gin"
)

type scopedMusicTrack struct {
	AlbumID  int64
	ArtistID int64
	MediaID  int64
	Duration int64
	Genre    string
	Path     string
}

type scopedEpisode struct {
	SeriesID  int64
	SeasonID  int64
	EpisodeID int64
	MediaID   int64
	Path      string
}

func (h *Handler) visibleMusicTracks(ctx context.Context, libraryID int64, folders []string) ([]scopedMusicTrack, error) {
	rows, err := h.App.DB.QueryContext(ctx, `
		SELECT mt.album_id, COALESCE(a.album_artist_id, 0), mt.media_id, COALESCE(m.duration, 0),
			COALESCE(NULLIF(TRIM(a.genre), ''), '未知流派'), COALESCE(m.file_path, '')
		FROM music_track mt
		JOIN media m ON m.id = mt.media_id
		JOIN music_album a ON a.id = mt.album_id
		WHERE m.library_id = ? AND m.status = 'active' AND `+mediaPublicationVisiblePredicate("m")+`
		ORDER BY mt.sort_order ASC, COALESCE(mt.track_number, 0) ASC, mt.id ASC
	`, libraryID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]scopedMusicTrack, 0)
	for rows.Next() {
		var track scopedMusicTrack
		if err := rows.Scan(&track.AlbumID, &track.ArtistID, &track.MediaID, &track.Duration, &track.Genre, &track.Path); err != nil {
			return nil, err
		}
		if !folderAllowsMedia(folders, track.Path) {
			continue
		}
		out = append(out, track)
	}
	return out, rows.Err()
}

func (h *Handler) scopeAlbumList(ctx context.Context, libraryID int64, folders []string, items []gin.H) ([]gin.H, error) {
	if len(folders) == 0 {
		return items, nil
	}
	tracks, err := h.visibleMusicTracks(ctx, libraryID, folders)
	if err != nil {
		return nil, err
	}
	return filterAlbumItems(items, tracks), nil
}

func filterAlbumItems(items []gin.H, tracks []scopedMusicTrack) []gin.H {
	type stats struct{ tracks, duration int64 }
	byAlbum := map[int64]stats{}
	for _, track := range tracks {
		item := byAlbum[track.AlbumID]
		item.tracks++
		item.duration += track.Duration
		byAlbum[track.AlbumID] = item
	}
	out := make([]gin.H, 0)
	for _, item := range items {
		stats, ok := byAlbum[ginInt64(item["id"])]
		if !ok || stats.tracks == 0 {
			continue
		}
		item["track_count"] = stats.tracks
		item["total_duration"] = stats.duration
		out = append(out, item)
	}
	return out
}

func filterArtistItems(items []gin.H, tracks []scopedMusicTrack) []gin.H {
	albums := map[int64]map[int64]struct{}{}
	counts := map[int64]int64{}
	for _, track := range tracks {
		if track.ArtistID <= 0 {
			continue
		}
		if albums[track.ArtistID] == nil {
			albums[track.ArtistID] = map[int64]struct{}{}
		}
		albums[track.ArtistID][track.AlbumID] = struct{}{}
		counts[track.ArtistID]++
	}
	out := make([]gin.H, 0)
	for _, item := range items {
		id := ginInt64(item["id"])
		if counts[id] == 0 {
			continue
		}
		item["album_count"] = int64(len(albums[id]))
		item["track_count"] = counts[id]
		out = append(out, item)
	}
	return out
}

func artistScopeCounts(tracks []scopedMusicTrack, artistID int64) (albums, tracksN int64) {
	seen := map[int64]struct{}{}
	for _, track := range tracks {
		if track.ArtistID != artistID {
			continue
		}
		seen[track.AlbumID] = struct{}{}
		tracksN++
	}
	return int64(len(seen)), tracksN
}

func scopedGenreItems(tracks []scopedMusicTrack) []gin.H {
	type agg struct {
		albums map[int64]struct{}
		tracks int64
	}
	byName := map[string]*agg{}
	names := make([]string, 0)
	for _, track := range tracks {
		name := track.Genre
		if strings.TrimSpace(name) == "" {
			name = "未知流派"
		}
		item := byName[name]
		if item == nil {
			item = &agg{albums: map[int64]struct{}{}}
			byName[name] = item
			names = append(names, name)
		}
		item.albums[track.AlbumID] = struct{}{}
		item.tracks++
	}
	sort.Slice(names, func(i, j int) bool { return strings.ToLower(names[i]) < strings.ToLower(names[j]) })
	out := make([]gin.H, 0, len(names))
	for _, name := range names {
		item := byName[name]
		out = append(out, gin.H{"genre": name, "album_count": int64(len(item.albums)), "track_count": item.tracks})
	}
	return out
}

func filterMediaPathItems(items []gin.H, folders []string) []gin.H {
	if len(folders) == 0 {
		return items
	}
	out := make([]gin.H, 0)
	for _, item := range items {
		path, _ := item["file_path"].(string)
		if folderAllowsMedia(folders, path) {
			out = append(out, item)
		}
	}
	return out
}

func (h *Handler) albumVisibleToFolders(ctx context.Context, albumID int64, folders []string) (bool, error) {
	rows, err := h.App.DB.QueryContext(ctx, `
		SELECT COALESCE(m.file_path, '')
		FROM music_track mt
		JOIN media m ON m.id = mt.media_id
		WHERE mt.album_id = ? AND m.status = 'active' AND `+mediaPublicationVisiblePredicate("m"), albumID)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var path string
		if err := rows.Scan(&path); err != nil {
			return false, err
		}
		if folderAllowsMedia(folders, path) {
			return true, nil
		}
	}
	return false, rows.Err()
}

func (h *Handler) firstVisibleAlbumTrack(ctx context.Context, albumID int64, folders []string) (int64, bool, error) {
	rows, err := h.App.DB.QueryContext(ctx, `
		SELECT mt.media_id, COALESCE(m.file_path, '')
		FROM music_track mt
		JOIN media m ON m.id = mt.media_id
		WHERE mt.album_id = ? AND m.status = 'active' AND `+mediaPublicationVisiblePredicate("m")+`
		ORDER BY mt.sort_order ASC, COALESCE(mt.track_number, 0) ASC, mt.id ASC
	`, albumID)
	if err != nil {
		return 0, false, err
	}
	defer rows.Close()
	for rows.Next() {
		var mediaID int64
		var path string
		if err := rows.Scan(&mediaID, &path); err != nil {
			return 0, false, err
		}
		if folderAllowsMedia(folders, path) {
			return mediaID, true, nil
		}
	}
	return 0, false, rows.Err()
}

func (h *Handler) artistVisibleToFolders(ctx context.Context, artistID int64, folders []string) (bool, error) {
	rows, err := h.App.DB.QueryContext(ctx, `
		SELECT COALESCE(m.file_path, '')
		FROM music_track mt
		JOIN music_album a ON a.id = mt.album_id
		JOIN media m ON m.id = mt.media_id
		WHERE a.album_artist_id = ? AND m.status = 'active' AND `+mediaPublicationVisiblePredicate("m"), artistID)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var path string
		if err := rows.Scan(&path); err != nil {
			return false, err
		}
		if folderAllowsMedia(folders, path) {
			return true, nil
		}
	}
	return false, rows.Err()
}

func (h *Handler) visibleEpisodes(ctx context.Context, libraryID, seriesID, seasonID int64, folders []string) ([]scopedEpisode, error) {
	query := `
		SELECT se.tv_id, se.id, ep.id, m.id, COALESCE(m.file_path, '')
		FROM episode_media em
		JOIN episode ep ON ep.id = em.episode_id
		JOIN season se ON se.id = ep.season_id
		JOIN series s ON s.id = se.tv_id
		JOIN media m ON m.id = em.media_id
		WHERE ` + mediaPublicationVisiblePredicate("m")
	args := make([]any, 0, 2)
	if libraryID > 0 {
		query += ` AND s.library_id = ?`
		args = append(args, libraryID)
	}
	if seriesID > 0 {
		query += ` AND s.id = ?`
		args = append(args, seriesID)
	}
	if seasonID > 0 {
		query += ` AND se.id = ?`
		args = append(args, seasonID)
	}
	rows, err := h.App.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]scopedEpisode, 0)
	for rows.Next() {
		var ep scopedEpisode
		if err := rows.Scan(&ep.SeriesID, &ep.SeasonID, &ep.EpisodeID, &ep.MediaID, &ep.Path); err != nil {
			return nil, err
		}
		if !folderAllowsMedia(folders, ep.Path) {
			continue
		}
		out = append(out, ep)
	}
	return out, rows.Err()
}

func scopeSeriesItems(items []gin.H, episodes []scopedEpisode, folders []string) []gin.H {
	seasons := map[int64]map[int64]struct{}{}
	episodeIDs := map[int64]map[int64]struct{}{}
	for _, ep := range episodes {
		if seasons[ep.SeriesID] == nil {
			seasons[ep.SeriesID] = map[int64]struct{}{}
		}
		seasons[ep.SeriesID][ep.SeasonID] = struct{}{}
		if episodeIDs[ep.SeriesID] == nil {
			episodeIDs[ep.SeriesID] = map[int64]struct{}{}
		}
		episodeIDs[ep.SeriesID][ep.EpisodeID] = struct{}{}
	}
	out := make([]gin.H, 0)
	for _, item := range items {
		id := ginInt64(item["id"])
		if len(episodeIDs[id]) == 0 {
			continue
		}
		item["season_count"] = int64(len(seasons[id]))
		item["episode_count"] = int64(len(episodeIDs[id]))
		if paths, ok := item["folder_paths"].([]string); ok {
			item["folder_paths"] = grantVisiblePaths(paths, folders)
		}
		out = append(out, item)
	}
	return out
}

func scopeSeasonItems(items []gin.H, episodes []scopedEpisode) []gin.H {
	counts := map[int64]map[int64]struct{}{}
	for _, ep := range episodes {
		if counts[ep.SeasonID] == nil {
			counts[ep.SeasonID] = map[int64]struct{}{}
		}
		counts[ep.SeasonID][ep.EpisodeID] = struct{}{}
	}
	out := make([]gin.H, 0)
	for _, item := range items {
		id := ginInt64(item["id"])
		if len(counts[id]) == 0 {
			continue
		}
		item["episode_count"] = int64(len(counts[id]))
		out = append(out, item)
	}
	return out
}

func grantVisiblePaths(paths, folders []string) []string {
	out := make([]string, 0)
	for _, path := range paths {
		if pathMatchesAnyFolder(path, folders) {
			out = append(out, path)
		}
	}
	return out
}

func (h *Handler) countUnlinkedInFolders(ctx context.Context, libraryID int64, fileType string, folders []string) (int64, error) {
	missing := `NOT EXISTS(SELECT 1 FROM music_track mt WHERE mt.media_id=m.id)`
	if fileType == "video" {
		missing = `NOT EXISTS(SELECT 1 FROM episode_media em WHERE em.media_id=m.id)`
	}
	rows, err := h.App.DB.QueryContext(ctx, `
		SELECT COALESCE(m.file_path, '') FROM media m
		WHERE m.library_id = ? AND m.status = 'active' AND m.file_type = ? AND `+missing, libraryID, fileType)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var n int64
	for rows.Next() {
		var path string
		if err := rows.Scan(&path); err != nil {
			return 0, err
		}
		if folderAllowsMedia(folders, path) {
			n++
		}
	}
	return n, rows.Err()
}

func ginInt64(v any) int64 {
	switch n := v.(type) {
	case int64:
		return n
	case int:
		return int64(n)
	default:
		return 0
	}
}
