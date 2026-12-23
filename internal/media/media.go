// Package media checks uploads, removes their metadata and makes thumbnails.
package media

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"golang.org/x/sync/semaphore"

	"github.com/rawizhere/kpmchan/internal/board"
)

const (
	parallelJobs    = 2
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

var storedName = regexp.MustCompile(`^[0-9a-f]{64}\.(jpg|png|gif|webp|mp4|webm|ogg|mp3)$`)

// Library keeps files under their SHA-256, so a repeated upload takes no extra space.
type Library struct {
	root    string
	jobs    *semaphore.Weighted
	encodes *semaphore.Weighted
}

func Open(root string) (*Library, error) {
	l := &Library{root: root, jobs: semaphore.NewWeighted(parallelJobs), encodes: semaphore.NewWeighted(parallelEncodes)}
	if err := os.RemoveAll(l.TempDir()); err != nil {
		return nil, err
	}
	for _, dir := range []string{l.TempDir(), filepath.Join(root, "media"), filepath.Join(root, "thumb"), filepath.Join(root, "stickers")} {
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
	limit := int64(settings.MaxFileMB) << 20
	size, err := copyFile(s.path("in"), io.LimitReader(src, limit+1))
	if err != nil {
		return err
	}
	if size > limit {
		return board.Invalid(fmt.Sprintf("Файл больше %d МБ.", settings.MaxFileMB))
	}
	head, err := readHead(s.path("in"))
	if err != nil {
		return err
	}
	spec, ok := sniff(head)
	if !ok {
		return errUnsupported
	}
	if spec.kind != board.KindImage && !settings.AudioVideo {
		return errOnlyImages
	}
	s.File = board.File{Kind: spec.kind, Ext: spec.ext}
	converted, err := s.convert(ctx, spec, settings)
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

func (s *Staged) convert(ctx context.Context, spec format, settings board.Settings) (bool, error) {
	if err := s.lib.jobs.Acquire(ctx, 1); err != nil {
		return false, err
	}
	if spec.kind == board.KindImage {
		defer s.lib.jobs.Release(1)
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
	_, copyErr := io.Copy(tmp, io.LimitReader(src, 2<<20))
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

func readHead(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	head := make([]byte, 64)
	n, err := io.ReadFull(f, head)
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		err = nil
	}
	return head[:n], err
}

// cleanName shows the uploaded name with the real extension.
func cleanName(name, ext string) string {
	name = board.NormalizeLine(filepath.Base(strings.ReplaceAll(name, `\`, "/")))
	name = strings.TrimSuffix(name, filepath.Ext(name))
	if name == "" || name == "." || name == "/" {
		name = "file"
	}
	for utf8.RuneCountInString(name) > maxName {
		_, w := utf8.DecodeLastRuneInString(name)
		name = name[:len(name)-w]
	}
	return name + "." + ext
}
