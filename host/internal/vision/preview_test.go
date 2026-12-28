package vision

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"testing"
)

func TestPreview(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 64, 80))
	rect := image.Rect(8, 10, 40, 50)
	draw.Draw(src, rect, image.NewUniform(color.White), image.Point{}, draw.Src)
	region := FromRect(rect)
	for _, w := range []int{0, 16} {
		p, err := Layout(&region, w, 64, 80)
		if err != nil {
			t.Fatal(err)
		}
		data, err := p.Render(src)
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		if w == 0 {
			w = 32
		}
		if img.Bounds() != image.Rect(0, 0, w, w*5/4) || p.Region != region {
			t.Fatal(p, img.Bounds())
		}
		for y := 0; y < p.Height; y++ {
			for x := 0; x < p.Width; x++ {
				if color.RGBAModel.Convert(img.At(x, y)) != color.RGBAModel.Convert(color.White) {
					t.Fatal("pixel outside crop", x, y)
				}
			}
		}
	}
	for _, r := range []Region{{}, {X: math.MaxInt, Width: 8, Height: 3}, {X: -1, Width: 5, Height: 5}, {Width: 40, Height: 81}} {
		if _, err := Layout(&r, 0, 64, 80); err == nil {
			t.Fatal("accepted", r)
		}
	}
	if _, err := Layout(&region, 33, 64, 80); err == nil {
		t.Fatal("upscaled crop")
	}
}
