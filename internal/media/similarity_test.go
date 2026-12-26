package media

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"math/bits"
	"math/rand/v2"
	"testing"

	"golang.org/x/image/draw"
)

func scene(seed uint64) *image.RGBA {
	r := rand.New(rand.NewPCG(seed, 42))
	img := image.NewRGBA(image.Rect(0, 0, 320, 240))
	for range 45 {
		x, y := r.IntN(320), r.IntN(240)
		c := color.RGBA{byte(r.Uint32()), byte(r.Uint32()), byte(r.Uint32()), 255}
		draw.Draw(img, image.Rect(x-40, y-35, x+r.IntN(65), y+r.IntN(65)), image.NewUniform(c), image.Point{}, draw.Src)
	}
	return img
}

func TestSimilarity(t *testing.T) {
	for _, v := range []byte{0, 50, 128, 255} {
		flat := image.NewRGBA(image.Rect(0, 0, 100, 100))
		draw.Draw(flat, flat.Bounds(), image.NewUniform(color.Gray{v}), image.Point{}, draw.Src)
		flat.Set(5, 5, color.White)
		if fingerprint(flat) != 0 {
			t.Fatal("low contrast must fall back to exact matching")
		}
	}
	var originals []int64
	var misses [3]int
	falseMatches := 0
	for seed := range 64 {
		src := scene(uint64(seed))
		h := fingerprint(src)
		if h == 0 {
			t.Fatal("no fingerprint")
		}
		for _, other := range originals {
			if bits.OnesCount64(uint64(h^other)) <= 8 {
				falseMatches++
			}
		}
		originals = append(originals, h)
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, src, &jpeg.Options{Quality: 45}); err != nil {
			t.Fatal(err)
		}
		jpg, err := jpeg.Decode(&buf)
		if err != nil {
			t.Fatal(err)
		}
		for i, copy := range []image.Image{jpg, shrink(src, 160), src.SubImage(src.Bounds().Inset(5))} {
			if bits.OnesCount64(uint64(h^fingerprint(copy))) > 8 {
				misses[i]++
			}
		}
	}
	t.Log("misses JPEG/resize/crop", misses, "false matches", falseMatches)
	if misses[0] > 2 || misses[1] > 2 || misses[2] > 8 || falseMatches != 0 {
		t.Fail()
	}
}
