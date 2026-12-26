package media

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rawizhere/kpmchan/internal/board"
)

func sample(w, h int, alpha uint8) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetNRGBA(x, y, color.NRGBA{uint8(x), uint8(y), 90, alpha})
		}
	}
	return img
}

func jpegBytes(t testing.TB, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, sample(w, h, 255), nil); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func pngBytes(t testing.TB, alpha uint8) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, sample(30, 20, alpha)); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func segment(marker byte, payload string) []byte {
	out := []byte{0xff, marker, 0, 0}
	binary.BigEndian.PutUint16(out[2:], uint16(len(payload)+2))
	return append(out, payload...)
}

var small = func() board.Settings {
	s := board.DefaultSettings()
	s.MaxFileMB = 1
	return s
}()

func open(t *testing.T) *Library {
	t.Helper()
	l, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestJPEGLosesMetadataAndKeepsRotation(t *testing.T) {
	plain := jpegBytes(t, 600, 300)
	src := append([]byte{0xff, 0xd8}, orientationSegment(6)...)
	src = append(src, segment(0xe1, "http://ns.adobe.com/xap/1.0/ GPS")...)
	src = append(src, segment(0xe0, "JFXX\x00GPS")...)
	src = append(src, segment(0xe2, "MPF\x00GPS")...)
	src = append(src, segment(0xee, "GPS")...)
	src = append(src, segment(0xfe, "GPS comment")...)
	src = append(src, plain[2:]...)
	src = append(src, "Rar! GPS hidden archive"...)

	staged, err := open(t).Stage(t.Context(), bytes.NewReader(src), `C:\me\фото.jpeg`, small)
	if err != nil {
		t.Fatal(err)
	}
	defer staged.Discard()
	clean, err := os.ReadFile(staged.path("media"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(clean, []byte("GPS")) {
		t.Error("metadata is still there")
	}
	if _, got, _ := stripJPEG(clean); got != 6 {
		t.Errorf("orientation %d, want 6", got)
	}
	f := staged.File
	if f.Width != 300 || f.Height != 600 || f.ThumbWidth != 200 || f.ThumbHeight != 400 {
		t.Errorf("sizes %dx%d, thumb %dx%d", f.Width, f.Height, f.ThumbWidth, f.ThumbHeight)
	}
	if f.Name != "фото.jpg" {
		t.Errorf("name %q", f.Name)
	}
}

func TestPNGDropsTextAndTail(t *testing.T) {
	src := pngBytes(t, 100)
	text := []byte("\x00\x00\x00\x03tEXtGPS\x00\x00\x00\x00")
	dirty := bytes.Join([][]byte{src[:33], text, src[33:], []byte("GPS tail")}, nil)
	staged, err := open(t).Stage(t.Context(), bytes.NewReader(dirty), "a.png", small)
	if err != nil {
		t.Fatal(err)
	}
	defer staged.Discard()
	clean, _ := os.ReadFile(staged.path("media"))
	if !bytes.Equal(clean, src) {
		t.Error("cleaned file must equal the original without extra data")
	}
	if staged.File.ThumbExt != "png" {
		t.Error("a transparent picture needs a PNG thumbnail")
	}
}

func TestStripWebP(t *testing.T) {
	chunk := func(name, data string) string {
		size := make([]byte, 4)
		binary.LittleEndian.PutUint32(size, uint32(len(data)))
		return name + string(size) + data
	}
	body := "WEBP" + chunk("VP8X", "\x0c\x00\x00\x00\x00\x00\x00\x00\x00\x00") + chunk("VP8 ", "data") + chunk("EXIF", "GPS!") + chunk("META", "GPS!")
	src := []byte("RIFF\x00\x00\x00\x00" + body)
	binary.LittleEndian.PutUint32(src[4:], uint32(len(body)))
	got, err := stripWebP(src)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(got, []byte("GPS")) || got[20] != 0 || int(binary.LittleEndian.Uint32(got[4:])) != len(got)-8 {
		t.Errorf("bad output %q", got)
	}
}

func TestRejects(t *testing.T) {
	tests := map[string][]byte{
		"html":      []byte("<html><script>alert(1)</script>"),
		"empty":     {},
		"cut jpeg":  jpegBytes(t, 50, 50)[:200],
		"playlist":  []byte("#EXTM3U\nhttp://169.254.169.254/"),
		"too large": append(jpegBytes(t, 50, 50), make([]byte, 1<<20)...),
	}
	for name, src := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := open(t).Stage(t.Context(), bytes.NewReader(src), "x.jpg", small)
			if _, ok := errors.AsType[board.Invalid](err); !ok {
				t.Errorf("got %v, want a visitor error", err)
			}
		})
	}
}

func TestStoreAndRemove(t *testing.T) {
	l := open(t)
	staged, err := l.Stage(t.Context(), bytes.NewReader(jpegBytes(t, 50, 50)), "x.jpg", small)
	if err != nil {
		t.Fatal(err)
	}
	defer staged.Discard()
	if err := staged.Keep(); err != nil {
		t.Fatal(err)
	}
	path, err := l.Source(staged.File.SourceName())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Error(err)
	}
	if err := l.Remove(staged.File); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Error("file is still there")
	}
	if _, err := l.Source("../../etc/passwd"); err == nil {
		t.Error("path escape")
	}
}

func TestVideoAndAudio(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is not installed")
	}
	tests := []struct {
		name string
		args []string
		kind board.FileKind
	}{
		{"clip.mp4", []string{"-f", "lavfi", "-i", "testsrc=s=640x360:d=1", "-c:v", "libx264", "-pix_fmt", "yuv420p"}, board.KindVideo},
		{"clip.webm", []string{"-f", "lavfi", "-i", "testsrc=s=640x360:d=1", "-c:v", "libvpx"}, board.KindVideo},
		{"voice.ogg", []string{"-f", "lavfi", "-i", "sine=d=1", "-c:a", "libopus"}, board.KindAudio},
		{"song.mp3", []string{"-f", "lavfi", "-i", "sine=d=1", "-c:a", "libmp3lame"}, board.KindAudio},
		{"song.mp4", []string{"-f", "lavfi", "-i", "sine=d=1", "-c:a", "aac"}, board.KindAudio},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), tt.name)
			args := append([]string{"-v", "error"}, tt.args...)
			if out, err := exec.CommandContext(t.Context(), "ffmpeg", append(args, "-metadata", "title=GPS", path)...).CombinedOutput(); err != nil {
				t.Skipf("this ffmpeg cannot make the sample: %s", out)
			}
			src, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = src.Close() }()
			staged, err := open(t).Stage(t.Context(), src, tt.name, small)
			if err != nil {
				t.Fatal(err)
			}
			defer staged.Discard()
			f := staged.File
			if f.Kind != tt.kind || f.DurationMS < 900 || f.DurationMS > 1200 {
				t.Errorf("got %+v", f)
			}
			if tt.kind == board.KindVideo && (f.ThumbWidth != 400 || f.ThumbHeight != 225 || f.Width != 640) {
				t.Errorf("bad sizes %+v", f)
			}
			clean, _ := os.ReadFile(staged.path("media"))
			if bytes.Contains(clean, []byte("GPS")) {
				t.Error("metadata is still there")
			}
		})
	}
}

func TestCompressImages(t *testing.T) {
	settings := small
	settings.CompressImages, settings.MaxImageSide, settings.ImageQuality = true, 640, 75
	rotated := append([]byte{0xff, 0xd8}, orientationSegment(6)...)
	rotated = append(rotated, jpegBytes(t, 1600, 800)[2:]...)
	tests := []struct {
		name          string
		src           []byte
		width, height int
	}{
		{"large", rotated, 320, 640},
		{"tiny", pngBytes(t, 100), 30, 20},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			staged, err := open(t).Stage(t.Context(), bytes.NewReader(tt.src), "x.jpg", settings)
			if err != nil {
				t.Fatal(err)
			}
			defer staged.Discard()
			f := staged.File
			if f.Width != tt.width || f.Height != tt.height || f.Size > int64(len(tt.src)) {
				t.Errorf("got %dx%d, %d bytes of %d", f.Width, f.Height, f.Size, len(tt.src))
			}
			file, err := os.Open(staged.path("media"))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = file.Close() }()
			if cfg, _, err := image.DecodeConfig(file); err != nil || cfg.Width != tt.width {
				t.Errorf("stored %+v, %v", cfg, err)
			}
		})
	}
}

func TestConvertForeignVideo(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is not installed")
	}
	chapters := filepath.Join(t.TempDir(), "chapters.txt")
	if err := os.WriteFile(chapters, []byte(";FFMETADATA1\n[CHAPTER]\nTIMEBASE=1/1000\nSTART=0\nEND=900\ntitle=GPS chapter\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		args []string
	}{
		{"clip.mkv", []string{"-f", "lavfi", "-i", "testsrc=s=640x360:d=1", "-i", chapters, "-map_chapters", "1", "-c:v", "libx264", "-pix_fmt", "yuv420p"}},
		{"clip.avi", []string{"-f", "lavfi", "-i", "testsrc=s=640x360:d=1", "-c:v", "mpeg4"}},
		{"clip.wmv", []string{"-f", "lavfi", "-i", "testsrc=s=640x360:d=1", "-c:v", "wmv2"}},
		{"clip.flv", []string{"-f", "lavfi", "-i", "testsrc=s=640x360:d=1", "-c:v", "flv"}},
		{"clip.3gp", []string{"-f", "lavfi", "-i", "testsrc=s=352x288:d=1", "-c:v", "h263"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), tt.name)
			args := append([]string{"-v", "error"}, tt.args...)
			if out, err := exec.CommandContext(t.Context(), "ffmpeg", append(args, "-metadata", "title=GPS", path)...).CombinedOutput(); err != nil {
				t.Skipf("this ffmpeg cannot make the sample: %s", out)
			}
			src, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = src.Close() }()
			staged, err := open(t).Stage(t.Context(), src, tt.name, small)
			if err != nil {
				t.Fatal(err)
			}
			defer staged.Discard()
			f := staged.File
			if f.Kind != board.KindVideo || f.Ext != "mp4" || f.ThumbExt != "jpg" {
				t.Errorf("got %+v", f)
			}
			if tt.name == "clip.mkv" {
				chapters, err := exec.CommandContext(t.Context(), "ffprobe", "-v", "error", "-show_chapters", staged.path("media")).Output()
				if err != nil || len(chapters) != 0 {
					t.Errorf("chapters retained: %s %v", chapters, err)
				}
			}
			clean, _ := os.ReadFile(staged.path("media"))
			if bytes.Contains(clean, []byte("GPS")) {
				t.Error("metadata is still there")
			}
		})
	}
}

func TestCompressVideo(t *testing.T) {
	path := filepath.Join(t.TempDir(), "in.webm")
	out, err := exec.CommandContext(t.Context(), "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=1281x721:d=1",
		"-c:v", "libvpx", "-b:v", "6M", path).CombinedOutput()
	if err != nil {
		t.Skipf("this ffmpeg cannot make the sample: %s", out)
	}
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	settings := small
	settings.MaxFileMB, settings.CompressVideo, settings.MaxVideoSide = 40, true, 640
	staged, err := open(t).Stage(t.Context(), bytes.NewReader(src), "x.webm", settings)
	if err != nil {
		t.Fatal(err)
	}
	defer staged.Discard()
	f := staged.File
	if f.Ext != "mp4" || f.Name != "x.mp4" || f.Width != 640 || f.Height != 360 || f.Size >= int64(len(src)) || f.ThumbExt != "jpg" {
		t.Errorf("got %+v from %d bytes", f, len(src))
	}
}

func TestOnlyImages(t *testing.T) {
	settings := small
	settings.AudioVideo = false
	_, err := open(t).Stage(t.Context(), bytes.NewReader([]byte("OggS")), "x.ogg", settings)
	if !errors.Is(err, errOnlyImages) {
		t.Errorf("got %v", err)
	}
}

func FuzzStrip(f *testing.F) {
	f.Add(jpegBytes(f, 9, 9))
	f.Add(pngBytes(f, 255))
	f.Add([]byte("RIFF\x04\x00\x00\x00WEBP"))
	f.Fuzz(func(_ *testing.T, src []byte) {
		_, _, _ = stripJPEG(src)
		_, _ = stripPNG(src)
		_, _ = stripGIF(src)
		_, _ = stripWebP(src)
	})
}

func BenchmarkJPEGThumbnail(b *testing.B) {
	for _, width := range []int{320, 3840} {
		b.Run(fmt.Sprint(width), func(b *testing.B) {
			src := jpegBytes(b, width, width*9/16)
			settings := board.DefaultSettings()
			settings.CompressImages = false
			b.ReportAllocs()
			for b.Loop() {
				if _, _, err := processImage(&board.File{Ext: "jpg"}, src, settings); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestThumbnailSource(t *testing.T) {
	img := image.NewYCbCr(image.Rect(0, 0, 4*thumbBox, 4), image.YCbCrSubsampleRatio420)
	img.Y[0], img.Y[1], img.Y[img.YStride], img.Y[img.YStride+1] = 4, 8, 12, 16
	img.Cb[0], img.Cr[0] = 42, 83
	small := thumbnailSource(img)
	if small.Bounds() != image.Rect(0, 0, 2*thumbBox, 2) || small.At(0, 0) != (color.YCbCr{Y: 10, Cb: 42, Cr: 83}) || img.Y[0] != 4 {
		t.Fatal("wrong thumbnail pixels or modified original")
	}
	odd := image.NewYCbCr(image.Rect(0, 0, 4*thumbBox+1, 4), image.YCbCrSubsampleRatio420)
	if thumbnailSource(odd) != odd {
		t.Fatal("odd edge was cropped")
	}
}

func TestGIFPreservesAnimationWithoutMetadata(t *testing.T) {
	frame := image.NewPaletted(image.Rect(0, 0, 2, 2), color.Palette{color.Black, color.White})
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, &gif.GIF{Image: []*image.Paletted{frame, frame}, Delay: []int{1, 2}, LoopCount: 3}); err != nil {
		t.Fatal(err)
	}
	plain := buf.Bytes()
	dirty := bytes.Join([][]byte{plain[:len(plain)-1], []byte("!\xfe\x03GPS\x00!\xff\x0bXMP DataXMP\x03GPS\x00;GPS")}, nil)
	staged, err := open(t).Stage(t.Context(), bytes.NewReader(dirty), "a.gif", small)
	if err != nil {
		t.Fatal(err)
	}
	defer staged.Discard()
	clean, err := os.ReadFile(staged.path("media"))
	if err != nil || !bytes.Equal(clean, plain) {
		t.Errorf("animation changed or metadata retained: %v", err)
	}
	if _, err := open(t).Stage(t.Context(), bytes.NewReader(plain[:len(plain)-1]), "bad.gif", small); !errors.Is(err, errCorrupt) {
		t.Errorf("truncated animation: %v", err)
	}
}

func TestStickerTooLarge(t *testing.T) {
	lib := open(t)
	if err := lib.SaveSticker("sticker123", bytes.NewReader(make([]byte, 2<<20+1))); err == nil || lib.HasSticker("sticker123") {
		t.Fatal("saved a truncated sticker")
	}
}

func TestLongName(t *testing.T) {
	want := strings.Repeat("ф", maxName) + ".jpg"
	if got := cleanName(strings.Repeat("ф", maxName+1)+".jpeg", "jpg"); got != want {
		t.Errorf("name: %q", got)
	}
}
