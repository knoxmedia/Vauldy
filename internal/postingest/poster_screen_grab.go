package postingest

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"knox-media/internal/storage"
)

// posterFrameScriptRel is the PyAV frame extractor under the install root.
// Used when the bundled ffmpeg cannot software-decode a codec (AV1 without
// libdav1d/libaom fails with exit status 69 on hardware-only builds).
const posterFrameScriptRel = "tools/poster_frame.py"

// screenGrab captures one poster frame to outPath.
// Tries ffmpeg first; on failure falls back to the recognition venv PyAV
// script so AV1 and other soft-undecodable sources still produce a poster.
func (r *LocalPosterRunner) screenGrab(ctx context.Context, mediaID int64, input string, snapSec int, outPath string) error {
	if r == nil {
		return errors.New("poster runner is nil")
	}
	// Drop any partial ffmpeg output before a retry/fallback.
	_ = os.Remove(outPath)

	ffErr := error(nil)
	if r.RunFFmpeg != nil || r.FFmpegPath != "" {
		_, ffErr = r.ffmpeg(ctx, mediaID, input, seekPreInput(snapSec, input), []string{"-frames:v", "1", "-q:v", "3", outPath})
		if ffErr == nil && nonEmptyFile(outPath) {
			return nil
		}
		if isContextDone(ctx, ffErr) {
			return contextErr(ctx, ffErr)
		}
	}

	pyErr := r.screenGrabPyAV(ctx, input, snapSec, outPath)
	if pyErr == nil && nonEmptyFile(outPath) {
		return nil
	}
	if isContextDone(ctx, pyErr) || isContextDone(ctx, ffErr) {
		return contextErr(ctx, firstNonNil(pyErr, ffErr))
	}
	// Prefer the ffmpeg error when both fail — it is what the queue surfaces
	// today (e.g. "exit status 69") and keeps log continuity.
	if ffErr != nil {
		return ffErr
	}
	if pyErr != nil {
		return pyErr
	}
	return errors.New("local poster capture produced no file")
}

func (r *LocalPosterRunner) screenGrabPyAV(ctx context.Context, input string, snapSec int, outPath string) error {
	py := resolvePosterPython()
	script := resolvePosterScript()
	if py == "" || script == "" {
		return errors.New("poster python fallback unavailable")
	}
	if _, err := os.Stat(script); err != nil {
		return fmt.Errorf("poster frame script: %w", err)
	}
	// Never pass secrets; only paths and a non-negative seek.
	cmd := exec.CommandContext(ctx, py, script, input, outPath, strconv.Itoa(snapSec))
	cmd.Env = os.Environ()
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			return fmt.Errorf("poster pyav: %w", err)
		}
		return fmt.Errorf("poster pyav: %w: %s", err, msg)
	}
	return nil
}

// resolvePosterPython prefers the recognition venv (has PyAV) over PATH.
func resolvePosterPython() string {
	if p := strings.TrimSpace(os.Getenv("POWERMEDIA_POSTER_PYTHON")); p != "" {
		return p
	}
	root := installRoot()
	candidates := []string{}
	if root != "" {
		if runtime.GOOS == "windows" {
			candidates = append(candidates,
				filepath.Join(root, "tools", "recognition", ".venv", "Scripts", "python.exe"),
				filepath.Join(root, "tools", "recognition", ".venv", "Scripts", "pythonw.exe"),
			)
		} else {
			candidates = append(candidates,
				filepath.Join(root, "tools", "recognition", ".venv", "bin", "python3"),
				filepath.Join(root, "tools", "recognition", ".venv", "bin", "python"),
			)
		}
	}
	// PATH first segment is often the venv (startup.sh / systemd unit).
	for _, name := range []string{"python3", "python"} {
		if p, err := exec.LookPath(name); err == nil {
			candidates = append(candidates, p)
		}
	}
	for _, c := range candidates {
		if c == "" {
			continue
		}
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c
		}
	}
	if len(candidates) > 0 && candidates[0] != "" {
		return candidates[0]
	}
	if runtime.GOOS == "windows" {
		return "python"
	}
	return "python3"
}

func resolvePosterScript() string {
	if p := strings.TrimSpace(os.Getenv("POWERMEDIA_POSTER_SCRIPT")); p != "" {
		return p
	}
	root := installRoot()
	if root != "" {
		return filepath.Join(root, filepath.FromSlash(posterFrameScriptRel))
	}
	// Relative to process cwd (service starts in install root).
	return filepath.FromSlash(posterFrameScriptRel)
}

// installRoot walks up from the ffmpeg binary or cwd to the directory that
// contains tools/. Falls back to cwd when ffmpeg path is not under tools/.
func installRoot() string {
	if ff := strings.TrimSpace(os.Getenv("POWERMEDIA_FFMPEG")); ff != "" {
		if root := rootFromFFmpeg(ff); root != "" {
			return root
		}
	}
	if wd, err := os.Getwd(); err == nil {
		if _, err := os.Stat(filepath.Join(wd, "tools")); err == nil {
			return wd
		}
		// cwd may be data/ or a subdir; try parent briefly.
		parent := filepath.Dir(wd)
		if _, err := os.Stat(filepath.Join(parent, "tools")); err == nil {
			return parent
		}
	}
	return ""
}

func rootFromFFmpeg(ffmpegPath string) string {
	// …/tools/ffmpeg/bin/ffmpeg → …/ (install root with tools/)
	dir := filepath.Clean(filepath.Dir(ffmpegPath)) // …/bin
	dir = filepath.Dir(dir)                        // …/ffmpeg
	dir = filepath.Dir(dir)                        // …/tools
	if filepath.Base(dir) == "tools" {
		return filepath.Dir(dir)
	}
	return ""
}

func seekPreInput(snapSec int, path string) []string {
	return storage.PosterSeekPreInput(snapSec, path)
}

func isContextDone(ctx context.Context, err error) bool {
	if ctx != nil && ctx.Err() != nil {
		return true
	}
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

func contextErr(ctx context.Context, err error) error {
	if ctx != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

func firstNonNil(errs ...error) error {
	for _, e := range errs {
		if e != nil {
			return e
		}
	}
	return nil
}
