package preview

import (
	"context"
	"database/sql"
	"encoding/hex"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"knox-media/internal/crypto"
	"knox-media/internal/keystore"
	"knox-media/internal/storage"
	"knox-media/internal/store"
)

// Set PREVIEW_VIDEO to an absolute MP4 path and PREVIEW_SECONDS to its duration.
// Use a fast-start MP4 for the non-seekable encrypted input.
func TestPreviewCaptureIntegration(t *testing.T) {
	path := os.Getenv("PREVIEW_VIDEO")
	if path == "" {
		t.Skip("set PREVIEW_VIDEO to exercise real FFmpeg")
	}
	seconds, err := strconv.ParseInt(os.Getenv("PREVIEW_SECONDS"), 10, 64)
	if err != nil || seconds <= 0 {
		t.Fatal("set PREVIEW_SECONDS to a positive duration")
	}
	for _, encrypted := range []bool{false, true} {
		t.Run("encrypted="+strconv.FormatBool(encrypted), func(t *testing.T) {
			ctx := context.Background()
			dir := t.TempDir()
			db, err := store.OpenSQLite(":memory:")
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			vault, err := keystore.NewVault("preview-integration", "")
			if err != nil {
				t.Fatal(err)
			}
			exec := func(q string, args ...any) {
				t.Helper()
				if _, err := db.Exec(q, args...); err != nil {
					t.Fatal(err)
				}
			}
			input := path
			exec("INSERT INTO library(id,name,type,path,encrypted_assets_enabled) VALUES(1,'lib','video',?,?)", dir, encrypted)
			if encrypted {
				input = filepath.Join(dir, "video.enc")
			}
			exec("INSERT INTO media(id,library_id,file_id,title,file_path,file_type,format,status,duration) VALUES(1,1,'f','t',?,'video','mp4','active',?)", input, seconds)
			if encrypted {
				kek, err := vault.GetKEK(ctx)
				if err != nil {
					t.Fatal(err)
				}
				in, err := os.Open(path)
				if err != nil {
					t.Fatal(err)
				}
				defer in.Close()
				out, err := os.Create(input)
				if err != nil {
					t.Fatal(err)
				}
				res, err := crypto.EncryptFile(in, out, kek)
				closeErr := out.Close()
				if err != nil {
					t.Fatal(err)
				}
				if closeErr != nil {
					t.Fatal(closeErr)
				}
				exec("INSERT INTO media_encrypted_assets(media_id,enc_path,wrapped_dek,iv,plain_path,status) VALUES(1,?,?,?,?,'encrypted')", input, hex.EncodeToString(res.WrappedDEK), hex.EncodeToString(res.IV), filepath.Join(dir, "missing.mp4"))
			}
			interval, count := TaskParameters(seconds)
			exec("INSERT INTO preview_task(media_id,status,interval_sec,thumb_count) VALUES(1,'waiting',?,?)", interval, count)
			w := NewWorker(db, vault, &storage.DerivedAssetStore{DB: db, Vault: vault, BaseDir: dir}, "ffmpeg", dir)
			attempts := 0
			var elapsed time.Duration
			w.runFFmpegLive = func(ctx context.Context, db *sql.DB, v *keystore.Vault, bin string, id int64, path string, start, duration float64, pre, post []string, wd string, report func()) ([]byte, error) {
				attempts++
				begin := time.Now()
				defer func() { elapsed += time.Since(begin) }()
				return storage.RunFFmpegWithLiveness(ctx, db, v, bin, id, path, start, duration, pre, post, wd, report)
			}
			begin := time.Now()
			if err := w.RunOne(ctx, 1); err != nil {
				t.Fatal(err)
			}
			t.Logf("total=%dms ffmpeg=%dms attempts=%d", time.Since(begin).Milliseconds(), elapsed.Milliseconds(), attempts)
			var status string
			if err := db.QueryRow("SELECT status FROM preview_task WHERE media_id=1").Scan(&status); err != nil || status != "ready" {
				t.Fatalf("status=%s err=%v", status, err)
			}
		})
	}
}
