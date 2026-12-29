package gesture

import (
	"encoding/json"
	"maps"
	"slices"
	"testing"
)

// The player requires every contact field, including id, x, y and orientation
// when zero. Sleep and up each have a different payload.
func TestStepWireFormat(t *testing.T) {
	steps, _, err := Build(Request{Name: "tap_exact", Points: []Point{{0, 0}}}, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range steps {
		want := map[string]any{"action": step.Action}
		switch step.Action {
		case "down", "move":
			step.Orientation = 0
			want["id"], want["x"], want["y"], want["orientation"] = 0.0, 0.0, 0.0, 0.0
			want["major"], want["minor"], want["pressure"] = float64(step.Major), float64(step.Minor), float64(step.Pressure)
		case "sleep":
			want["ms"] = float64(step.MS)
		case "up":
			want["id"] = 0.0
		}
		b, err := json.Marshal(step)
		if err != nil {
			t.Fatal(err)
		}
		var got map[string]any
		if err := json.Unmarshal(b, &got); err != nil || !maps.Equal(got, want) {
			t.Fatalf("encoded %s, want %v (decode error %v)", b, want, err)
		}
	}
}

func TestSubpixelWireFormat(t *testing.T) {
	steps, _, err := Build(Request{Name: "tap", Points: []Point{{600, 1200}}}, 0)
	if err != nil {
		t.Fatal(err)
	}
	hasSubpixel := false
	for _, step := range steps {
		if step.Action != "down" && step.Action != "move" {
			continue
		}
		if step.SubX < 0 || step.SubX >= SubpixelScale || step.SubY < 0 || step.SubY >= SubpixelScale {
			t.Fatalf("subpixel out of range: %+v", step.Contact)
		}
		if step.SubX != 0 || step.SubY != 0 {
			hasSubpixel = true
		}
	}
	if !hasSubpixel {
		t.Fatal("expected non-zero subpixel offsets on regular tap")
	}
}

func TestTapsAreSeparateContactsInOrder(t *testing.T) {
	points := []Point{{200, 100}, {400, 100}, {600, 100}}
	steps, _, err := Build(Request{Name: "taps", Points: points}, 0)
	if err != nil {
		t.Fatal(err)
	}
	for i, p := range points {
		if i > 0 {
			if len(steps) == 0 || steps[0].Action != "sleep" || steps[0].MS < 85 || steps[0].MS > 195 {
				t.Fatalf("missing tap gap before point %d: %+v", i, steps[0])
			}
			steps = steps[1:]
		}
		if len(steps) == 0 || steps[0].Action != "down" || steps[0].X < p.X-4 || steps[0].X > p.X+4 ||
			steps[0].Y < p.Y-4 || steps[0].Y > p.Y+4 {
			t.Fatalf("expected tap near %v", p)
		}
		steps = steps[1:]
		for len(steps) >= 2 && steps[0].Action == "sleep" && steps[1].Action == "move" {
			steps = steps[2:]
		}
		if len(steps) < 2 || steps[0].Action != "sleep" || steps[0].MS < 9 || steps[0].MS > 16 || steps[1].Action != "up" {
			t.Fatalf("missing pre-lift delay or lift after point %d", i)
		}
		steps = steps[2:]
	}
	if len(steps) != 0 {
		t.Fatalf("unexpected %d steps after last tap", len(steps))
	}
}

func TestBuildOnEachRotation(t *testing.T) {
	for rotation := range 4 {
		w, h := 1264, 2736
		if rotation%2 == 1 {
			w, h = h, w
		}
		corners := []Point{{0, 0}, {w - 1, h - 1}}
		for _, req := range []Request{
			{Name: "back"},
			{Name: "home"},
			{Name: "tap", Points: corners[:1]},
			{Name: "tap_exact", Points: corners[1:]},
			{Name: "taps", Points: slices.Repeat(corners, 16)},
			{Name: "long_press", Points: corners[:1], MS: 10000},
			{Name: "hold_drag", Points: []Point{{140, 0}, corners[1]}, MS: 10000},
			{Name: "hold_drag", Points: []Point{{w - 141, 0}, corners[1]}, MS: 1},
			{Name: "drag", Points: corners},
			{Name: "slow_drag", Points: corners},
			{Name: "flick", Points: corners},
			{Name: "pinch", Points: []Point{{w / 2, h / 2}}, StartGap: 560, EndGap: 180},
			// A one-pixel spread along the edge still fits. The fingers
			// must not collapse to the same pixel under rounding.
			{Name: "pinch", Points: []Point{{0, h / 2}}, StartGap: 1, EndGap: 560},
		} {
			steps, wait, err := Build(req, rotation)
			if err != nil {
				t.Fatalf("%s rotation %d: %v", req.Name, rotation, err)
			}
			if len(steps) < 5 || steps[0].Action != "down" || steps[len(steps)-1].Action != "up" {
				t.Fatalf("%s rotation %d: incomplete gesture", req.Name, rotation)
			}
			total := 0
			for i, s := range steps {
				switch s.Action {
				case "down", "move":
					if s.Contact == nil || s.X < 0 || s.X >= w || s.Y < 0 || s.Y >= h ||
						s.SubX < 0 || s.SubX >= SubpixelScale || s.SubY < 0 || s.SubY >= SubpixelScale {
						t.Fatalf("%s rotation %d: invalid contact %+v", req.Name, rotation, s.Contact)
					}
					if req.Name == "tap_exact" && (s.Point != corners[1] || s.SubX != 0 || s.SubY != 0) {
						t.Fatalf("tap_exact drifted to %+v", s.Contact)
					}
					if s.ID == 1 && (i == 0 || steps[i-1].Contact == nil || s.Point == steps[i-1].Point) {
						t.Fatalf("invalid pinch pair at step %d", i)
					}
				case "sleep":
					if s.MS <= 0 {
						t.Fatalf("%s rotation %d: non-positive sleep %d", req.Name, rotation, s.MS)
					}
					total += s.MS
				case "up":
					// Every up must be preceded by a sleep so it never shares a millisecond with move or another up.
					if i == 0 || steps[i-1].Action != "sleep" {
						t.Fatalf("%s rotation %d: up at step %d not preceded by sleep", req.Name, rotation, i)
					}
				default:
					t.Fatalf("unknown action %q", s.Action)
				}
			}
			// phone/src/play.rs and phone/src/http.rs cap duration and request body.
			body, err := json.Marshal(map[string]any{"rotation": rotation, "sequence": steps})
			if err != nil || len(body) > 256*1024 || total != wait || wait <= 0 || wait > 15000 {
				t.Fatalf("%s rotation %d: wait=%d sum=%d bytes=%d err=%v", req.Name, rotation, wait, total, len(body), err)
			}
		}
	}
}

func TestBuildRejectsBeforePlayback(t *testing.T) {
	center := []Point{{632, 1368}}
	for _, req := range []Request{
		{Name: "unknown", Points: center},
		{Name: "back", Points: center},
		{Name: "home", Points: center},
		{Name: "tap"},
		{Name: "tap_exact", Points: []Point{{-1, 0}}},
		{Name: "taps"},
		{Name: "taps", Points: make([]Point, 33)},
		{Name: "taps", Points: []Point{{0, 0}, {1264, 0}}},
		{Name: "drag", Points: center},
		{Name: "slow_drag", Points: []Point{{0, 0}, {1, 2736}}},
		{Name: "hold_drag", Points: []Point{{139, 20}, {200, 300}}, MS: 500},
		{Name: "hold_drag", Points: []Point{{1124, 20}, {200, 300}}, MS: 500},
		{Name: "hold_drag", Points: []Point{{400, 20}, {200, 300}}, MS: 0},
		{Name: "hold_drag", Points: []Point{{400, 20}, {200, 300}}, MS: 10001},
		{Name: "long_press", Points: center, MS: 0},
		{Name: "long_press", Points: center, MS: 10001},
		{Name: "pinch", Points: center, StartGap: 0, EndGap: 100},
		{Name: "pinch", Points: center, StartGap: 100, EndGap: 3014},
		{Name: "pinch", Points: []Point{{0, 0}}, StartGap: 300, EndGap: 500},
	} {
		if steps, wait, err := Build(req, 0); err == nil || len(steps) != 0 || wait != 0 {
			t.Errorf("expected rejection without steps for %+v", req)
		}
	}
	for _, rotation := range []int{1, 3} {
		if _, _, err := Build(Request{Name: "tap", Points: center}, rotation); err == nil {
			t.Errorf("unexpected portrait coordinates accepted at rotation %d", rotation)
		}
	}
	for _, rotation := range []int{-1, 4} {
		if _, _, err := Build(Request{Name: "tap", Points: []Point{{0, 0}}}, rotation); err == nil {
			t.Errorf("unexpected rotation %d accepted", rotation)
		}
	}
}
