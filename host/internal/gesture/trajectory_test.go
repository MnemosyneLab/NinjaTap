package gesture

import (
	"math"
	"math/rand/v2"
	"reflect"
	"testing"
)

// Sweep deterministic draws so failures are reproducible.
func sample(t *testing.T, req Request, seed uint64) []Step {
	t.Helper()
	s := sampler{rand.New(rand.NewPCG(seed, 1))}
	steps, _, err := s.build(req, 0)
	if err != nil {
		t.Fatalf("%s seed %d: %v", req.Name, seed, err)
	}
	return steps
}

func distance(a, b Point) float64 {
	return math.Hypot(float64(a.X-b.X), float64(a.Y-b.Y))
}

func finger(t *testing.T, steps []Step) []Contact {
	t.Helper()
	if steps[0].Action != "down" || steps[len(steps)-1].Action != "up" {
		t.Fatal("incomplete stroke")
	}
	samples := []Contact{*steps[0].Contact}
	for i := 1; i < len(steps)-1; i += 2 {
		if steps[i].Action != "sleep" || steps[i].MS != 17 || steps[i+1].Action != "move" {
			t.Fatalf("unexpected frame at step %d", i)
		}
		samples = append(samples, *steps[i+1].Contact)
	}
	last := len(samples) - 1
	if samples[0].Major >= samples[1].Major || samples[0].Pressure >= samples[1].Pressure || samples[last].Pressure >= samples[last-1].Pressure {
		t.Fatal("contact must grow on landing and release pressure before liftoff")
	}
	for _, c := range samples {
		if c.Minor <= 0 || c.Minor > c.Major || c.Pressure <= 0 || c.Orientation < -90 || c.Orientation > 90 {
			t.Fatalf("invalid contact %+v", c)
		}
	}
	return samples
}

func TestPresses(t *testing.T) {
	p := Point{632, 1500}
	for seed := range uint64(32) {
		taps := finger(t, sample(t, Request{Name: "tap", Points: []Point{p}}, seed))
		if len(taps) < 3 || len(taps) > 6 || distance(taps[0].Point, p) > 6 {
			t.Fatalf("seed %d: unexpected tap", seed)
		}
		for _, c := range taps {
			if c.Point != taps[0].Point {
				t.Fatalf("seed %d: tap moved", seed)
			}
		}
		hold := finger(t, sample(t, Request{Name: "long_press", Points: []Point{p}, MS: 1000}, seed))
		last := len(hold) - 1
		if hold[0].Point != p || hold[last].Point == p || hold[1].Major == hold[last].Major || math.Abs(float64(last*frameMS-1000)) > 90 {
			t.Fatalf("seed %d: unexpected long press profile", seed)
		}
		for _, c := range hold {
			if distance(c.Point, p) > 5 {
				t.Fatalf("seed %d: hold drifted to %v", seed, c.Point)
			}
		}
	}
}

func TestStrokeProfiles(t *testing.T) {
	a, b := Point{200, 800}, Point{1200, 800}
	for _, name := range []string{"drag", "hold_drag", "slow_drag", "flick"} {
		t.Run(name, func(t *testing.T) {
			req := Request{Name: name, Points: []Point{a, b}, MS: 1200}
			durations := map[int]bool{}
			for seed := range uint64(32) {
				contacts := finger(t, sample(t, req, seed))
				last := len(contacts) - 1
				durations[last] = true
				if contacts[0].Point != a || contacts[last].Point != b {
					t.Fatalf("seed %d: wrong endpoints", seed)
				}
				peak, lift, maxBow := 0., 0., 0.
				for i := 1; i <= last; i++ {
					lift = distance(contacts[i].Point, contacts[i-1].Point)
					peak = max(peak, lift)
					maxBow = max(maxBow, math.Abs(float64(contacts[i].Y-a.Y)))
				}
				if maxBow < 2 || maxBow > 21 {
					t.Fatalf("seed %d: bow %.2f", seed, maxBow)
				}
				switch name {
				case "drag", "hold_drag":
					settled := 0
					for contacts[last-settled-1].Point == b {
						settled++
					}
					if name == "drag" && (settled < 23 || settled > 39) {
						t.Fatalf("seed %d: drag hold %d frames", seed, settled)
					}
					if name == "hold_drag" {
						near := 0
						for distance(contacts[near+1].Point, a) <= 6 {
							near++
						}
						if near*frameMS < 1090 || near*frameMS > 1500 || settled < 4 || settled > 11 {
							t.Fatalf("seed %d: initial hold %d ms, settled %d frames", seed, near*frameMS, settled)
						}
					}
				case "slow_drag":
					if lift < 1 || lift > 5 || peak <= 2*lift {
						t.Fatalf("seed %d: slow lift %.2f peak %.2f", seed, lift, peak)
					}
				case "flick":
					if peak != lift || lift < 100 || math.Abs(float64(last*frameMS-250)) > 40 {
						t.Fatalf("seed %d: flick lift %.2f peak %.2f", seed, lift, peak)
					}
				}
			}
			if len(durations) < 2 {
				t.Fatal("duration did not vary")
			}
		})
	}
}

func TestOnePixelSlowDrag(t *testing.T) {
	req := Request{Name: "slow_drag", Points: []Point{{501, 500}, {500, 500}}}
	contacts := finger(t, sample(t, req, 7))
	for _, c := range contacts[:len(contacts)-1] {
		if c.Point != req.Points[0] {
			t.Fatalf("short drag strayed to %v before lift", c.Point)
		}
	}
	if contacts[len(contacts)-1].Point != req.Points[1] {
		t.Fatal("missed final pixel")
	}
}

func TestPinchFrames(t *testing.T) {
	for _, req := range []Request{
		{Name: "pinch", Points: []Point{{632, 1600}}, StartGap: 560, EndGap: 180},
		// Only a vertical trajectory fits at the left edge.
		{Name: "pinch", Points: []Point{{0, 1368}}, StartGap: 1, EndGap: 2600},
	} {
		for seed := range uint64(16) {
			steps := sample(t, req, seed)
			if !reflect.DeepEqual(steps, sample(t, req, seed)) {
				t.Fatal("same seed produced different trajectories")
			}
			n := len(steps)
			if steps[n-2] != (Step{Action: "up", ID: 0}) || steps[n-1] != (Step{Action: "up", ID: 1}) {
				t.Fatal("unexpected lift order")
			}
			for i := 0; i < n-2; i += 3 {
				action := "down"
				if i > 0 {
					action = "move"
					if steps[i-1] != (Step{Action: "sleep", MS: 17}) {
						t.Fatal("missing delay")
					}
				}
				l, r := steps[i], steps[i+1]
				if l.Action != action || r.Action != action || l.ID != 0 || r.ID != 1 || l.Point == r.Point {
					t.Fatalf("seed %d: invalid pair at %d", seed, i)
				}
				gap := distance(l.Point, r.Point)
				if i == 0 && math.Abs(gap-float64(req.StartGap)) > 1.5 || i == n-4 && math.Abs(gap-float64(req.EndGap)) > 1.5 {
					t.Fatalf("seed %d: unexpected gap %.2f", seed, gap)
				}
			}
		}
	}
}
