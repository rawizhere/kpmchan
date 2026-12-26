package media

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/jpeg"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"time"

	"github.com/rawizhere/kpmchan/internal/board"
)

const (
	ffmpegTimeout = time.Minute
	encodeTimeout = 3 * time.Minute
)

type probe struct {
	Format struct {
		Duration string `json:"duration"`
	} `json:"format"`
	Streams []struct {
		Type        string `json:"codec_type"`
		Codec       string `json:"codec_name"`
		Width       int    `json:"width"`
		Height      int    `json:"height"`
		Disposition struct {
			Cover int `json:"attached_pic"`
		} `json:"disposition"`
	} `json:"streams"`
}

// processAV copies native streams without metadata, or reports convert=true when transcoding is needed.
func processAV(ctx context.Context, f *board.File, spec format, in, out, poster string) (convert bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, ffmpegTimeout)
	defer cancel()

	hasVideo, needsConvert, err := inspect(ctx, f, spec, in)
	if err != nil {
		return false, err
	}
	if needsConvert {
		return true, nil
	}
	args := append(cleanInput(spec, in), "-map", "0:V:0?", "-map", "0:a:0?", "-c", "copy")
	if spec.muxer == "mp4" {
		args = append(args, "-movflags", "+faststart")
	}
	if _, err := run(ctx, "ffmpeg", append(args, "-f", spec.muxer, "-y", out)...); err != nil {
		return false, err
	}
	if !hasVideo {
		return false, nil
	}
	return false, makePoster(ctx, f, spec, out, poster)
}

// inspect checks the dimensions and decides whether the file can be stream-copied or needs transcoding.
func inspect(ctx context.Context, f *board.File, spec format, in string) (hasVideo, needsConvert bool, err error) {
	raw, err := run(ctx, "ffprobe", append(input(spec, in), "-of", "json", "-show_entries",
		"format=duration:stream=codec_type,codec_name,width,height:stream_disposition=attached_pic")...)
	if err != nil {
		return false, false, err
	}
	var info probe
	if err := json.Unmarshal(raw, &info); err != nil {
		return false, false, fmt.Errorf("ffprobe output: %w", err)
	}
	hasAudio := false
	needsConvert = spec.convert
	for _, s := range info.Streams {
		isVideo := s.Type == "video" && s.Disposition.Cover == 0
		if !isVideo && s.Type != "audio" {
			continue
		}
		if !spec.convert && !slices.Contains(spec.codecs, s.Codec) {
			needsConvert = true
		}
		if isVideo && !hasVideo {
			f.Width, f.Height = s.Width, s.Height
		}
		hasVideo = hasVideo || isVideo
		hasAudio = hasAudio || s.Type == "audio"
	}
	switch {
	case !hasVideo && !hasAudio:
		return false, false, errCorrupt
	case f.Width > maxSide || f.Height > maxSide || f.Width*f.Height > maxPixels:
		return false, false, errDimensions
	case !hasVideo:
		f.Kind = board.KindAudio
	}
	if sec, err := strconv.ParseFloat(info.Format.Duration, 64); err == nil && sec > 0 {
		f.DurationMS = int64(sec * 1000)
	}
	return hasVideo, needsConvert, nil
}

func makePoster(ctx context.Context, f *board.File, spec format, in, poster string) error {
	at := min(float64(f.DurationMS)/10_000, 3)
	args := append([]string{"-ss", strconv.FormatFloat(at, 'f', 2, 64)}, input(spec, in)...)
	args = append(args, "-frames:v", "1", "-vf",
		fmt.Sprintf("scale=w='min(%[1]d,iw)':h='min(%[1]d,ih)':force_original_aspect_ratio=decrease", thumbBox),
		"-c:v", "mjpeg", "-pix_fmt", "yuvj420p", "-strict", "unofficial", "-q:v", "4", "-f", "image2", "-update", "1", "-y", poster)
	if _, err := run(ctx, "ffmpeg", args...); err != nil {
		return err
	}
	file, err := os.Open(poster)
	if err != nil {
		return errCorrupt
	}
	defer func() { _ = file.Close() }()
	cfg, err := jpeg.DecodeConfig(file)
	if err != nil {
		return errCorrupt
	}
	f.ThumbExt, f.ThumbWidth, f.ThumbHeight = "jpg", cfg.Width, cfg.Height
	if (cfg.Width > cfg.Height) != (f.Width > f.Height) && cfg.Width != cfg.Height {
		f.Width, f.Height = f.Height, f.Width
	}
	return nil
}

// encodeMP4 transcodes in to MP4 (H.264/AAC or audio-only) and returns whether the result has video.
func encodeMP4(ctx context.Context, f *board.File, spec format, in, out string, maxSide int) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, encodeTimeout)
	defer cancel()
	args := cleanInput(spec, in)
	if f.Kind == board.KindVideo {
		fit := "scale=trunc(iw/2)*2:trunc(ih/2)*2"
		if maxSide > 0 {
			fit = fmt.Sprintf("scale=w='min(%[1]d,iw)':h='min(%[1]d,ih)':force_original_aspect_ratio=decrease:force_divisible_by=2", maxSide)
		}
		args = append(args, "-map", "0:V:0", "-map", "0:a:0?",
			"-vf", fit, "-c:v", "libx264", "-preset", "veryfast", "-crf", "26", "-pix_fmt", "yuv420p", "-threads", "2")
	} else {
		args = append(args, "-vn", "-map", "0:a:0")
	}
	args = append(args, "-c:a", "aac", "-b:a", "128k", "-movflags", "+faststart", "-f", mp4Format.muxer, "-y", out)
	if _, err := run(ctx, "ffmpeg", args...); err != nil {
		return false, err
	}
	f.Ext = mp4Format.ext
	hasVideo, _, err := inspect(ctx, f, mp4Format, out)
	return hasVideo, err
}

// transcodeAV turns non-native video or audio into MP4 (H.264/AAC) and builds a poster when there is video.
func transcodeAV(ctx context.Context, f *board.File, spec format, in, out, poster string, maxSide int) error {
	hasVideo, err := encodeMP4(ctx, f, spec, in, out, maxSide)
	if err != nil || !hasVideo {
		return err
	}
	return makePoster(ctx, f, mp4Format, out, poster)
}

// encodeVideo makes an H.264 copy that fits into a square of maxSide and returns its description.
func encodeVideo(ctx context.Context, f board.File, in, out string, maxSide int) (board.File, error) {
	spec := webmFormat
	if f.Ext == mp4Format.ext {
		spec = mp4Format
	}
	_, err := encodeMP4(ctx, &f, spec, in, out, maxSide)
	return f, err
}

// Both stream copy and transcoding must drop source metadata.
func cleanInput(spec format, path string) []string {
	return append(input(spec, path), "-map_metadata", "-1", "-map_metadata:s", "-1", "-map_chapters", "-1", "-fflags", "+bitexact")
}

// input pins the demuxer and allows only local files, so a playlist cannot make ffmpeg open a URL.
func input(spec format, path string) []string {
	return []string{"-v", "error", "-protocol_whitelist", "file", "-f", spec.demuxer, "-i", path}
}

func run(ctx context.Context, name string, args ...string) ([]byte, error) {
	if name == "ffmpeg" {
		args = append([]string{"-nostdin", "-threads", "1"}, args...)
	}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH")}
	cmd.WaitDelay = time.Second
	// Output keeps only a bounded sample of stderr on failure.
	stdout, err := cmd.Output()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return stdout, nil
	case ctx.Err() != nil:
		return nil, fmt.Errorf("%s: %w", name, ctx.Err())
	case errors.As(err, &exit):
		return nil, fmt.Errorf("%w: %s: %.300s", errCorrupt, name, exit.Stderr)
	}
	return nil, fmt.Errorf("%s: %w", name, err)
}
