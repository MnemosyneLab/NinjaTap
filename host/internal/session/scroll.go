package session

import (
	"context"
	"fmt"
	"image"
	"strings"

	"github.com/MnemosyneLab/NinjaTap/host/internal/vision"
)

// Only discard overlap after a confident registration of settled content.
// Keep a seam for labels/images that straddle the boundary between frames.
func (s *Session) scrollOutput(ctx context.Context, r Request, before, last snapshot, area image.Rectangle, ready bool) (Result, error) {
	motion := vision.ScrollResult{State: "uncertain"}
	if ready {
		motion = vision.EstimateScroll(before.img, last.img, area)
	}
	if r.NewOnly && motion.NewRegion != nil {
		crop := motion.NewRegion.Rect()
		if motion.DeltaY < 0 {
			crop.Min.Y -= 64
		} else {
			crop.Max.Y += 64
		}
		region := vision.FromRect(crop.Intersect(area))
		r.Region = &region
	}
	result, err := s.output(ctx, r, last)
	if err != nil {
		return Result{}, err
	}
	result.Scroll = &motion
	if len(result.Elements) > 0 && motion.State != "uncertain" {
		prev, err := s.recognize(ctx, before.raw)
		if err != nil {
			if ctx.Err() != nil {
				return Result{}, ctx.Err()
			}
			result.Warning = "Could not deduplicate OCR: " + err.Error()
			result.Text = result.Warning + "\n" + result.Text
		} else {
			result.Elements = novelLabels(vision.InRegion(prev, area), result.Elements, motion.DeltaY)
			result.Text = vision.Format(result.Elements)
			if len(result.Elements) == 0 {
				result.Text = "No new text in this view."
			}
			if result.Path != "" {
				result.Text += "\nSaved " + result.Path
			}
		}
	}
	result.Text = fmt.Sprintf("scroll %s, delta_y=%d, overlap=%.3f\n%s", motion.State, motion.DeltaY, motion.Overlap, result.Text)
	return result, nil
}

// Text alone is not a message identity. Suppress only observations matching
// both the content and its predicted position after this one vertical move.
func novelLabels(old, current []vision.Element, dy int) []vision.Element {
	var out []vision.Element
Next:
	for _, label := range current {
		key := strings.Join(strings.Fields(label.Text), " ")
		for _, prev := range old {
			if dx := prev.CX - label.CX; dx < -5 || dx > 5 {
				continue
			}
			if delta := prev.CY + dy - label.CY; delta < -5 || delta > 5 {
				continue
			}
			if key == strings.Join(strings.Fields(prev.Text), " ") {
				continue Next
			}
		}
		label.ID = len(out) + 1
		out = append(out, label)
	}
	return out
}
