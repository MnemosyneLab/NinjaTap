package session

import (
	"context"
	"image"
	"strings"
	"testing"

	"github.com/MnemosyneLab/NinjaTap/host/internal/gesture"
	"github.com/MnemosyneLab/NinjaTap/host/internal/vision"
)

func TestGuardSessionAndOCR(t *testing.T) {
	box := vision.FromRect(image.Rect(200, 300, 240, 340))
	base := waitFrame(t, box.Rect())
	moved := waitFrame(t, box.Rect().Add(image.Pt(0, 60)))
	point := gesture.Point{X: 220, Y: 320}
	for _, tc := range []string{"match", "moved", "changed during OCR", "ambiguous", "wrong label", "expired frame", "target not under tap"} {
		t.Run(tc, func(t *testing.T) {
			p := &waitPhone{frames: [][]byte{base, base, base}}
			s := New(p)
			shot := Request{Name: "screenshot", Remember: true}
			first, err := s.Call(t.Context(), shot)
			if err != nil || first.FrameID == "" {
				t.Fatal(err)
			}
			r := Request{Name: "tap", GuardFrame: first.FrameID, TargetText: "打开", Gesture: gesture.Request{Points: []gesture.Point{point}}}
			label := vision.Element{Text: "打开", Box: box}
			switch tc {
			case "moved":
				p.frames[1] = moved
			case "changed during OCR":
				p.frames[2] = moved
			case "expired frame":
				if _, err := s.Call(t.Context(), shot); err != nil {
					t.Fatal(err)
				}
			case "wrong label":
				label.Text = "关闭"
			case "target not under tap":
				label.Box.X += 50
			}
			s.recognize = func(context.Context, []byte) ([]vision.Element, error) {
				if tc == "ambiguous" {
					return []vision.Element{label, label}, nil
				}
				return []vision.Element{label}, nil
			}
			_, err = s.Call(t.Context(), r)
			if tc == "match" {
				if err != nil || p.injections != 1 || p.captures != 3 {
					t.Fatal(err, p.injections, p.captures)
				}
			} else if err == nil || !strings.Contains(err.Error(), "stale_frame") || p.injections != 0 {
				t.Fatal(err, p.injections)
			}
		})
	}
}
