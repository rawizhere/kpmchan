package media

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"image/jpeg"
	"io/fs"
	"os"
	"path/filepath"
)

const coverBox = 320

// SaveCover re-encodes remote images as JPEG so nothing of the original file survives.
func (l *Library) SaveCover(src []byte) (name string, err error) {
	spec, ok := sniff(src)
	dec, known := decoders[spec.ext]
	if !ok || !known {
		return "", errCorrupt
	}
	cfg, err := dec.config(src)
	if err != nil {
		return "", errCorrupt
	}
	if cfg.Width > maxSide || cfg.Height > maxSide || cfg.Width*cfg.Height > maxPixels {
		return "", errDimensions
	}
	img, err := dec.decode(src)
	if err != nil {
		return "", errCorrupt
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, shrink(img, coverBox), &jpeg.Options{Quality: 82}); err != nil {
		return "", err
	}
	sum := sha256.Sum256(out.Bytes())
	name = hex.EncodeToString(sum[:]) + ".jpg"
	dst := l.path("cover", name)
	if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
		return "", err
	}
	tmp := filepath.Join(l.TempDir(), "cover-"+name)
	if err := os.WriteFile(tmp, out.Bytes(), 0o600); err != nil {
		return "", err
	}
	return name, os.Rename(tmp, dst)
}

func (l *Library) Cover(name string) (string, error) { return l.lookup("cover", name) }

func (l *Library) KeepCovers(names []string) error {
	keep := make(map[string]bool, len(names))
	for _, name := range names {
		keep[name] = true
	}
	return filepath.WalkDir(filepath.Join(l.root, "cover"), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || keep[d.Name()] {
			return err
		}
		return os.Remove(path)
	})
}
