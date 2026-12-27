package vision

import (
	"context"
	"errors"
	"image"
	"slices"
	"testing"
)

func TestPixelBox(t *testing.T) {
	// A label near the top of a landscape frame.
	if got, want := pixelBox(2736, 1264, .25, .75, .5, .125), image.Rect(684, 158, 2052, 316); got != want {
		t.Fatalf("box %v, want %v", got, want)
	}
	if got, want := pixelBox(120, 240, 0, 0, .25, .125), image.Rect(0, 210, 30, 240); got != want {
		t.Fatalf("box %v, want %v", got, want)
	}
}

func TestElements(t *testing.T) {
	got := elements([]hit{
		{image.Rect(48, 160, 168, 200), "ready"},
		{image.Rect(200, 100, 360, 140), "pressure"},
		{image.Rect(48, 90, 228, 140), "logging"},
		{image.Rect(168, 160, 200, 200), "设置"},
		{image.Rect(0, 0, 300, 300), " \t"},
	})
	want := []Element{
		{1, 204, 115, "logging pressure"},
		{2, 108, 180, "ready"},
		{3, 184, 180, "设置"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("elements = %v, want %v", got, want)
	}
	if text := Format(got); text != "1 (204, 115) logging pressure\n2 (108, 180) ready\n3 (184, 180) 设置" {
		t.Errorf("unexpected text %q", text)
	}
	if text := Format(nil); text != "No text on the screen." {
		t.Errorf("unexpected empty text %q", text)
	}
}

func TestElementsMergeUntilStable(t *testing.T) {
	got := elements([]hit{
		{image.Rect(0, 0, 4, 4), "one"},
		{image.Rect(0, 5, 6, 10), "three"},
		{image.Rect(5, 0, 10, 6), "two"},
	})
	if !slices.Equal(got, []Element{{1, 5, 5, "one two three"}}) {
		t.Fatalf("merged elements = %v", got)
	}
}

func TestRecognizeBadInput(t *testing.T) {
	if _, err := Recognize(t.Context(), nil); err == nil {
		t.Error("accepted empty data")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Recognize(ctx, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled request returned %v", err)
	}
}
