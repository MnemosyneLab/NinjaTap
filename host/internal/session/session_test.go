package session

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MnemosyneLab/NinjaTap/host/internal/gesture"
	"github.com/MnemosyneLab/NinjaTap/host/internal/vision"
)

type stub struct {
	Device
	rotation   int
	injections int
	local      string
}

func (p *stub) Capture(context.Context) ([]byte, int, error) { return []byte("frame"), p.rotation, nil }
func (p *stub) Status(context.Context) (int, error)          { return p.rotation, nil }
func (p *stub) Display(context.Context) (int, error)         { return p.rotation, nil }
func (p *stub) Inject(_ context.Context, rotation int, steps []gesture.Step, wait int) error {
	if rotation != p.rotation {
		return errors.New("rotation_changed")
	}
	if wait < 1 || len(steps) == 0 {
		return errors.New("empty gesture")
	}
	p.injections++
	return nil
}
func (p *stub) Pull(_ context.Context, remote, local string) (int64, error) {
	p.local = local
	return 42, nil
}
func (p *stub) Push(_ context.Context, local, remote string) (int64, error) {
	p.local = local
	return 0, nil
}

func TestFrameGuardsTouch(t *testing.T) {
	ctx := t.Context()
	p := &stub{rotation: 1}
	s := New(p)
	s.recognize = func(context.Context, []byte) ([]vision.Element, error) { t.Fatal("unexpected OCR"); return nil, nil }
	tap := Request{Name: "tap_exact", Gesture: gesture.Request{Points: []gesture.Point{{X: 2000, Y: 900}}}}
	if _, err := s.Call(ctx, tap); err != nil {
		t.Fatal(err)
	}
	frame, err := s.Call(ctx, Request{Name: "screenshot"})
	if err != nil || frame.Width != 2736 || frame.Rotation != 1 || frame.Text != "" {
		t.Fatal(frame, err)
	}
	p.rotation = 3
	status, err := s.Call(ctx, Request{Name: "status"})
	if err != nil || status.Rotation != 3 {
		t.Fatal(status, err)
	}
	if _, err := s.Call(ctx, tap); err == nil || err.Error() != "rotation_changed" {
		t.Fatal("stale touch", err)
	}
	if _, err := s.Call(ctx, Request{Name: "screenshot"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Call(ctx, tap); err != nil {
		t.Fatal(err)
	}
	tap.Gesture.Points[0].Y = 2000
	if _, err := s.Call(ctx, tap); err == nil || p.injections != 2 {
		t.Fatal("invalid landscape tap", err)
	}
}

func TestScreenshotAndOptionalOCR(t *testing.T) {
	ctx := t.Context()
	s := New(&stub{})
	for _, path := range []string{"relative.png", "/tmp/image.jpg"} {
		if _, err := s.Call(ctx, Request{Name: "screenshot", Path: path}); err == nil {
			t.Fatal(path)
		}
	}
	dir := t.TempDir()
	dest := filepath.Join(dir, "frames", "new.PNG")
	req := Request{Name: "screenshot", OCR: true, Path: dest}
	s.recognize = func(context.Context, []byte) ([]vision.Element, error) { return nil, errors.New("vision down") }
	frame, err := s.Call(ctx, req)
	data, readErr := os.ReadFile(dest)
	if err != nil || readErr != nil || !strings.Contains(frame.Warning, "vision down") || string(data) != "frame" || string(frame.PNG) != "frame" {
		t.Fatal(frame, err, readErr)
	}
	other := filepath.Join(dir, "other")
	if err := os.Symlink(dest, other+".png"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dest, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	req.Path = other + ".png"
	s.recognize = func(context.Context, []byte) ([]vision.Element, error) {
		return []vision.Element{{ID: 1, CX: 123, CY: 45, Text: "ready"}}, nil
	}
	frame, err = s.Call(ctx, req)
	data, readErr = os.ReadFile(dest)
	if err != nil || readErr != nil || string(data) != "keep" || !strings.HasPrefix(frame.Text, "1 (123, 45) ready\nSaved ") {
		t.Fatal(frame, err, readErr)
	}
}

func TestConcurrentAndCancelledOCR(t *testing.T) {
	s := New(&stub{})
	started := make(chan struct{})
	s.recognize = func(ctx context.Context, _ []byte) ([]vision.Element, error) {
		close(started)
		<-ctx.Done()
		return nil, ctx.Err()
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := s.Call(ctx, Request{Name: "screenshot", OCR: true}); done <- err }()
	<-started
	if _, err := s.Call(ctx, Request{Name: "screenshot"}); err == nil || err.Error() != "device busy" {
		t.Fatal(err)
	}
	if _, err := s.Call(t.Context(), Request{Name: "back"}); err == nil || err.Error() != "device busy" {
		t.Fatal("action raced with OCR", err)
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) || s.frame.Load() != nil {
		t.Fatal("canceled frame published", err)
	}
}

func TestTransfers(t *testing.T) {
	p := &stub{}
	s := New(p)
	home := t.TempDir()
	t.Setenv("HOME", home)
	dest, err := s.Call(t.Context(), Request{Name: "pull", LocalPath: "~/file", RemotePath: "remote"})
	if err != nil || *dest.Bytes != 42 || !filepath.IsAbs(p.local) || p.local != dest.Path {
		t.Fatal(dest, err)
	}
	upload, err := s.Call(t.Context(), Request{Name: "push", LocalPath: "~/link/../file", RemotePath: "remote"})
	if err != nil || *upload.Bytes != 0 || p.local != home+"/link/../file" || upload.Path != "remote" {
		t.Fatal(upload, err)
	}
}

func TestTextOnlyRegionDoesNotLeakOutsideText(t *testing.T) {
	s := New(&stub{})
	region := vision.Region{X: 20, Y: 40, Width: 130, Height: 100}
	s.recognize = func(_ context.Context, raw []byte) ([]vision.Element, error) {
		if string(raw) != "frame" {
			t.Fatal("did not use original PNG")
		}
		return []vision.Element{
			{ID: 1, Text: "private", Box: vision.Region{X: 10, Y: 40, Width: 130, Height: 22}},
			{ID: 2, Text: "target", CX: 85, CY: 90, Box: region, Confidence: .8},
		}, nil
	}
	r := Request{Name: "screenshot", OCROnly: true, Region: &region}
	got, err := s.Call(t.Context(), r)
	if err != nil || len(got.PNG) > 0 || len(got.Elements) != 1 || got.Text != "1 (85, 90) target" || got.Elements[0].Confidence != .8 {
		t.Fatal(got, err)
	}
	region.X = 3000
	if _, err := s.Call(t.Context(), r); err == nil {
		t.Fatal("region outside the screen")
	}
}
