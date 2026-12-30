package session

import (
	"context"
	"errors"
	"image"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/MnemosyneLab/NinjaTap/host/internal/gesture"
	"github.com/MnemosyneLab/NinjaTap/host/internal/riyue"
)

func TestTypeKeys(t *testing.T) {
	base := waitFrame(t, image.Rectangle{})
	changed := waitFrame(t, image.Rect(0, 200, 400, 500))
	for _, name := range []string{"ok", "missing", "expired", "wrong keyboard", "changed app", "rotated", "too many", "capture failure"} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p := &waitPhone{frames: [][]byte{base, changed}}
				s := New(p)
				s.reference = reference{id: "current", raw: base}
				r := Request{Name: "type_riyue", Remember: true, GuardFrame: "current"}
				ready := func(image.Image) bool { return true }
				keys := "a "
				switch name {
				case "missing":
					r.GuardFrame = ""
				case "expired":
					r.GuardFrame = "old"
				case "wrong keyboard":
					ready = riyue.Ready
				case "changed app":
					p.frames[0] = changed
				case "rotated":
					p.rotation = 2
				case "too many":
					keys = strings.Repeat("a", 33)
				case "capture failure":
					p.after = func(context.Context) error { return errors.New("broken") }
				}
				res, err := s.typeKeys(t.Context(), r, keys, ready)
				switch name {
				case "ok":
					if err != nil || res.InputTiming == nil || res.InputTiming.SettleMS != 200 || p.injections != 1 || p.captures != 2 || res.FrameID == "" || res.FrameID == "current" || len(res.PNG) == 0 || !strings.Contains(res.Text, "unverified") {
						t.Fatal(err, p.injections, p.captures, res.Text)
					}
				case "capture failure":
					if err == nil || !strings.Contains(err.Error(), "keys sent") || p.injections != 1 || s.reference.id != "" {
						t.Fatal(err, p.injections)
					}
				default:
					if err == nil || p.injections != 0 {
						t.Fatal(err, p.injections)
					}
				}
			})
		})
	}
}

type failedKeyboard struct{ waitPhone }

func (p *failedKeyboard) Inject(_ context.Context, _ int, _ []gesture.Step, _ int) error {
	p.injections++
	return context.DeadlineExceeded
}

func TestKeyboardDeliveryUncertain(t *testing.T) {
	base := waitFrame(t, image.Rectangle{})
	p := &failedKeyboard{waitPhone: waitPhone{frames: [][]byte{base}}}
	s := New(p)
	s.reference = reference{id: "before", raw: base}
	r := Request{Name: "type_riyue", GuardFrame: "before"}
	_, err := s.typeKeys(t.Context(), r, "ooo ", func(image.Image) bool { return true })
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "partial") || s.reference.id != "" || p.injections != 1 || p.captures != 1 {
		t.Fatal(err, p.injections, p.captures)
	}
}
