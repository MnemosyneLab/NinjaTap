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

// InputTiming reports host wall time in milliseconds, excluding transport
// to the CLI/MCP caller. Verification includes the fresh screen capture.
type InputTiming struct {
	PlanMS   int64 `json:"plan_ms"`
	VerifyMS int64 `json:"verify_ms"`
	InjectMS int64 `json:"inject_ms"`
	SettleMS int64 `json:"settle_ms"`
	FinalMS  int64 `json:"final_ms"`
}

func (s *Session) input(ctx context.Context, r Request) (Result, error) {
	start := time.Now()
	keys, err := riyue.Plan(r.Text)
	if err != nil {
		return Result{}, err
	}
	if r.Name == "plan_riyue" {
		return Result{Text: fmt.Sprintf("%d keys %q (space selects first candidate or inserts a literal space when idle)", len(keys), keys)}, nil
	}
	planMS := time.Since(start).Milliseconds()
	res, err := s.typeKeys(ctx, r, keys, riyue.Ready)
	if res.InputTiming != nil {
		res.InputTiming.PlanMS = planMS
	}
	return res, err
}

func (s *Session) typeKeys(ctx context.Context, r Request, keys string, ready func(image.Image) bool) (Result, error) {
	start := time.Now()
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
	steps, waitMS, err := riyue.Sequence(keys)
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
	t := &InputTiming{VerifyMS: time.Since(start).Milliseconds()}
	start = time.Now()
	s.reference = reference{}
	if err := s.phone.Inject(ctx, 0, steps, waitMS); err != nil {
		return Result{}, fmt.Errorf("input may be partial, inspect before retry: %w", err)
	}
	t.InjectMS = time.Since(start).Milliseconds()
	start = time.Now()
	// Keep the final observation late enough for key highlights to fade.
	// A frame taken at 100 ms can fail the next keyboard check.
	select {
	case <-time.After(200 * time.Millisecond):
	case <-ctx.Done():
		return Result{}, fmt.Errorf("keys sent, check field before retry: %w", ctx.Err())
	}
	t.SettleMS = time.Since(start).Milliseconds()
	start = time.Now()
	after, err := s.capture(ctx)
	if err == nil {
		var res Result
		res, err = s.output(ctx, r, after)
		if err == nil {
			t.FinalMS = time.Since(start).Milliseconds()
			res.InputTiming = t
			res.Text = fmt.Sprintf("%d keys sent, unverified. Check every character and pending candidates before continuing. %s", len(keys), res.Text)
			return res, nil
		}
	}
	return Result{}, fmt.Errorf("keys sent, inspect before retry: %w", err)
}
