package session

import (
	"context"
	"errors"
	"fmt"
	"image"
	"time"

	"github.com/MnemosyneLab/NinjaTap/host/internal/riyue"
	"github.com/MnemosyneLab/NinjaTap/host/internal/vision"
)

func (s *Session) input(ctx context.Context, r Request) (Result, error) {
	keys, err := riyue.Plan(r.Text)
	if err != nil {
		return Result{}, err
	}
	if r.Name == "plan_riyue" {
		return Result{Text: fmt.Sprintf("%d keys %q (space selects first candidate or inserts a literal space when idle)", len(keys), keys)}, nil
	}
	return s.typeKeys(ctx, r, keys, riyue.Ready)
}

func (s *Session) typeKeys(ctx context.Context, r Request, keys string, ready func(image.Image) bool) (Result, error) {
	if r.Rotation != nil && *r.Rotation != 0 {
		return Result{}, errors.New("type_riyue requires rotation 0")
	}
	if !s.acting.TryLock() {
		return Result{}, errors.New("device busy")
	}
	defer s.acting.Unlock()
	if err := validateOutput(r); err != nil {
		return Result{}, err
	}
	points, err := riyue.Points(keys)
	if err != nil {
		return Result{}, err
	}
	ref, err := s.fullReference(r)
	if err != nil {
		return Result{}, err
	}
	if !ready(ref) {
		return Result{}, errors.New("expected idle portrait Fcitx5 Rime (日) keyboard")
	}
	now, err := s.capture(ctx)
	if err != nil {
		return Result{}, err
	}
	if now.rotation != 0 || !ready(now.img) {
		return Result{}, errors.New("stale_frame: keyboard or rotation changed")
	}
	// Allow cursor blink but reject changed app content.
	if n, _ := vision.ChangedTileCount(ref, now.img, image.Rect(0, 140, 1264, 1610), 8); n >= 8 {
		return Result{}, errors.New("stale_frame: input page changed")
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	r.Name = "taps"
	r.Rotation = new(int)
	r.Gesture.Points = points
	if err := s.perform(ctx, r); err != nil {
		return Result{}, fmt.Errorf("input may be partial, inspect before retry: %w", err)
	}
	// One final observation, even for very short edits below change thresholds.
	select {
	case <-time.After(200 * time.Millisecond):
	case <-ctx.Done():
		return Result{}, fmt.Errorf("keys sent, check field before retry: %w", ctx.Err())
	}
	after, err := s.capture(ctx)
	if err == nil {
		var res Result
		res, err = s.output(ctx, r, after)
		if err == nil {
			res.Text = fmt.Sprintf("%d keys sent, unverified. Check every character and pending candidates before continuing. %s", len(keys), res.Text)
			return res, nil
		}
	}
	return Result{}, fmt.Errorf("keys sent, inspect before retry: %w", err)
}
