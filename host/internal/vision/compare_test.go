package vision

import (
	"image"
	"image/color"
	"image/draw"
	"testing"
)

func fillPixels(dst draw.Image, area image.Rectangle, value uint8) {
	draw.Draw(dst, area, image.NewUniform(color.Gray{Y: value}), image.Point{}, draw.Src)
}

func TestChangedAndPageChanged(t *testing.T) {
	area := image.Rect(12, 20, 492, 340)
	// Different strides and non-zero origins exercise the RGBA fast path.
	before := image.NewRGBA(image.Rect(0, 0, 600, 400)).SubImage(area.Inset(-10)).(*image.RGBA)
	after := image.NewRGBA(before.Bounds())
	fillPixels(before, area, 128)
	fillPixels(after, after.Bounds(), 128)
	if Changed(before, after, area) {
		t.Fatal("counted pixels outside region")
	}
	fillPixels(after, area, 132)
	after.Set(18, 22, color.White)
	if Changed(before, after, area) {
		t.Fatal("visible change from rounding noise and one stray pixel")
	}
	// Split a small change across four tiles.
	fillPixels(after, image.Rect(40, 48, 48, 56), 255)
	if !Changed(before, after, area) || PageChanged(before, after, area) {
		t.Fatal("a small indicator should change the region but not the page")
	}
	// Simulate changing list text without changing the background.
	for y := area.Min.Y + 8; y < area.Max.Y; y += 64 {
		fillPixels(after, image.Rect(30, y, 360, y+2), 35)
	}
	if !PageChanged(before, after, area) {
		t.Fatal("missed widespread changes to thin text")
	}
	if n, total := ChangedTileCount(before, after, area, 0); total != TileCount(area) || n < total/8 {
		t.Fatalf("unexpected tile counts: changed=%d total=%d", n, total)
	}
	if n, _ := ChangedTileCount(before, after, area, 3); n != 3 {
		t.Fatalf("expected early stop at limit 3, got %d", n)
	}
}

func TestChangedTinyRegions(t *testing.T) {
	constant := image.NewUniform(color.White)
	for _, area := range []image.Rectangle{image.Rect(2, 3, 3, 4), image.Rect(5, 6, 9, 11)} {
		if !Changed(constant, image.NewUniform(color.Black), area) {
			t.Errorf("missed complete change in %v", area)
		}
	}
}

func TestSameTarget(t *testing.T) {
	screen := image.Rect(0, 0, 520, 400)
	area := image.Rect(140, 100, 380, 228)
	point := image.Pt(260, 164)
	before := image.NewRGBA(screen)
	after := image.NewNRGBA(screen)
	drawBoth := func(r image.Rectangle, value uint8) {
		fillPixels(before, r, value)
		fillPixels(after, r, value)
	}
	drawBoth(screen, 30)
	if SameTarget(before, after, area, point) {
		t.Fatal("accepted a blank target")
	}
	drawBoth(image.Rect(140, 158, 380, 159), 150)
	drawBoth(image.Rect(148, 128, 182, 165), 200)
	if SameTarget(before, after, area, point) {
		t.Fatal("accepted a divider and an unrelated distant icon")
	}
	drawBoth(image.Rect(238, 135, 282, 184), 255)
	fillPixels(after, image.Rect(0, 0, 520, 100), 255)
	fillPixels(after, image.Rect(238, 135, 282, 184), 252)
	if !SameTarget(before, after, area, point) {
		t.Fatal("rejected a stable icon with small color noise")
	}
	if SameTarget(before, after, area, image.Pt(point.X, area.Max.Y)) {
		t.Fatal("accepted tap beyond exclusive edge")
	}
	fillPixels(after, image.Rect(354, 134, 356, 148), 255)
	if SameTarget(before, after, area, point) {
		t.Fatal("accepted a changed glyph elsewhere in the same row")
	}
}

func TestSameTargetColorChange(t *testing.T) {
	area := image.Rect(0, 0, 120, 80)
	before, after := image.NewRGBA(area), image.NewRGBA(area)
	icon := image.Rect(40, 20, 80, 60)
	draw.Draw(before, icon, image.NewUniform(color.RGBA{R: 215, A: 255}), image.Point{}, draw.Src)
	draw.Draw(after, icon, image.NewUniform(color.RGBA{G: 110, A: 255}), image.Point{}, draw.Src)
	// Nearly equal luminance, but different button states.
	if !Changed(before, after, area) || SameTarget(before, after, area, image.Pt(60, 40)) {
		t.Fatal("missed a change in icon color")
	}
}

func TestSameTargetThinLabel(t *testing.T) {
	area := image.Rect(0, 0, 96, 42)
	label := image.NewGray(area)
	for x := 20; x < 80; x += 7 {
		fillPixels(label, image.Rect(x, 10, x+1, 27), 135)
	}
	// Wrapping as image.Image exercises the generic color fallback.
	wrapped := struct{ image.Image }{label}
	if !SameTarget(label, wrapped, area, image.Pt(48, 21)) {
		t.Fatal("rejected a thin label")
	}
}

func TestInvalidComparison(t *testing.T) {
	area := image.Rect(0, 0, 96, 64)
	screen := image.NewRGBA(area)
	fillPixels(screen, area.Inset(16), 255)
	for _, tt := range []struct {
		after image.Image
		area  image.Rectangle
	}{
		{nil, area},
		{image.NewRGBA(area.Inset(-1)), area},
		{screen, image.Rectangle{}},
		{screen, area.Inset(-1)},
	} {
		if !Changed(screen, tt.after, tt.area) || !PageChanged(screen, tt.after, tt.area) ||
			SameTarget(screen, tt.after, tt.area, image.Pt(48, 32)) {
			t.Errorf("accepted an invalid comparison for %v", tt.area)
		}
	}
}

func BenchmarkChangedPhone(b *testing.B) {
	area := image.Rect(0, 0, 1264, 2736)
	before, after := image.NewRGBA(area), image.NewRGBA(area)
	fillPixels(before, area, 16)
	fillPixels(after, area, 16)
	for b.Loop() {
		Changed(before, after, area)
	}
}
