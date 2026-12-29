package session

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/draw"
	"image/png"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/MnemosyneLab/NinjaTap/host/internal/gesture"
	"github.com/MnemosyneLab/NinjaTap/host/internal/vision"
)

type waitPhone struct {
	stub
	frames   [][]byte
	captures int
	after    func(context.Context) error
}

func (p *waitPhone) Capture(ctx context.Context) ([]byte, int, error) {
	p.captures++
	if p.captures > 1 && p.after != nil {
		if err := p.after(ctx); err != nil {
			return nil, 0, err
		}
	}
	return p.frames[min(p.captures, len(p.frames))-1], p.rotation, nil
}

func (p *waitPhone) Key(context.Context, string) error {
	p.injections++
	return nil
}

func waitFrame(t *testing.T, patch image.Rectangle) []byte {
	img := image.NewGray(image.Rect(0, 0, gesture.Width, gesture.Height))
	draw.Draw(img, patch, image.White, image.Point{}, draw.Src)
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestWaitChangedIgnoresOutsideRegion(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		region := vision.Region{X: 200, Y: 300, Width: 160, Height: 80}
		p := &waitPhone{frames: [][]byte{
			waitFrame(t, image.Rectangle{}),
			waitFrame(t, image.Rect(0, 0, 160, 80)),
			waitFrame(t, region.Rect()),
		}}
		r := Request{Name: "tap", Gesture: gesture.Request{Points: []gesture.Point{{X: 250, Y: 330}}},
			Wait: "changed", TimeoutMS: 2000, Region: &region}
		got, err := New(p).Call(t.Context(), r)
		a := got.After
		if err != nil || a == nil || a.State != "ready" || !a.Changed || a.Frames != 2 || p.captures != 3 || p.injections != 1 {
			t.Fatalf("after=%+v captures=%d actions=%d err=%v", a, p.captures, p.injections, err)
		}
	})
}

func TestWaitStableNeedsChangeAndExpectedText(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		region := vision.Region{X: 100, Y: 100, Width: 160, Height: 80}
		base := waitFrame(t, image.Rectangle{})
		loading := waitFrame(t, region.Rect().Inset(20))
		ready := waitFrame(t, region.Rect())
		// Each plateau lasts longer than the quiet period, even with fake time.
		p := &waitPhone{frames: [][]byte{base, base, base, base, loading, loading, loading, ready, ready}}
		s := New(p)
		checkedLoading := false
		readyCalls := 0
		s.recognize = func(_ context.Context, raw []byte) ([]vision.Element, error) {
			// The same label is visible outside the region while content loads.
			box := region
			if bytes.Equal(raw, loading) {
				checkedLoading = true
				box.Y = 0
			} else {
				readyCalls++
			}
			return []vision.Element{{Text: "频道列表", Box: box, Confidence: .9}}, nil
		}
		r := Request{Name: "back", Wait: "stable", TimeoutMS: 2000, Region: &region, ExpectText: "列表", OCR: true}
		got, err := s.Call(t.Context(), r)
		a := got.After
		if err != nil || a == nil || a.State != "ready" || !a.Changed || !a.Stable || a.Frames < 8 || !checkedLoading || readyCalls != 1 || len(got.Elements) != 1 || p.injections != 1 {
			t.Fatalf("after=%+v actions=%d err=%v", a, p.injections, err)
		}
	})
}

func TestWaitTimeoutReturnsLastFrameWithoutRetry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		frame := waitFrame(t, image.Rect(0, 0, 100, 80))
		p := &waitPhone{frames: [][]byte{waitFrame(t, image.Rectangle{}), frame}}
		p.after = func(ctx context.Context) error {
			if p.captures > 2 {
				<-ctx.Done()
			}
			return ctx.Err()
		}
		got, err := New(p).Call(t.Context(), Request{Name: "home", Wait: "stable", TimeoutMS: 500})
		a := got.After
		if err != nil || a == nil || a.State != "timeout" || !a.Changed || a.Stable || a.Frames != 1 || !bytes.Equal(got.PNG, frame) || p.injections != 1 {
			t.Fatalf("after=%+v actions=%d err=%v", a, p.injections, err)
		}
	})
}

func TestWaitRejectsInvalidOptionsAndStopsOnRotation(t *testing.T) {
	p := &waitPhone{frames: [][]byte{waitFrame(t, image.Rectangle{})}}
	s := New(p)
	for _, r := range []Request{
		{Name: "home", Wait: "invalid"},
		{Name: "home", Wait: "changed", TimeoutMS: -1},
		{Name: "home", Wait: "stable", ExpectText: "  "},
		{Name: "home", Wait: "stable", Region: &vision.Region{X: gesture.Width, Width: 10, Height: 20}},
	} {
		if _, err := s.Call(t.Context(), r); err == nil || p.injections != 0 {
			t.Fatalf("invalid request %+v actions=%d err=%v", r, p.injections, err)
		}
	}
	p.captures = 0
	p.after = func(context.Context) error { p.rotation = 2; return nil }
	_, err := s.Call(t.Context(), Request{Name: "back", Wait: "changed", TimeoutMS: 2000})
	if err == nil || !strings.Contains(err.Error(), "rotation_changed") || p.injections != 1 {
		t.Fatal("rotation after action", err, p.injections)
	}
}

func TestWaitStableIgnoresTinyAmbientAnimation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		base := waitFrame(t, image.Rectangle{})
		pageA := waitFrame(t, image.Rect(100, 300, 1100, 2200))
		// Page settled, but a tiny 32x32 cursor/emoji badge toggles every frame.
		imgB := image.NewGray(image.Rect(0, 0, gesture.Width, gesture.Height))
		draw.Draw(imgB, image.Rect(100, 300, 1100, 2200), image.White, image.Point{}, draw.Src)
		draw.Draw(imgB, image.Rect(40, 40, 72, 72), image.White, image.Point{}, draw.Src)
		var buf bytes.Buffer
		if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&buf, imgB); err != nil {
			t.Fatal(err)
		}
		pageB := buf.Bytes()

		// Alternate pageA / pageB indefinitely after the page transition.
		frames := [][]byte{base}
		for i := range 20 {
			if i%2 == 0 {
				frames = append(frames, pageA)
			} else {
				frames = append(frames, pageB)
			}
		}
		p := &waitPhone{frames: frames}
		got, err := New(p).Call(t.Context(), Request{Name: "home", Wait: "stable", TimeoutMS: 2000})
		a := got.After
		if err != nil || a == nil || a.State != "ready" || !a.Changed || !a.Stable || p.injections != 1 {
			t.Fatalf("expected ambient stability, got after=%+v err=%v", a, err)
		}
	})
}

func TestWaitStableDoesNotSettleDuringLargeMotion(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		base := waitFrame(t, image.Rectangle{})
		frames := [][]byte{base}
		for i := range 20 {
			y := 200 + (i%5)*300
			frames = append(frames, waitFrame(t, image.Rect(100, y, 1100, y+260)))
		}
		p := &waitPhone{frames: frames}
		got, err := New(p).Call(t.Context(), Request{Name: "home", Wait: "stable", TimeoutMS: 700})
		a := got.After
		if err != nil || a == nil || a.State != "timeout" || a.Stable {
			t.Fatalf("large motion should time out, got after=%+v err=%v", a, err)
		}
	})
}

func TestWaitHomeBackValidatesAndPropagatesRotation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		base := waitFrame(t, image.Rectangle{})
		next := waitFrame(t, image.Rect(0, 0, 200, 200))
		p := &waitPhone{frames: [][]byte{base, next, next, next}}
		s := New(p)
		wrong := 2
		if _, err := s.Call(t.Context(), Request{Name: "home", Rotation: &wrong, Wait: "changed"}); err == nil || !strings.Contains(err.Error(), "rotation_changed") || p.injections != 0 {
			t.Fatalf("expected rotation_changed before inject, err=%v injections=%d", err, p.injections)
		}
		p.captures = 0
		right := 0
		if got, err := s.Call(t.Context(), Request{Name: "back", Rotation: &right, Wait: "changed"}); err != nil || got.After == nil || got.After.State != "ready" || p.injections != 1 {
			t.Fatalf("expected back with matching rotation to succeed, after=%+v err=%v", got.After, err)
		}
	})
}

func TestWaitExcludesOtherActionsAndReleasesOnCancel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		started := make(chan struct{})
		p := &waitPhone{frames: [][]byte{waitFrame(t, image.Rectangle{})}}
		p.after = func(ctx context.Context) error {
			close(started)
			<-ctx.Done()
			return ctx.Err()
		}
		s := New(p)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := make(chan error, 1)
		go func() {
			_, err := s.Call(ctx, Request{Name: "home", Wait: "changed", TimeoutMS: 2000})
			done <- err
		}()
		<-started
		if _, err := s.Call(ctx, Request{Name: "back"}); err == nil || !strings.Contains(err.Error(), "busy") {
			t.Fatal("concurrent action", err)
		}
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) || p.injections != 1 {
			t.Fatal("canceled wait", err, p.injections)
		}
		if _, err := s.Call(t.Context(), Request{Name: "back"}); err != nil || p.injections != 2 {
			t.Fatal("session after cancel", err, p.injections)
		}
	})
}
