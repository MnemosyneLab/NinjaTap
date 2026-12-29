package vision

import (
	"image"
	"image/color"
	"image/draw"
	"testing"
)

// Simulate a list of identical cards with distinct avatars and text, framed
// by fixed toolbars. Each call renders the indicated slice of a longer list.
func scrollFrame(bounds, list image.Rectangle, offset int) *image.RGBA {
	m := image.NewRGBA(bounds)
	draw.Draw(m, bounds, image.NewUniform(color.RGBA{30, 30, 40, 255}), image.Point{}, draw.Src)
	for y := list.Min.Y; y < list.Max.Y; y++ {
		line := y - list.Min.Y + offset
		id, local := line/40, line%40
		for x := list.Min.X; x < list.Max.X; x++ {
			bg := color.RGBA{240, 240, 250, 255}
			u := x - list.Min.X
			switch {
			case local == 39:
				bg = color.RGBA{180, 180, 180, 255}
			case u < 32:
				bg = color.RGBA{uint8(id * 61), uint8(line * 39), uint8(local * 7), 255}
			case u > 40 && local > 8 && local < 30 && (u*13+id*17+line*3)%23 < 9:
				bg = color.RGBA{20, 30, 50, 255}
			}
			m.SetRGBA(x, y, bg)
		}
	}
	return m
}

func TestEstimateScroll(t *testing.T) {
	bounds := image.Rect(0, 0, 302, 600)
	list := image.Rect(0, 50, 302, 550)
	before := scrollFrame(bounds, list, 1000)
	for _, dy := range []int{-390, -75, -1, 1, 100, 391} {
		after := scrollFrame(bounds, list, 1000-dy)
		got := EstimateScroll(before, after, bounds)
		want := list
		if dy < 0 {
			want.Min.Y += list.Dy() + dy
		} else {
			want.Max.Y -= list.Dy() - dy
		}
		ratio := float64(list.Dy()-abs(dy)) / float64(list.Dy())
		if got.State != "moved" || got.DeltaY != dy || got.Overlap != ratio ||
			got.NewRegion == nil || got.NewRegion.Rect() != want {
			t.Errorf("dy %d: result %+v, region %+v, want overlap %g and region %v", dy, got, got.NewRegion, ratio, want)
		}
	}
}

func TestScrollSubregionWithLocalChange(t *testing.T) {
	bounds := image.Rect(0, 0, 280, 500)
	area := image.Rect(25, 35, 257, 455)
	before := scrollFrame(bounds, area, 500)
	after := scrollFrame(bounds, area, 571)
	sidebar := image.Rect(216, area.Min.Y, area.Max.X, area.Max.Y)
	draw.Draw(after, sidebar, before, sidebar.Min, draw.Src)
	draw.Draw(after, image.Rect(0, 0, 280, 30), image.White, image.Point{}, draw.Src)
	draw.Draw(after, image.Rect(50, 92, 105, 146), image.Black, image.Point{}, draw.Src)
	got := EstimateScroll(before, after, area)
	if got.State != "moved" || got.DeltaY != -71 || got.NewRegion == nil || got.NewRegion.Rect() != image.Rect(25, 384, 257, 455) {
		t.Fatalf("unexpected translation: %+v, region %+v", got, got.NewRegion)
	}
}

func TestScrollUnchanged(t *testing.T) {
	r := image.Rect(9, 23, 180, 319)
	for _, img := range []image.Image{image.NewGray(r), scrollFrame(r, r, 0)} {
		got := EstimateScroll(img, img, r)
		if got != (ScrollResult{State: "unchanged", Overlap: 1}) {
			t.Errorf("identical images: %+v", got)
		}
	}
}

func TestScrollUniformWhiteListRows(t *testing.T) {
	// Mimic a clean chat/settings list: white background, identical row height
	// and horizontal dividers, colored avatar icons, and sparse distinct text.
	r := image.Rect(0, 0, 640, 1400)
	render := func(offset int) *image.RGBA {
		m := image.NewRGBA(r)
		draw.Draw(m, r, image.White, image.Point{}, draw.Src)
		const rowH = 180
		for y := 0; y < r.Dy(); y++ {
			line := y + offset
			id, local := line/rowH, line%rowH
			if local == rowH-1 {
				for x := 0; x < r.Dx(); x++ {
					m.SetRGBA(x, y, color.RGBA{230, 230, 230, 255})
				}
				continue
			}
			if local >= 30 && local < 140 {
				avatar := color.RGBA{uint8(60 + (id*53)%170), uint8(80 + (id*97)%150), uint8(100 + (id*37)%140), 255}
				for x := 24; x < 128; x++ {
					m.SetRGBA(x, y, avatar)
				}
			}
			// Distinct short title & subtitle glyphs per row.
			if local >= 44 && local < 64 {
				for x := 160; x < 340; x++ {
					if (x*7+id*31+local*11)%19 < 7 {
						m.SetRGBA(x, y, color.RGBA{24, 24, 24, 255})
					}
				}
			}
			if local >= 92 && local < 108 {
				for x := 160; x < 480; x++ {
					if (x*13+id*43+local*5)%29 < 6 {
						m.SetRGBA(x, y, color.RGBA{96, 96, 96, 255})
					}
				}
			}
		}
		return m
	}
	before := render(100)
	after := render(100 + 757)
	got := EstimateScroll(before, after, r)
	if got.State != "moved" || got.DeltaY != -757 {
		t.Fatalf("uniform white list scroll: got %+v, want moved delta_y=-757", got)
	}
}

func TestScrollLowContrastAndWrap(t *testing.T) {
	r := image.Rect(0, 0, 64, 200)
	ramp := func(offset, period int) image.Image {
		m := image.NewGray(r)
		for y := range r.Dy() {
			for x := range r.Dx() {
				m.SetGray(x, y, color.Gray{uint8((y + offset) % period)})
			}
		}
		return m
	}
	before := ramp(0, 256)
	if got := EstimateScroll(before, ramp(1, 256), r); got.State != "moved" || got.DeltaY != -1 {
		t.Fatalf("one-pixel shift of a smooth gradient: %+v", got)
	}
	// Both -40 and +160 are exact matches. The longer match has four
	// times the votes of the shorter one, but neither is unambiguous.
	if got := EstimateScroll(before, ramp(40, 200), r); got.State != "uncertain" || got.NewRegion != nil {
		t.Fatalf("ambiguous scroll: %+v", got)
	}
}

func TestScrollUncertain(t *testing.T) {
	r := image.Rect(0, 0, 180, 380)
	a := scrollFrame(r, r, 0)
	flat, plain := image.NewGray(r), image.NewGray(r)
	draw.Draw(plain, r, image.White, image.Point{}, draw.Src)
	repeat := func(offset int) image.Image {
		m := image.NewGray(r)
		for y := range r.Dy() {
			for x := range r.Dx() {
				m.SetGray(x, y, color.Gray{uint8(((y + offset) % 20) * 12)})
			}
		}
		return m
	}
	// Two panels scrolled independently in different directions.
	panels := scrollFrame(r, r, 80)
	draw.Draw(panels, image.Rect(0, 190, 180, 380), a, image.Pt(0, 120), draw.Src)
	patch := scrollFrame(r, r, 0)
	draw.Draw(patch, image.Rect(0, 190, 180, 260), a, image.Pt(0, 180), draw.Src)
	for _, tc := range []struct {
		name string
		a, b image.Image
		area image.Rectangle
	}{
		{"nil", a, nil, r},
		{"empty", a, a, image.Rectangle{}},
		{"outside", a, a, r.Inset(-1)},
		{"resized", a, image.NewRGBA(r.Inset(2)), r.Inset(3)},
		{"flat", flat, plain, r},
		{"periodic", repeat(0), repeat(6), r},
		{"unrelated", a, scrollFrame(r, r, 700), r},
		{"tiny overlap", a, scrollFrame(r, r, 360), r},
		{"competing offsets", a, panels, r},
		{"local animation", a, patch, r},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := EstimateScroll(tc.a, tc.b, tc.area)
			if got != (ScrollResult{State: "uncertain"}) {
				t.Errorf("unsafe crop: %+v, region %+v", got, got.NewRegion)
			}
		})
	}
}

func BenchmarkEstimateScroll(b *testing.B) {
	r := image.Rect(0, 0, 1264, 2736)
	before, after := scrollFrame(r, r, 0), scrollFrame(r, r, 1559)
	for b.Loop() {
		EstimateScroll(before, after, r)
	}
}
