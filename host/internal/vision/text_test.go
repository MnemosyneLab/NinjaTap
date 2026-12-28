package vision

import (
	"context"
	"encoding/json"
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
	if got, want := pixelBox(100, 100, -.05, .8, .3, .25), image.Rect(0, 0, 25, 20); got != want {
		t.Fatalf("top-left clip = %v, want %v", got, want)
	}
	if got, want := pixelBox(100, 100, .8, -.05, .25, .3), image.Rect(80, 75, 100, 100); got != want {
		t.Fatalf("bottom-right clip = %v, want %v", got, want)
	}
	if got, want := pixelBox(100, 100, .998, 0, .002, .002), image.Rect(99, 99, 100, 100); got != want {
		t.Fatalf("last pixel = %v, want %v", got, want)
	}
	if !pixelBox(100, 100, .2, .3, 0, .1).Empty() || !pixelBox(100, 100, -.004, .3, .002, .1).Empty() {
		t.Fatal("an empty or offscreen box became visible after rounding")
	}
}

func TestElements(t *testing.T) {
	got := elements([]hit{
		{image.Rect(48, 160, 168, 200), "ready", .95},
		{image.Rect(200, 100, 360, 140), "pressure", .87},
		{image.Rect(48, 90, 228, 140), "logging", .91},
		{image.Rect(168, 160, 200, 200), "设置", .84},
		{image.Rect(0, 0, 300, 300), " \t", .83},
		{image.Rectangle{}, "empty box", 1},
	})
	want := []Element{
		{1, 138, 115, "logging", Region{48, 90, 180, 50}, .91},
		{2, 280, 120, "pressure", Region{200, 100, 160, 40}, .87},
		{3, 108, 180, "ready", Region{48, 160, 120, 40}, .95},
		{4, 184, 180, "设置", Region{168, 160, 32, 40}, .84},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("elements = %v, want %v", got, want)
	}
	if text := Format(got); text != "1 (138, 115) logging\n2 (280, 120) pressure\n3 (108, 180) ready\n4 (184, 180) 设置" {
		t.Errorf("unexpected text %q", text)
	}
	if text := Format(nil); text != "No text on the screen." {
		t.Errorf("unexpected empty text %q", text)
	}
}

func TestElementJSON(t *testing.T) {
	got, err := json.Marshal(elements([]hit{{image.Rect(3, 4, 8, 11), "one", .75}})[0])
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != `{"id":1,"cx":5,"cy":7,"text":"one","box":{"x":3,"y":4,"width":5,"height":7},"confidence":0.75}` {
		t.Fatalf("element JSON = %s", got)
	}
}

func TestInRegion(t *testing.T) {
	// Both crossing labels have centers inside. They must not be joined to
	// adjacent observations or leak into text returned for the selected area.
	input := []Element{
		{1, 15, 25, "crosses left", Region{9, 20, 12, 10}, .93},
		{2, 20, 25, "first", Region{10, 20, 20, 10}, .95},
		{3, 25, 30, "empty", Region{25, 30, 0, 0}, .9},
		{4, 35, 35, "last", Region{30, 30, 10, 10}, .78},
		{5, 35, 36, "crosses bottom", Region{30, 31, 10, 10}, .82},
	}
	before := slices.Clone(input)
	got := InRegion(input, image.Rect(10, 20, 40, 40))
	want := []Element{before[1], before[3]}
	want[0].ID, want[1].ID = 1, 2
	if !slices.Equal(got, want) {
		t.Fatalf("region = %v, want %v", got, want)
	}
	got[0].Text = "changed"
	if !slices.Equal(input, before) {
		t.Fatal("region changed source observations or shared their backing array")
	}
	if len(InRegion(input, image.Rectangle{})) != 0 {
		t.Fatal("empty area returned observations")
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
