package vision

import (
	"errors"
	"image"
)

// Region uses original, top-left screen pixels. Its right and bottom edges are exclusive.
type Region struct {
	X      int `json:"x"`
	Y      int `json:"y"`
	Width  int `json:"width"`
	Height int `json:"height"`
}

func FromRect(r image.Rectangle) Region {
	return Region{r.Min.X, r.Min.Y, r.Dx(), r.Dy()}
}

func (r Region) Rect() image.Rectangle {
	return image.Rectangle{Min: image.Pt(r.X, r.Y), Max: image.Pt(r.X+r.Width, r.Y+r.Height)}
}

// Bounds validates dimensions before adding offsets, including on 32-bit hosts.
func (r *Region) Bounds(w, h int) (image.Rectangle, error) {
	if r == nil {
		return image.Rect(0, 0, w, h), nil
	}
	if r.X < 0 || r.Y < 0 || r.Width <= 0 || r.Height <= 0 || r.X > w-r.Width || r.Y > h-r.Height {
		return image.Rectangle{}, errors.New("region must be a non-empty rectangle within the full frame")
	}
	return r.Rect(), nil
}
