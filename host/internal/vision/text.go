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

// Element identifies a label and its center in top-left-origin screenshot pixels.
// IDs start at one and apply only to the frame that produced them.
type Element struct {
	ID   int    `json:"id"`
	CX   int    `json:"cx"`
	CY   int    `json:"cy"`
	Text string `json:"text"`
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
	box  image.Rectangle
	text string
}

// Vision reports normalized bottom-left rectangles. Round origin and size
// separately to keep centers consistent with the original host.
func pixelBox(width, height int, x, y, w, h float64) image.Rectangle {
	px := int(math.Round(x * float64(width)))
	py := int(math.Round((1 - y - h) * float64(height)))
	pw := max(1, int(math.Round(w*float64(width))))
	ph := max(1, int(math.Round(h*float64(height))))
	return image.Rect(px, py, px+pw, py+ph).Intersect(image.Rect(0, 0, width, height))
}

func readingOrder(a, b hit) int {
	if c := cmp.Compare(a.box.Min.Y, b.box.Min.Y); c != 0 {
		return c
	}
	return cmp.Compare(a.box.Min.X, b.box.Min.X)
}

func elements(hits []hit) []Element {
	hits = slices.DeleteFunc(hits, func(h hit) bool { return h.box.Empty() || strings.TrimSpace(h.text) == "" })
	// A union may now overlap an earlier box, so revisit it after each merge.
	for i := 0; i < len(hits); i++ {
		for j := i + 1; j < len(hits); j++ {
			a, b := hits[i], hits[j]
			if !a.box.Overlaps(b.box) {
				continue
			}
			if readingOrder(a, b) > 0 {
				a, b = b, a
			}
			hits[i] = hit{a.box.Union(b.box), a.text + " " + b.text}
			hits = slices.Delete(hits, j, j+1)
			i = -1
			break
		}
	}
	slices.SortStableFunc(hits, readingOrder)
	out := make([]Element, len(hits))
	for i, h := range hits {
		center := h.box.Min.Add(h.box.Max).Div(2)
		out[i] = Element{ID: i + 1, CX: center.X, CY: center.Y, Text: h.text}
	}
	return out
}
