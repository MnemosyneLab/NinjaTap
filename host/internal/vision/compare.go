package vision

import (
	"bytes"
	"image"
	"image/color"
)

// Changed reports a visible local change, even when area is the entire screen.
// Invalid comparisons count as changes so they can never establish stability.
func Changed(before, after image.Image, area image.Rectangle) bool {
	n, _ := ChangedTileCount(before, after, area, 1)
	return n >= 1
}

// PageChanged checks for a change of page behind a target by requiring
// visible changes across at least one eighth of the tiles.
func PageChanged(before, after image.Image, area image.Rectangle) bool {
	if !comparableFrames(before, after, area) {
		return true
	}
	columns := (area.Dx() + tileSize - 1) / tileSize
	rows := (area.Dy() + tileSize - 1) / tileSize
	need := (columns*rows + 7) / 8
	n, _ := ChangedTileCount(before, after, area, need)
	return n >= need
}

const tileSize = 32

// TileCount returns the number of 32x32 tiles covering area.
func TileCount(area image.Rectangle) int {
	if area.Empty() {
		return 0
	}
	columns := (area.Dx() + tileSize - 1) / tileSize
	rows := (area.Dy() + tileSize - 1) / tileSize
	return columns * rows
}

func comparableFrames(before, after image.Image, area image.Rectangle) bool {
	return before != nil && after != nil && !area.Empty() &&
		before.Bounds() == after.Bounds() && area.In(before.Bounds())
}

// ChangedTileCount counts 32x32 tiles in area with visible differences,
// stopping once limit is reached (when limit > 0), and returns both the
// changed count and total tiles in area. Invalid comparisons report (1, 1)
// so they never establish stability.
func ChangedTileCount(before, after image.Image, area image.Rectangle, limit int) (changed, total int) {
	if !comparableFrames(before, after, area) {
		return 1, 1
	}
	columns := (area.Dx() + tileSize - 1) / tileSize
	rows := (area.Dy() + tileSize - 1) / tileSize
	total = columns * rows
	a, b := pixels(before), pixels(after)
	// Ignore scattered outliers. An 8x8 change is large enough to notice
	// even if split across four tiles. Lower the bar for tiny regions.
	pxLimit := min(12, (area.Dx()*area.Dy()+31)/32)
	for y := area.Min.Y; y < area.Max.Y; y += tileSize {
		for x := area.Min.X; x < area.Max.X; x += tileSize {
			tile := image.Rect(x, y, x+tileSize, y+tileSize).Intersect(area)
			if differs(a, b, tile, pxLimit) {
				changed++
				if limit > 0 && changed >= limit {
					return changed, total
				}
			}
		}
	}
	return changed, total
}

// SameTarget checks the whole selected region for even small label changes.
// A match also requires visible detail near the tap in both frames: blank
// backgrounds and lone horizontal/vertical dividers are unsafe anchors.
func SameTarget(before, after image.Image, area image.Rectangle, point image.Point) bool {
	if !comparableFrames(before, after, area) || !point.In(area) {
		return false
	}
	a, b := pixels(before), pixels(after)
	local := image.Rect(-56, -56, 57, 57).Add(point).Intersect(area)
	return !differs(a, b, area, 4) && textured(a, local) && textured(b, local)
}

func textured(p reader, r image.Rectangle) bool {
	horizontal, vertical := 0, 0
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			c := p.at(x, y)
			if x > r.Min.X && contrast(c, p.at(x-1, y), 24) {
				horizontal++
			}
			if y > r.Min.Y && contrast(c, p.at(x, y-1), 24) {
				vertical++
			}
			if horizontal >= 8 && vertical >= 8 {
				return true
			}
		}
	}
	return false
}

// The native RGB PNG decodes to *image.RGBA. Skip identical scanlines without
// allocating a difference image or boxing a color.Color for each pixel.
type reader struct {
	rgba *image.RGBA
	at   func(int, int) color.RGBA64
}

func pixels(img image.Image) reader {
	rgba, _ := img.(*image.RGBA)
	if p, ok := img.(image.RGBA64Image); ok {
		return reader{rgba, p.RGBA64At}
	}
	return reader{at: func(x, y int) color.RGBA64 {
		r, g, b, a := img.At(x, y).RGBA()
		return color.RGBA64{R: uint16(r), G: uint16(g), B: uint16(b), A: uint16(a)}
	}}
}

func differs(a, b reader, r image.Rectangle, limit int) bool {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		if a.rgba != nil && b.rgba != nil {
			i, j := a.rgba.PixOffset(r.Min.X, y), b.rgba.PixOffset(r.Min.X, y)
			n := 4 * r.Dx()
			if bytes.Equal(a.rgba.Pix[i:i+n], b.rgba.Pix[j:j+n]) {
				continue
			}
		}
		for x := r.Min.X; x < r.Max.X; x++ {
			if contrast(a.at(x, y), b.at(x, y), 12) {
				limit--
				if limit == 0 {
					return true
				}
			}
		}
	}
	return false
}

func contrast(a, b color.RGBA64, threshold int) bool {
	// Expand the 8-bit tolerance to match RGBA64's 16-bit channels.
	t := threshold * 257
	return abs(int(a.R)-int(b.R)) > t || abs(int(a.G)-int(b.G)) > t ||
		abs(int(a.B)-int(b.B)) > t || abs(int(a.A)-int(b.A)) > t
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
