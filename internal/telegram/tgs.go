package telegram

import (
	"compress/gzip"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

const (
	maxTGSJSON   = 2 << 20
	tgsTimeout   = 15 * time.Second
	tgsSize      = "256x256"
	tgsConverter = "lottieconverter"
)

type tempFile struct {
	*os.File
	dir string
}

func (t *tempFile) Close() error {
	err := t.File.Close()
	return errors.Join(err, os.RemoveAll(t.dir))
}

func convertTGS(ctx context.Context, src io.ReadCloser) (io.ReadCloser, error) {
	defer func() { _ = src.Close() }()
	bin, err := exec.LookPath(tgsConverter)
	if err != nil {
		return nil, err
	}
	zr, err := gzip.NewReader(src)
	if err != nil {
		return nil, err
	}
	defer func() { _ = zr.Close() }()

	dir, err := os.MkdirTemp("", "tgs-*")
	if err != nil {
		return nil, err
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.RemoveAll(dir)
		}
	}()

	inPath := filepath.Join(dir, "in.json")
	in, err := os.Create(inPath)
	if err != nil {
		return nil, err
	}
	n, err := io.Copy(in, io.LimitReader(zr, maxTGSJSON+1))
	closeErr := in.Close()
	if err != nil {
		return nil, err
	}
	if closeErr != nil {
		return nil, closeErr
	}
	if n > maxTGSJSON {
		return nil, errors.New("tgs json too large")
	}

	outPath := filepath.Join(dir, "out.gif")
	cctx, cancel := context.WithTimeout(ctx, tgsTimeout)
	defer cancel()
	if err := exec.CommandContext(cctx, bin, inPath, outPath, "gif", tgsSize).Run(); err != nil {
		return nil, err
	}
	out, err := os.Open(outPath)
	if err != nil {
		return nil, err
	}
	cleanup = false
	return &tempFile{File: out, dir: dir}, nil
}
