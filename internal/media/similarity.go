package media

import (
	"image"

	"golang.org/x/image/draw"
)

// Average hash compares the layout of light and dark areas independently of resolution.
func fingerprint(src image.Image) int64 {
	const n = 64
	gray := image.NewGray(image.Rect(0, 0, 8, 8))
	draw.BiLinear.Scale(gray, gray.Bounds(), src, src.Bounds(), draw.Src, nil)
	var sum, squares int
	for _, p := range gray.Pix {
		v := int(p)
		sum += v
		squares += v * v
	}
	// Below 16 levels of standard deviation, unrelated flat images often collide.
	if n*squares-sum*sum < 16*16*n*n {
		return 0
	}
	var hash int64
	for i, p := range gray.Pix {
		if int(p)*n > sum {
			hash |= 1 << i
		}
	}
	return hash
}
