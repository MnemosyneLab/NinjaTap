package session

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"strings"
	"time"

	"github.com/MnemosyneLab/NinjaTap/host/internal/vision"
)

// Observation describes the result of watching an action that already ran.
type Observation struct {
	State   string `json:"state"`
	Changed bool   `json:"changed"`
	Stable  bool   `json:"stable"`
	Frames  int    `json:"frames"`
}

type snapshot struct {
	raw      []byte
	img      image.Image
	rotation int
	// Retain the original full-frame results for output, even if a scroll
	// later narrows the requested region.
	labels     []vision.Element
	recognized bool
}

func (s *Session) capture(ctx context.Context) (snapshot, error) {
	raw, rotation, err := s.phone.Capture(ctx)
	if err != nil {
		return snapshot{}, err
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return snapshot{}, err
	}
	return snapshot{raw: raw, img: img, rotation: rotation}, nil
}

func (r Request) wantsObservation() bool {
	return r.MeasureScroll || r.NewOnly || r.Wait != "" || r.ExpectText != "" || r.TimeoutMS != 0 || r.Path != "" || r.NoSave ||
		r.OCROnly || r.OCR || r.Region != nil || r.Width != 0
}

// Hold one action lease through validation, input and observation. Never
// repeat input on a timeout, including failures to save or recognize a frame.
func (s *Session) action(ctx context.Context, r Request) (Result, error) {
	if !s.acting.TryLock() {
		return Result{}, errors.New("device busy")
	}
	defer s.acting.Unlock()
	if r.MeasureScroll || r.NewOnly {
		if r.Name != "drag" && r.Name != "slow_drag" && r.Name != "flick" {
			return Result{}, errors.New("scroll measurement requires a drag, slow_drag or flick")
		}
		if r.Wait == "changed" {
			return Result{}, errors.New("scroll measurement requires settled frames")
		}
		r.MeasureScroll = true
	}
	observe := r.wantsObservation()
	if !observe && !r.guarded() {
		return Result{Text: "ok"}, s.perform(ctx, r)
	}
	if r.Wait == "" {
		r.Wait = "stable"
	}
	if r.Wait != "stable" && r.Wait != "changed" {
		return Result{}, errors.New("wait must be changed or stable")
	}
	if r.TimeoutMS == 0 {
		r.TimeoutMS = 3000
	}
	if r.TimeoutMS < 1 || r.TimeoutMS > 60000 {
		return Result{}, errors.New("timeout must be 1–60000 ms")
	}
	if r.ExpectText != "" && strings.TrimSpace(r.ExpectText) == "" {
		return Result{}, errors.New("expected text cannot be blank")
	}
	if err := validateOutput(r); err != nil {
		return Result{}, err
	}
	var ref image.Image
	if r.guarded() {
		var err error
		ref, err = s.referenceImage(r)
		if err != nil {
			return Result{}, err
		}
	}
	before, err := s.capture(ctx)
	if err != nil {
		return Result{}, err
	}
	if len(r.Gesture.Points) > 0 {
		prev := s.frame.Load()
		if (r.Rotation != nil && *r.Rotation != before.rotation) || (r.Rotation == nil && prev != nil && prev.Rotation != before.rotation) {
			return Result{}, errors.New("rotation_changed")
		}
		r.Rotation = &before.rotation
	} else if r.Name == "home" || r.Name == "back" {
		if r.Rotation != nil && *r.Rotation != before.rotation {
			return Result{}, errors.New("rotation_changed")
		}
		r.Rotation = &before.rotation
	}
	layout, err := vision.Layout(r.Region, r.Width, before.img.Bounds().Dx(), before.img.Bounds().Dy())
	if err != nil {
		return Result{}, err
	}
	if ref != nil {
		if err := s.verify(ctx, r, ref, before); err != nil {
			return Result{}, err
		}
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if err := s.perform(ctx, r); err != nil {
		return Result{}, err
	}
	if !observe {
		return Result{Text: "ok"}, nil
	}
	result, err := s.observe(ctx, r, before, layout.Region.Rect())
	if err != nil {
		return Result{}, fmt.Errorf("action executed, observation failed: %w", err)
	}
	return result, nil
}

func (s *Session) perform(ctx context.Context, r Request) error {
	// Any attempted input invalidates the previous view, including when delivery is ambiguous.
	s.reference = reference{}
	return s.play(ctx, r)
}

func (s *Session) observe(ctx context.Context, r Request, before snapshot, area image.Rectangle) (Result, error) {
	watch, cancel := context.WithTimeout(ctx, time.Duration(r.TimeoutMS)*time.Millisecond)
	defer cancel()
	obs := &Observation{State: "timeout"}
	var last snapshot
	var quietSince, ambientSince time.Time
	ambientFrames := 0

	for watch.Err() == nil {
		next, err := s.capture(watch)
		if err != nil {
			if watch.Err() != nil {
				break
			}
			return Result{}, err
		}
		if next.rotation != before.rotation {
			return Result{}, errors.New("rotation_changed")
		}
		obs.Frames++
		// Compare to the baseline too: a transient touch highlight that fades
		// back to the original image does not establish a navigation.
		obs.Changed = vision.Changed(before.img, next.img, area)
		now := time.Now()
		if last.img == nil {
			quietSince = now
			ambientSince = now
			ambientFrames = 0
		} else {
			ambientCap := vision.TileCount(area) / 40
			diffTiles, _ := vision.ChangedTileCount(last.img, next.img, area, ambientCap+1)
			if diffTiles > 0 {
				quietSince = now
			}
			if ambientCap == 0 || diffTiles > ambientCap {
				ambientSince = now
				ambientFrames = 0
			} else {
				ambientFrames++
			}
		}
		strictStable := now.Sub(quietSince) >= 160*time.Millisecond
		ambientStable := ambientFrames >= 2 && now.Sub(ambientSince) >= 450*time.Millisecond
		obs.Stable = strictStable || ambientStable
		last = next
		matched := obs.Changed && (r.Wait == "changed" || obs.Stable)
		if r.MeasureScroll && obs.Stable && r.ExpectText == "" && obs.Frames >= 3 {
			// No visible displacement is itself an observation, not proof of the end.
			matched = true
		}
		if matched && r.ExpectText != "" {
			labels, err := s.recognize(watch, last.raw)
			if err != nil {
				if watch.Err() != nil {
					break
				}
				return Result{}, err
			}
			last.labels, last.recognized = labels, true
			matched = false
			if r.Region != nil {
				labels = vision.InRegion(labels, area)
			}
			for _, e := range labels {
				if strings.Contains(e.Text, r.ExpectText) {
					matched = true
					break
				}
			}
		}
		if matched && watch.Err() == nil {
			obs.State = "ready"
			break
		}
		select {
		case <-watch.Done():
		case <-time.After(90 * time.Millisecond):
		}
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if last.raw == nil {
		return Result{}, errors.New("timeout before the first post-action frame")
	}
	var result Result
	var err error
	if r.MeasureScroll {
		result, err = s.scrollOutput(ctx, r, before, last, area, obs.State == "ready")
	} else {
		result, err = s.output(ctx, r, last)
	}
	if err != nil {
		return Result{}, err
	}
	result.After = obs
	result.Text = strings.TrimSpace("action executed, wait " + obs.State + "\n" + result.Text)
	return result, nil
}
