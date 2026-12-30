package session

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"image"
	"image/png"
	"strings"

	"github.com/MnemosyneLab/NinjaTap/host/internal/gesture"
	"github.com/MnemosyneLab/NinjaTap/host/internal/vision"
)

// MCP has no cross-client file dependency. Only its last full view is
// available as a reference, replaced or discarded on the next screenshot.
// Access is serialized by acting.
type reference struct {
	id  string
	raw []byte
}

func (s *Session) remember(r Request, result *Result, raw []byte) {
	s.reference = reference{}
	if r.Remember && !r.OCROnly && r.Region == nil {
		s.reference = reference{id: rand.Text(), raw: raw}
		result.FrameID = s.reference.id
	}
}

func (r Request) guarded() bool {
	return r.Reference != nil || r.GuardFrame != "" || r.TargetRegion != nil || r.TargetText != ""
}

func (s *Session) referenceImage(r Request) (image.Image, error) {
	if (r.Name != "tap" && r.Name != "tap_exact") || len(r.Gesture.Points) != 1 {
		return nil, errors.New("guard requires one tap or tap_exact")
	}
	if r.TargetText != "" && strings.TrimSpace(r.TargetText) == "" {
		return nil, errors.New("empty target text")
	}
	return s.fullReference(r)
}

func (s *Session) fullReference(r Request) (image.Image, error) {
	raw := r.Reference
	if r.GuardFrame != "" {
		if raw != nil || s.reference.id != r.GuardFrame {
			return nil, errors.New("stale_frame: take a new full screenshot")
		}
		raw = s.reference.raw
	} else if raw == nil || r.Rotation == nil {
		return nil, errors.New("guard requires a full reference PNG and rotation or a guard_frame")
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(raw))
	if err != nil || !((cfg.Width == gesture.Width && cfg.Height == gesture.Height) || (cfg.Width == gesture.Height && cfg.Height == gesture.Width)) {
		return nil, errors.New("guard requires an original full-size PNG")
	}
	return png.Decode(bytes.NewReader(raw))
}

func (s *Session) verify(ctx context.Context, r Request, ref image.Image, now snapshot) error {
	pt := r.Gesture.Points[0]
	point := image.Pt(pt.X, pt.Y)
	screen := now.img.Bounds()
	if ref.Bounds() != screen || !point.In(screen) {
		return errors.New("stale_frame: screen geometry changed")
	}
	target := image.Rect(-120, -64, 121, 65).Add(point).Intersect(screen)
	if r.TargetRegion != nil {
		var err error
		target, err = r.TargetRegion.Bounds(screen.Dx(), screen.Dy())
		if err != nil {
			return err
		}
	}
	// Ordinary tap can land up to four pixels from its center.
	margin := 0
	if r.Name == "tap" {
		margin = 4
	}
	if !image.Rect(-margin, -margin, margin+1, margin+1).Add(point).Intersect(screen).In(target) {
		return errors.New("tap must be inside the target region")
	}
	match := func(img image.Image) bool {
		return !vision.PageChanged(ref, img, screen) && vision.SameTarget(ref, img, target, point)
	}
	if !match(now.img) {
		return errors.New("stale_frame: page or tap target changed or lacks detail")
	}
	if r.TargetText == "" {
		return nil
	}
	labels, err := s.recognize(ctx, now.raw)
	if err != nil {
		return err
	}
	matches := 0
	overLabel := false
	for _, e := range labels {
		if !e.Box.Rect().Empty() && e.Box.Rect().In(target) && strings.TrimSpace(e.Text) == strings.TrimSpace(r.TargetText) {
			matches++
			overLabel = point.In(e.Box.Rect())
		}
	}
	if matches != 1 || !overLabel {
		return errors.New("stale_frame: target text missing, ambiguous or outside tap point")
	}
	// OCR may be slow. Validate again before handing off the tap.
	fresh, err := s.capture(ctx)
	if err != nil {
		return err
	}
	if fresh.rotation != now.rotation || !match(fresh.img) {
		return errors.New("stale_frame: target changed during OCR")
	}
	return nil
}
