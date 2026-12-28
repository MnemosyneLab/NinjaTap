// Package vision recognizes visible labels in full-resolution phone screenshots.
package vision

import (
	"cmp"
	"fmt"
	"image"
	"math"
	"slices"
	"strings"
	"unicode"
)

// Element describes a single observation in top-left-origin screenshot pixels.
// IDs start at one and are local to the returned list.
type Element struct {
	ID         int     `json:"id"`
	CX         int     `json:"cx"`
	CY         int     `json:"cy"`
	Text       string  `json:"text"`
	Box        Region  `json:"box"`
	Confidence float64 `json:"confidence"`
}

// InRegion copies only complete observations, keeping full-frame coordinates.
// A center inside the area is insufficient: the text may extend outside it.
func InRegion(elements []Element, area image.Rectangle) []Element {
	var out []Element
	for _, e := range elements {
		box := e.Box.Rect()
		if box.Empty() || !box.In(area) {
			continue
		}
		e.ID = len(out) + 1
		out = append(out, e)
	}
	return out
}

func Format(elements []Element) string {
	if len(elements) == 0 {
		return "No text on the screen."
	}
	lines := make([]string, len(elements))
	for i, e := range elements {
		lines[i] = fmt.Sprintf("%d (%d, %d) %s", e.ID, e.CX, e.CY, strings.TrimRightFunc(e.Text, unicode.IsSpace))
	}
	return strings.Join(lines, "\n")
}

type hit struct {
	box        image.Rectangle
	text       string
	confidence float64
}

// Vision reports normalized bottom-left rectangles. Clip before rounding so
// subpixel labels on the last row or column still occupy one visible pixel.
func pixelBox(width, height int, x, y, w, h float64) image.Rectangle {
	left, top := max(0, x), max(0, 1-y-h)
	right, bottom := min(1, x+w), min(1, 1-y)
	if width <= 0 || height <= 0 || left >= right || top >= bottom {
		return image.Rectangle{}
	}
	px := min(width-1, int(math.Round(left*float64(width))))
	py := min(height-1, int(math.Round(top*float64(height))))
	pw := max(1, int(math.Round((right-left)*float64(width))))
	ph := max(1, int(math.Round((bottom-top)*float64(height))))
	return image.Rect(px, py, min(width, px+pw), min(height, py+ph))
}

func readingOrder(a, b hit) int {
	if c := cmp.Compare(a.box.Min.Y, b.box.Min.Y); c != 0 {
		return c
	}
	return cmp.Compare(a.box.Min.X, b.box.Min.X)
}

func elements(hits []hit) []Element {
	hits = slices.DeleteFunc(hits, func(h hit) bool { return h.box.Empty() || strings.TrimSpace(h.text) == "" })
	// A floating date label can overlap the text below it. Merging the boxes
	// would lose each observation's location and confidence.
	slices.SortStableFunc(hits, readingOrder)
	out := make([]Element, len(hits))
	for i, h := range hits {
		center := h.box.Min.Add(h.box.Max).Div(2)
		out[i] = Element{
			ID: i + 1, CX: center.X, CY: center.Y, Text: h.text,
			Box: FromRect(h.box), Confidence: h.confidence,
		}
	}
	return out
}
