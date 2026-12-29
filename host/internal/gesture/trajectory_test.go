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

func contactDistance(a, b Contact) float64 {
	ax := float64(a.X) + float64(a.SubX)/SubpixelScale
	ay := float64(a.Y) + float64(a.SubY)/SubpixelScale
	bx := float64(b.X) + float64(b.SubX)/SubpixelScale
	by := float64(b.Y) + float64(b.SubY)/SubpixelScale
	return math.Hypot(ax-bx, ay-by)
}

func finger(t *testing.T, steps []Step) ([]Contact, []int) {
	t.Helper()
	if len(steps) < 5 || steps[0].Action != "down" || steps[len(steps)-1].Action != "up" {
		t.Fatal("incomplete stroke")
	}
	if steps[len(steps)-2].Action != "sleep" || steps[len(steps)-2].MS < 9 || steps[len(steps)-2].MS > 17 {
		t.Fatalf("missing pre-lift sleep before up: %+v", steps[len(steps)-2])
	}
	samples := []Contact{*steps[0].Contact}
	waits := []int{0}
	for i := 1; i < len(steps)-2; i += 2 {
		if steps[i].Action != "sleep" || steps[i].MS <= 0 || steps[i+1].Action != "move" {
			t.Fatalf("unexpected frame at step %d: %+v %+v", i, steps[i], steps[i+1])
		}
		waits = append(waits, steps[i].MS)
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
	return samples, waits
}

func sumMS(waits []int) int {
	total := 0
	for _, w := range waits {
		total += w
	}
	return total
}

func TestPresses(t *testing.T) {
	p := Point{632, 1500}
	for seed := range uint64(32) {
		taps, tapWaits := finger(t, sample(t, Request{Name: "tap", Points: []Point{p}}, seed))
		if len(taps) < 3 || len(taps) > 6 || distance(taps[0].Point, p) > 6 {
			t.Fatalf("seed %d: unexpected tap", seed)
		}
		for _, c := range taps {
			if contactDistance(c, taps[0]) > 2.5 {
				t.Fatalf("seed %d: tap drifted too far: %.2f px", seed, contactDistance(c, taps[0]))
			}
		}
		if sumMS(tapWaits) < 25 || sumMS(tapWaits) > 120 {
			t.Fatalf("seed %d: unexpected tap duration %d ms", seed, sumMS(tapWaits))
		}

		hold, holdWaits := finger(t, sample(t, Request{Name: "long_press", Points: []Point{p}, MS: 1000}, seed))
		last := len(hold) - 1
		holdDur := sumMS(holdWaits)
		// Sparse hold reporting: far fewer frames than 60Hz flooding (~12-25 frames for 1s).
		if hold[0].Point != p || contactDistance(hold[last], hold[0]) < 1.0 || hold[1].Major == hold[last].Major ||
			math.Abs(float64(holdDur-1000)) > 110 || len(hold) > 30 {
			t.Fatalf("seed %d: unexpected long press profile: frames=%d dur=%dms", seed, len(hold), holdDur)
		}
		for _, c := range hold {
			if distance(c.Point, p) > 6 {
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
				contacts, waits := finger(t, sample(t, req, seed))
				last := len(contacts) - 1
				totalDur := sumMS(waits)
				durations[totalDur] = true
				if contacts[0].Point != a || contacts[last].Point != b {
					t.Fatalf("seed %d: wrong endpoints", seed)
				}
				peak, lift, maxBow := 0., 0., 0.
				for i := 1; i <= last; i++ {
					lift = contactDistance(contacts[i], contacts[i-1])
					peak = max(peak, lift)
					maxBow = max(maxBow, math.Abs(float64(contacts[i].Y-a.Y)))
				}
				if maxBow < 2 || maxBow > 22 {
					t.Fatalf("seed %d: bow %.2f", seed, maxBow)
				}
				switch name {
				case "drag", "hold_drag":
					settledMS := 0
					for idx := last; idx > 0 && contacts[idx-1].Point == b; idx-- {
						settledMS += waits[idx]
					}
					if name == "drag" && (settledMS < 380 || settledMS > 620) {
						t.Fatalf("seed %d: drag hold %d ms", seed, settledMS)
					}
					if name == "hold_drag" {
						nearMS := 0
						for idx := 1; idx <= last && distance(contacts[idx].Point, a) <= 6; idx++ {
							nearMS += waits[idx]
						}
						if nearMS < 1050 || nearMS > 1550 || settledMS < 60 || settledMS > 160 {
							t.Fatalf("seed %d: initial hold %d ms, settled %d ms", seed, nearMS, settledMS)
						}
					}
				case "slow_drag":
					if lift < 0.8 || lift > 5.5 || peak <= 2*lift {
						t.Fatalf("seed %d: slow lift %.2f peak %.2f", seed, lift, peak)
					}
				case "flick":
					if peak != lift || lift < 95 || math.Abs(float64(totalDur-250)) > 60 {
						t.Fatalf("seed %d: flick lift %.2f peak %.2f dur %d", seed, lift, peak, totalDur)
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
	contacts, _ := finger(t, sample(t, req, 7))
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
			if steps[n-4].Action != "sleep" || steps[n-3] != (Step{Action: "up", ID: 0}) ||
				steps[n-2].Action != "sleep" || steps[n-2].MS < 6 || steps[n-2].MS > 20 ||
				steps[n-1] != (Step{Action: "up", ID: 1}) {
				t.Fatalf("unexpected staggered lift tail: %+v", steps[n-4:])
			}
			for i := 0; i < n-4; i += 3 {
				action := "down"
				if i > 0 {
					action = "move"
					if steps[i-1].Action != "sleep" || steps[i-1].MS < 14 || steps[i-1].MS > 19 {
						t.Fatalf("missing jittered delay: %+v", steps[i-1])
					}
				}
				l, r := steps[i], steps[i+1]
				if l.Action != action || r.Action != action || l.ID != 0 || r.ID != 1 || l.Point == r.Point {
					t.Fatalf("seed %d: invalid pair at %d", seed, i)
				}
				gap := contactDistance(*l.Contact, *r.Contact)
				if i == 0 && math.Abs(gap-float64(req.StartGap)) > 1.5 || i == n-6 && math.Abs(gap-float64(req.EndGap)) > 1.5 {
					t.Fatalf("seed %d: unexpected gap %.2f", seed, gap)
				}
			}
		}
	}
}
