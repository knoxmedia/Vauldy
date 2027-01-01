package postingest

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"knox-media/internal/keystore"
)

func writeCopyFrameScript(t *testing.T, payload string) string {
	t.Helper()
	script := filepath.Join(t.TempDir(), "poster_frame.py")
	body := "#!/usr/bin/env python3\nimport shutil,sys\nshutil.copyfile(sys.argv[3], sys.argv[2])\n"
	// Wait: args are script, input, output, seek — payload must be embedded.
	body = "#!/usr/bin/env python3\nimport shutil,sys\nshutil.copyfile(" + strconvQuote(payload) + ", sys.argv[2])\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return script
}

func strconvQuote(s string) string {
	b := make([]byte, 0, len(s)+2)
	b = append(b, '"')
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '\\' || c == '"' {
			b = append(b, '\\', c)
		} else {
			b = append(b, c)
		}
	}
	return string(append(b, '"'))
}

func TestScreenGrabFallsBackToPyAVWhenFFmpegFails(t *testing.T) {
	payload := filepath.Join(t.TempDir(), "frame.jpg")
	if err := os.WriteFile(payload, []byte("\xff\xd8\xff\xd9fake"), 0o644); err != nil {
		t.Fatal(err)
	}
	script := writeCopyFrameScript(t, payload)
	t.Setenv("POWERMEDIA_POSTER_SCRIPT", script)

	py := "python3"
	if runtime.GOOS == "windows" {
		py = "python"
	}
	if _, err := exec.LookPath(py); err != nil {
		t.Skipf("%s not available", py)
	}
	t.Setenv("POWERMEDIA_POSTER_PYTHON", py)

	out := filepath.Join(t.TempDir(), "poster.jpg")
	r := &LocalPosterRunner{
		FFmpegPath: "/nonexistent/ffmpeg",
		RunFFmpeg: func(context.Context, *sql.DB, *keystore.Vault, string, int64, string, float64, float64, []string, []string, string) ([]byte, error) {
			return nil, errors.New("exit status 69")
		},
	}
	if err := r.screenGrab(context.Background(), 1, "/data/medias/x.mkv", 10, out); err != nil {
		t.Fatalf("screenGrab: %v", err)
	}
	st, err := os.Stat(out)
	if err != nil {
		t.Fatalf("output missing: %v", err)
	}
	if st.Size() == 0 {
		t.Fatal("output empty")
	}
}

func TestScreenGrabReturnsFFmpegErrorWhenPyAVAlsoUnavailable(t *testing.T) {
	t.Setenv("POWERMEDIA_POSTER_SCRIPT", filepath.Join(t.TempDir(), "missing.py"))
	t.Setenv("POWERMEDIA_POSTER_PYTHON", "python3")
	out := filepath.Join(t.TempDir(), "poster.jpg")
	r := &LocalPosterRunner{
		FFmpegPath: "/nonexistent/ffmpeg",
		RunFFmpeg: func(context.Context, *sql.DB, *keystore.Vault, string, int64, string, float64, float64, []string, []string, string) ([]byte, error) {
			return nil, errors.New("exit status 69")
		},
	}
	err := r.screenGrab(context.Background(), 1, "/data/medias/x.mkv", 10, out)
	if err == nil || err.Error() != "exit status 69" {
		t.Fatalf("want ffmpeg exit status 69, got %v", err)
	}
}
