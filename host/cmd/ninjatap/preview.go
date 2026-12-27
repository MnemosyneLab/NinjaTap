package main

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/MnemosyneLab/NinjaTap/host/internal/gesture"
)

// mapPreview accepts a proportionally reduced full screenshot. A crop,
// a rotated image or a preview with borders needs a different transform.
func mapPreview(g *gesture.Request, view string, rotation int) error {
	sx, sy, _ := strings.Cut(view, "x")
	w, errW := strconv.Atoi(sx)
	h, errH := strconv.Atoi(sy)
	width, height := gesture.Size(rotation)
	if errW != nil || errH != nil || w <= 0 || h <= 0 || w > width || h > height {
		return fmt.Errorf("--view expects a preview up to %dx%d, such as %dx%d", width, height, width/2, height/2)
	}
	// Allow one pixel of rounding on the preview's short axis.
	if diff := w*height - h*width; diff > max(width, height) || diff < -max(width, height) {
		return errors.New("--view must have the same aspect ratio as the full screenshot")
	}
	scale := func(n, from, to int) int {
		return int(math.Round(float64(n) * float64(to) / float64(from)))
	}
	for i, p := range g.Points {
		if p.X < 0 || p.X >= w || p.Y < 0 || p.Y >= h {
			return fmt.Errorf("point outside the preview: %d, %d", p.X, p.Y)
		}
		g.Points[i] = gesture.Point{X: scale(p.X, w, width), Y: scale(p.Y, h, height)}
	}
	if g.StartGap != 0 || g.EndGap != 0 {
		if min(g.StartGap, g.EndGap) < 1 || max(g.StartGap, g.EndGap) > gesture.MaxPinchGap {
			return errors.New("invalid preview gaps")
		}
		g.StartGap = scale(g.StartGap, max(w, h), max(width, height))
		g.EndGap = scale(g.EndGap, max(w, h), max(width, height))
	}
	return nil
}
