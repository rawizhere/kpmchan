// Package media checks uploads, removes their metadata and makes thumbnails.
package media

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"golang.org/x/sync/semaphore"

	"github.com/rawizhere/kpmchan/internal/board"
)

const (
	parallelJobs    = 2
	maxImageMB      = 90
	maxPending      = 8
	parallelEncodes = 1
	worthwhile      = 0.9
	maxName         = 100
)

const (
	errCorrupt     = board.Invalid("Файл повреждён или не читается.")
	errOnlyImages  = board.Invalid("Видео и аудио выключены, можно приложить только картинки.")
	errDimensions  = board.Invalid("Слишком большое разрешение.")
	errUnsupported = board.Invalid("Можно приложить JPEG, PNG, GIF, WebP, MP4, WebM, MKV, AVI, WMV, FLV, MP3 и OGG.")
)

// ErrBusy means that too many files are being processed and the same file may pass later.
var ErrBusy = errors.New("media queue full")

var storedName = regexp.MustCompile(`^[0-9a-f]{64}\.(jpg|png|gif|webp|mp4|webm|ogg|mp3)$`)

// Library keeps files under their SHA-256, so a repeated upload takes no extra space.
type Library struct {
	root    string
	pending chan struct{}
	jobs    *semaphore.Weighted
	encodes *semaphore.Weighted
}

func Open(root string) (*Library, error) {
	l := &Library{root: root, pending: make(chan struct{}, maxPending), jobs: semaphore.NewWeighted(parallelJobs), encodes: semaphore.NewWeighted(parallelEncodes)}
	if err := os.RemoveAll(l.TempDir()); err != nil {
		return nil, err
	}
	for _, dir := range []string{l.TempDir(), filepath.Join(root, "media"), filepath.Join(root, "thumb"), filepath.Join(root, "stickers"), filepath.Join(root, "cover")} {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return nil, err
		}
	}
	return l, nil
}

// TempDir is emptied on every start.
func (l *Library) TempDir() string { return filepath.Join(l.root, "tmp") }

// Staged is a processed upload that is not in the library yet.
type Staged struct {
	File board.File
	lib  *Library
	dir  string
}

// Stage processes one upload by the current settings. The caller must Discard the result.
func (l *Library) Stage(ctx context.Context, src io.Reader, name string, settings board.Settings) (*Staged, error) {
	select {
	case l.pending <- struct{}{}:
		defer func() { <-l.pending }()
	default:
		return nil, ErrBusy
	}
	dir, err := os.MkdirTemp(l.TempDir(), "up-")
	if err != nil {
		return nil, err
	}
	s := &Staged{lib: l, dir: dir}
	if err := s.process(ctx, src, name, settings); err != nil {
		s.Discard()
		return nil, err
	}
	return s, nil
}

func (s *Staged) process(ctx context.Context, src io.Reader, name string, settings board.Settings) error {
	reader := bufio.NewReader(src)
	head, err := reader.Peek(64)
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	spec, ok := sniff(head)
	if !ok {
		return errUnsupported
	}
	maxMB := settings.MaxFileMB
	if spec.kind == board.KindImage {
		maxMB = min(maxMB, maxImageMB)
	}
	limit := int64(maxMB) << 20
	original := sha256.New()
	size, err := copyFile(s.path("in"), io.TeeReader(io.LimitReader(reader, limit+1), original))
	if err != nil {
		return err
	}
	if size > limit {
		return board.Invalid(fmt.Sprintf("Файл больше %d МБ.", maxMB))
	}
	if spec.kind != board.KindImage && !settings.AudioVideo {
		return errOnlyImages
	}
	s.File = board.File{Kind: spec.kind, Ext: spec.ext, OriginalSHA: hex.EncodeToString(original.Sum(nil))}
	converted, err := s.convert(ctx, spec, settings, size)
	if err != nil {
		return err
	}
	if !converted && s.File.Kind == board.KindVideo && settings.CompressVideo {
		if err := s.compressVideo(ctx, settings.MaxVideoSide); err != nil {
			return err
		}
	}
	s.File.Name = cleanName(name, s.File.Ext)
	return s.seal()
}

func (s *Staged) convert(ctx context.Context, spec format, settings board.Settings, size int64) (bool, error) {
	weight := int64(1)
	if spec.kind == board.KindImage {
		// A 50 MP 16-bit PNG alone decodes to 400 MB. Reserve both slots before reading it.
		f, err := os.Open(s.path("in"))
		if err != nil {
			return false, err
		}
		cfg, _, err := image.DecodeConfig(f)
		_ = f.Close()
		if err != nil {
			return false, errCorrupt
		}
		if cfg.Width > maxSide || cfg.Height > maxSide || cfg.Width*cfg.Height > maxPixels {
			return false, errDimensions
		}
		if size > 24<<20 || cfg.Width*cfg.Height > 12_000_000 {
			weight = parallelJobs
		}
	}
	if err := s.lib.jobs.Acquire(ctx, weight); err != nil {
		return false, err
	}
	if spec.kind == board.KindImage {
		defer s.lib.jobs.Release(weight)
		return false, s.image(settings)
	}
	needsConvert, err := processAV(ctx, &s.File, spec, s.path("in"), s.path("media"), s.path("thumb"))
	s.lib.jobs.Release(1)
	if err != nil || !needsConvert {
		return false, err
	}
	if err := s.lib.encodes.Acquire(ctx, 1); err != nil {
		return false, err
	}
	defer s.lib.encodes.Release(1)
	maxSide := 0
	if settings.CompressVideo {
		maxSide = settings.MaxVideoSide
	}
	return true, transcodeAV(ctx, &s.File, spec, s.path("in"), s.path("media"), s.path("thumb"), maxSide)
}

// compressVideo waits in its own queue, so a long clip does not hold up pictures.
func (s *Staged) compressVideo(ctx context.Context, maxSide int) error {
	if err := s.lib.encodes.Acquire(ctx, 1); err != nil {
		return err
	}
	defer s.lib.encodes.Release(1)
	smaller, err := encodeVideo(ctx, s.File, s.path("media"), s.path("small"), maxSide)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		slog.WarnContext(ctx, "compress a video, keeping the original", "err", err)
		return nil
	}
	before, err := os.Stat(s.path("media"))
	if err != nil {
		return err
	}
	after, err := os.Stat(s.path("small"))
	if err != nil {
		return err
	}
	if float64(after.Size()) > float64(before.Size())*worthwhile {
		return nil
	}
	s.File = smaller
	return os.Rename(s.path("small"), s.path("media"))
}

func (s *Staged) image(settings board.Settings) error {
	src, err := os.ReadFile(s.path("in"))
	if err != nil {
		return err
	}
	clean, thumb, err := processImage(&s.File, src, settings)
	if err != nil {
		return err
	}
	return errors.Join(os.WriteFile(s.path("media"), clean, 0o640), os.WriteFile(s.path("thumb"), thumb, 0o640))
}

// seal hashes the cleaned file, so copies that differ only in metadata are one file.
func (s *Staged) seal() error {
	f, err := os.Open(s.path("media"))
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if s.File.Size, err = io.Copy(h, f); err != nil {
		return err
	}
	s.File.SHA256 = hex.EncodeToString(h.Sum(nil))
	return nil
}

func (s *Staged) path(name string) string { return filepath.Join(s.dir, name) }

// Keep moves the files into the library. Doing it twice is harmless.
func (s *Staged) Keep() error {
	if err := s.move("media", s.File.SourceName()); err != nil {
		return err
	}
	if s.File.ThumbExt == "" {
		return nil
	}
	return s.move("thumb", s.File.ThumbName())
}

func (s *Staged) move(kind, name string) error {
	dst := s.lib.path(kind, name)
	if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
		return err
	}
	return os.Rename(s.path(kind), dst)
}

// Discard removes the temporary files.
func (s *Staged) Discard() { _ = os.RemoveAll(s.dir) }

func (l *Library) path(kind, name string) string {
	return filepath.Join(l.root, kind, name[:2], name)
}

// Source returns the path of a stored original, or an error for a name the library never makes.
func (l *Library) Source(name string) (string, error) { return l.lookup("media", name) }

// Thumb is Source for thumbnails.
func (l *Library) Thumb(name string) (string, error) { return l.lookup("thumb", name) }

// Sticker returns the path of a synced WebP sticker by its Telegram file_unique_id.
func (l *Library) Sticker(id string) (string, error) {
	if !board.ValidStickerID(id) {
		return "", board.ErrNotFound
	}
	return filepath.Join(l.root, "stickers", id+".webp"), nil
}

// HasSticker reports whether a sticker file is already on disk.
func (l *Library) HasSticker(id string) bool {
	p, err := l.Sticker(id)
	if err != nil {
		return false
	}
	_, err = os.Stat(p)
	return err == nil
}

// SaveSticker writes a sticker WebP atomically into the stickers directory.
func (l *Library) SaveSticker(id string, src io.Reader) error {
	dst, err := l.Sticker(id)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(l.TempDir(), "stk-*.webp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	const limit = 2 << 20
	n, copyErr := io.Copy(tmp, io.LimitReader(src, limit+1))
	if n > limit {
		copyErr = board.Invalid("Стикер больше 2 МБ.")
	}
	closeErr := tmp.Close()
	if err := errors.Join(copyErr, closeErr); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, dst); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

func (l *Library) lookup(kind, name string) (string, error) {
	if !storedName.MatchString(name) {
		return "", board.ErrNotFound
	}
	return l.path(kind, name), nil
}

// Remove deletes a file and its thumbnail. Missing files are fine.
func (l *Library) Remove(f board.File) error {
	paths := []string{l.path("media", f.SourceName())}
	if f.ThumbExt != "" {
		paths = append(paths, l.path("thumb", f.ThumbName()))
	}
	for _, p := range paths {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func copyFile(path string, src io.Reader) (int64, error) {
	dst, err := os.Create(path)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(dst, src)
	return n, errors.Join(err, dst.Close())
}

// cleanName shows the uploaded name with the real extension.
func cleanName(name, ext string) string {
	name = board.NormalizeLine(filepath.Base(strings.ReplaceAll(name, `\`, "/")))
	name = strings.TrimSuffix(name, filepath.Ext(name))
	if name == "" || name == "." || name == "/" {
		name = "file"
	}
	count := 0
	for i := range name {
		if count == maxName {
			name = name[:i]
			break
		}
		count++
	}
	return name + "." + ext
}
