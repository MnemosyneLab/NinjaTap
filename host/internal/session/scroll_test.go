package session

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"testing"
	"testing/synctest"

	"github.com/MnemosyneLab/NinjaTap/host/internal/gesture"
	"github.com/MnemosyneLab/NinjaTap/host/internal/vision"
)

func TestScrollObservation(t *testing.T) {
	area := vision.Region{X: 20, Y: 400, Width: 240, Height: 500}
	frame := func(offset int) []byte {
		img := image.NewGray(image.Rect(0, 0, gesture.Width, gesture.Height))
		for y := area.Y; y < area.Y+area.Height; y++ {
			for x := area.X; x < area.X+area.Width; x++ {
				img.Pix[img.PixOffset(x, y)] = uint8(((y+offset)*x + (y+offset)/7) % 255)
			}
		}
		var out bytes.Buffer
		if err := png.Encode(&out, img); err != nil {
			t.Fatal(err)
		}
		return out.Bytes()
	}
	before, after := frame(0), frame(200)
	for _, move := range []bool{true, false} {
		synctest.Test(t, func(t *testing.T) {
			p := &waitPhone{frames: [][]byte{before}}
			if move {
				p.frames = append(p.frames, after)
			}
			s := New(p)
			s.recognize = func(_ context.Context, raw []byte) ([]vision.Element, error) {
				label := func(y int) vision.Element {
					return vision.Element{CX: 120, CY: y, Text: "same", Box: vision.Region{X: 100, Y: y - 10, Width: 40, Height: 20}}
				}
				if bytes.Equal(raw, before) {
					return []vision.Element{label(860)}, nil
				}
				return []vision.Element{label(660), label(860)}, nil
			}
			got, err := s.Call(t.Context(), Request{Name: "drag", Gesture: gesture.Request{Points: []gesture.Point{{X: 205, Y: 800}, {X: 205, Y: 600}}}, NewOnly: true, Region: &area, OCR: true})
			if err != nil || got.Scroll == nil || p.injections != 1 {
				t.Fatal(got.Scroll, err, p.injections)
			}
			if move {
				if got.Scroll.State != "moved" || got.Scroll.DeltaY != -200 || got.Preview.Height != 264 || len(got.Elements) != 1 || got.Elements[0].CY != 860 {
					t.Fatal(got.Scroll, got.Preview, got.Elements)
				}
			} else if got.Scroll.State != "unchanged" || len(got.Elements) != 0 || got.Preview.Height != 500 {
				t.Fatal(got.Scroll, got.Preview, got.Elements)
			}
		})
	}
}
