package preview

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"os"
	"strconv"
	"strings"
)

// captureSprite retries only the extraction step, before either artifact is published.
func (w *Worker) captureSprite(ctx context.Context, id int64, input string, duration int64, interval, count int, stage string) error {
	if count < 1 || count > maxThumbCount || interval < 1 {
		return errors.New("preview: invalid sampling parameters")
	}
	rows := (count + SpriteCols - 1) / SpriteCols
	// Selecting by time bucket works even when HEVC keyframes arrive out of order.
	// Allow half a second of timestamp jitter at a bucket boundary.
	sample := fmt.Sprintf("settb=1/1000,select='isnan(prev_selected_t)+not(eq(floor((t+0.5)/%d),floor((prev_selected_t+0.5)/%d)))'", interval, interval)
	// Discard non-key packets before decode and avoid full-resolution deblocking.
	fast := []string{"-skip_frame", "nokey", "-discard:v", "nokey", "-threads", "2", "-filter_threads", "1", "-skip_loop_filter", "all"}
	var first error
	for _, pre := range [][]string{fast, nil} {
		if pre == nil {
			sample = fmt.Sprintf("setpts=PTS-STARTPTS,fps=1/%d:round=up,settb=1/1000", interval)
		}
		filter := fmt.Sprintf("%s,scale=%d:%d,showinfo=checksum=0,setpts=N,tile=%dx%d:nb_frames=%d", sample, ThumbWidth, ThumbHeight, SpriteCols, rows, count)
		out, err := w.runFFmpegOnce(ctx, id, input, duration, pre, filter, stage)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			if pre == nil || !retryDecode(out, err) {
				return errors.Join(first, err, errorFromOutput(out))
			}
			err = fmt.Errorf("keyframe capture: %w", err)
		} else {
			err = checkSprite(stage, out, count, rows, interval)
			if err == nil {
				return nil
			}
			var pathErr *os.PathError
			if pre == nil || (errors.As(err, &pathErr) && !errors.Is(err, os.ErrNotExist)) {
				return errors.Join(first, err)
			}
		}
		if errGuard := validateCommitGuard(ctx); errGuard != nil {
			return errGuard
		}
		if removeErr := os.Remove(stage); removeErr != nil && !os.IsNotExist(removeErr) {
			return removeErr
		}
		first = err
	}
	return first
}

func retryDecode(out []byte, err error) bool {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	msg := strings.ToLower(string(out))
	if strings.Contains(msg, "no space left") || strings.Contains(msg, "permission denied") || strings.Contains(msg, "error writing") {
		return false
	}
	for _, s := range []string{"discard:v", "skip_frame", "error while decoding", "error submitting packet", "error opening decoder", "error initializing decoder", "no frame", "nothing was written"} {
		if strings.Contains(msg, s) {
			return true
		}
	}
	return false
}

// Tile pads its final row. Verify each real input sample before accepting a JPEG.
func sampleOrder(out []byte, count, interval int) ([]int, error) {
	order := make([]int, 0, count)
	seen := make([]bool, count)
	for _, line := range bytes.Split(out, []byte("\n")) {
		if !bytes.Contains(line, []byte("Parsed_showinfo_")) {
			continue
		}
		_, rest, ok := bytes.Cut(line, []byte("] n:"))
		if !ok {
			continue
		}
		// FFmpeg uses fixed-width fields, e.g. "n:1000 pts:10000000".
		index, stamp, ok := bytes.Cut(rest, []byte(" pts:"))
		if !ok {
			continue
		}
		n, err := strconv.Atoi(string(bytes.TrimSpace(index)))
		if err != nil || n != len(order) {
			return nil, errors.New("preview: invalid sample index")
		}
		raw, _, _ := bytes.Cut(bytes.TrimSpace(stamp), []byte(" "))
		pts, err := strconv.ParseInt(string(raw), 10, 64)
		slot := (pts + 500) / (int64(interval) * 1000)
		if err != nil || slot < 0 || slot >= int64(count) || seen[slot] {
			return nil, fmt.Errorf("preview: unexpected sample at %d ms", pts)
		}
		seen[slot] = true
		order = append(order, int(slot))
		if len(order) == count {
			return order, nil
		}
	}
	return nil, fmt.Errorf("preview: got %d of %d samples", len(order), count)
}

func checkSprite(path string, out []byte, count, rows, interval int) error {
	order, err := sampleOrder(out, count, interval)
	if err != nil {
		return err
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	img, err := jpeg.Decode(f)
	f.Close()
	if err != nil {
		return fmt.Errorf("preview: invalid sprite: %w", err)
	}
	if img.Bounds().Dx() != SpriteCols*ThumbWidth || img.Bounds().Dy() != rows*ThumbHeight {
		return fmt.Errorf("preview: unexpected sprite size %v", img.Bounds())
	}
	for i, slot := range order {
		if i != slot {
			return reorderSprite(path, img, order)
		}
	}
	return nil
}

// Most decoders emit chronological frames. Only re-encode when they do not.
func reorderSprite(path string, img image.Image, order []int) error {
	dst := image.NewRGBA(img.Bounds())
	origin := func(i int) image.Point { return image.Pt(i%SpriteCols*ThumbWidth, i/SpriteCols*ThumbHeight) }
	for i, slot := range order {
		rect := image.Rect(0, 0, ThumbWidth, ThumbHeight).Add(origin(slot))
		draw.Draw(dst, rect, img, origin(i), draw.Src)
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	return errors.Join(jpeg.Encode(f, dst, &jpeg.Options{Quality: 90}), f.Close())
}
