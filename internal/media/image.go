package media

import (
	"bytes"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"

	"golang.org/x/image/draw"
	"golang.org/x/image/webp"

	"github.com/rawizhere/kpmchan/internal/board"
)

const (
	thumbBox  = 400
	maxPixels = 50_000_000
	maxSide   = 20_000
)

var decoders = map[string]struct {
	config func([]byte) (image.Config, error)
	decode func([]byte) (image.Image, error)
}{
	"jpg": {
		func(b []byte) (image.Config, error) { return jpeg.DecodeConfig(bytes.NewReader(b)) },
		func(b []byte) (image.Image, error) { return jpeg.Decode(bytes.NewReader(b)) },
	},
	"png": {
		func(b []byte) (image.Config, error) { return png.DecodeConfig(bytes.NewReader(b)) },
		func(b []byte) (image.Image, error) { return png.Decode(bytes.NewReader(b)) },
	},
	"gif": {
		func(b []byte) (image.Config, error) { return gif.DecodeConfig(bytes.NewReader(b)) },
		func(b []byte) (image.Image, error) { return gif.Decode(bytes.NewReader(b)) },
	},
	"webp": {
		func(b []byte) (image.Config, error) { return webp.DecodeConfig(bytes.NewReader(b)) },
		func(b []byte) (image.Image, error) { return webp.Decode(bytes.NewReader(b)) },
	},
}

// processImage returns the file to keep and fills in the dimensions and the thumbnail.
func processImage(f *board.File, src []byte, settings board.Settings) (clean, thumb []byte, err error) {
	orientation := 1
	clean = src
	switch f.Ext {
	case "jpg":
		clean, orientation, err = stripJPEG(src)
	case "gif":
		clean, err = stripGIF(src)
	case "png":
		clean, err = stripPNG(src)
	case "webp":
		if len(src) > 20 && string(src[12:16]) == "VP8X" && src[20]&0x02 != 0 {
			return nil, nil, board.Invalid("Анимированный WebP не поддерживается, загрузите GIF или WebM.")
		}
		clean, err = stripWebP(src)
	}
	if err != nil {
		return nil, nil, errCorrupt
	}
	dec := decoders[f.Ext]
	cfg, err := dec.config(clean)
	if err != nil {
		return nil, nil, errCorrupt
	}
	if cfg.Width > maxSide || cfg.Height > maxSide || cfg.Width*cfg.Height > maxPixels {
		return nil, nil, errDimensions
	}
	img, err := dec.decode(clean)
	if err != nil {
		return nil, nil, errCorrupt
	}
	small := orient(shrink(thumbnailSource(img), thumbBox), orientation)
	f.Fingerprint = fingerprint(small)
	f.Width, f.Height = cfg.Width, cfg.Height
	if orientation > 4 {
		f.Width, f.Height = f.Height, f.Width
	}
	if settings.CompressImages && f.Ext != "gif" {
		if clean, err = compressImage(f, clean, img, orientation, settings); err != nil {
			return nil, nil, err
		}
	}
	f.ThumbWidth, f.ThumbHeight = small.Bounds().Dx(), small.Bounds().Dy()

	var buf bytes.Buffer
	if small.Opaque() {
		f.ThumbExt = "jpg"
		err = jpeg.Encode(&buf, small, &jpeg.Options{Quality: 82})
	} else {
		f.ThumbExt = "png"
		err = png.Encode(&buf, small)
	}
	return clean, buf.Bytes(), err
}

// compressImage returns the source when the new file is not clearly smaller.
func compressImage(f *board.File, src []byte, img image.Image, orientation int, settings board.Settings) ([]byte, error) {
	opaque := false
	if o, ok := img.(interface{ Opaque() bool }); ok {
		opaque = o.Opaque()
	}
	large := max(f.Width, f.Height) > settings.MaxImageSide
	if !opaque && !large {
		return src, nil
	}
	if large || orientation != 1 {
		img = orient(shrink(img, settings.MaxImageSide), orientation)
	}
	var buf bytes.Buffer
	var err error
	ext := "jpg"
	if opaque {
		err = jpeg.Encode(&buf, img, &jpeg.Options{Quality: settings.ImageQuality})
	} else {
		ext, err = "png", png.Encode(&buf, img)
	}
	if err != nil || float64(buf.Len()) > float64(len(src))*worthwhile {
		return src, err
	}
	f.Ext, f.Width, f.Height = ext, img.Bounds().Dx(), img.Bounds().Dy()
	return buf.Bytes(), nil
}

// A 4:2:0 JPEG already has half-size chroma. Average each 2x2 luma block before the final resize.
func thumbnailSource(src image.Image) image.Image {
	img, ok := src.(*image.YCbCr)
	if !ok || img.SubsampleRatio != image.YCbCrSubsampleRatio420 || img.Rect.Min != (image.Point{}) {
		return src
	}
	w, h := img.Rect.Dx(), img.Rect.Dy()
	if max(w, h) < 4*thumbBox || w%2 != 0 || h%2 != 0 {
		return src
	}
	small := *img
	small.Rect = image.Rect(0, 0, w/2, h/2)
	small.SubsampleRatio = image.YCbCrSubsampleRatio444
	small.YStride = w / 2
	small.Y = make([]byte, w/2*(h/2))
	for y := 0; y < h; y += 2 {
		top := img.Y[y*img.YStride:][:w]
		bottom := img.Y[(y+1)*img.YStride:][:w]
		row := small.Y[y/2*small.YStride:][:w/2]
		for x := range row {
			i := 2 * x
			row[x] = byte((int(top[i]) + int(top[i+1]) + int(bottom[i]) + int(bottom[i+1]) + 2) / 4)
		}
	}
	return &small
}

func shrink(src image.Image, box int) *image.RGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if longest := max(w, h); longest > box {
		w, h = max(1, w*box/longest), max(1, h*box/longest)
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	switch {
	case dst.Bounds().Size() == b.Size():
		draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Src)
	case w*b.Dy() > 4_000_000:
		// CatmullRom needs 32 bytes per intermediate pixel.
		draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, b, draw.Src, nil)
	default:
		draw.CatmullRom.Scale(dst, dst.Bounds(), src, b, draw.Src, nil)
	}
	return dst
}

// orient applies the EXIF rotation, values 1 to 8.
func orient(src *image.RGBA, orientation int) *image.RGBA {
	if orientation == 1 {
		return src
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	size := image.Rect(0, 0, w, h)
	if orientation > 4 {
		size = image.Rect(0, 0, h, w)
	}
	dst := image.NewRGBA(size)
	for y := range h {
		for x := range w {
			tx, ty := x, y
			switch orientation {
			case 2:
				tx = w - 1 - x
			case 3:
				tx, ty = w-1-x, h-1-y
			case 4:
				ty = h - 1 - y
			case 5:
				tx, ty = y, x
			case 6:
				tx, ty = h-1-y, x
			case 7:
				tx, ty = h-1-y, w-1-x
			case 8:
				tx, ty = y, w-1-x
			}
			dst.SetRGBA(tx, ty, src.RGBAAt(x, y))
		}
	}
	return dst
}
