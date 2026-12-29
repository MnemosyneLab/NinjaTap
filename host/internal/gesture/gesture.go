// Package gesture generates /inject sequences for the HONOR DNY-NX9.
// All coordinates are full-frame pixels with optional 1/8-pixel subpixel offsets.
// The player rotates and scales them to native raw axes.
package gesture

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
)

const (
	Width         = 1264
	Height        = 2736
	SubpixelScale = 8
	MaxTaps       = 32
	MaxHoldMS     = 10_000
	HoldDragMS    = 500
	HoldEdge      = 140
	MaxPinchGap   = 3013 // ceil of the display diagonal between extreme pixels
	frameMS       = 17
)

type Point struct {
	X int `json:"x"`
	Y int `json:"y"`
}

// Request holds one point for a tap, long press or pinch center, two for
// a stroke, and up to MaxTaps for taps. MS is the requested hold duration.
type Request struct {
	Name             string
	Points           []Point
	MS               int
	StartGap, EndGap int
}

type Contact struct {
	Point
	SubX        int `json:"sub_x,omitempty"`
	SubY        int `json:"sub_y,omitempty"`
	Pressure    int `json:"pressure"`
	Major       int `json:"major"`
	Minor       int `json:"minor"`
	Orientation int `json:"orientation"`
}

type Step struct {
	Action string `json:"action"`
	ID     int    `json:"id"`
	MS     int    `json:"ms,omitempty"`
	*Contact
}

// Sleep is the only variant without an id. Finger 0 and pixel 0 are valid
// and must be present in the other variants.
func (s Step) MarshalJSON() ([]byte, error) {
	if s.Action == "sleep" {
		return json.Marshal(struct {
			Action string `json:"action"`
			MS     int    `json:"ms"`
		}{s.Action, s.MS})
	}
	type wire Step
	return json.Marshal(wire(s))
}

func (p Point) inside(size Point) bool {
	return p.X >= 0 && p.X < size.X && p.Y >= 0 && p.Y < size.Y
}

// Size returns the full-frame dimensions, or zeroes for an unknown rotation.
func Size(rotation int) (width, height int) {
	switch rotation {
	case 0, 2:
		return Width, Height
	case 1, 3:
		return Height, Width
	default:
		return 0, 0
	}
}

// Build validates the entire gesture before playback, returning the sum
// of the waits so the caller can budget its network timeout.
func Build(req Request, rotation int) ([]Step, int, error) {
	s := sampler{rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64()))}
	return s.build(req, rotation)
}

func (s sampler) build(req Request, rotation int) ([]Step, int, error) {
	width, height := Size(rotation)
	if width == 0 {
		return nil, 0, fmt.Errorf("invalid display rotation: %d", rotation)
	}
	size := Point{width, height}
	want := 1
	switch req.Name {
	case "taps":
		want = len(req.Points)
		if want < 1 || want > MaxTaps {
			return nil, 0, fmt.Errorf("taps accepts 1 to %d points", MaxTaps)
		}
	case "drag", "hold_drag", "slow_drag", "flick":
		want = 2
	case "tap", "tap_exact", "long_press", "pinch":
	default:
		return nil, 0, fmt.Errorf("unknown gesture %q", req.Name)
	}
	if len(req.Points) != want {
		return nil, 0, fmt.Errorf("%s expects %d point(s)", req.Name, want)
	}
	for _, p := range req.Points {
		if !p.inside(size) {
			return nil, 0, fmt.Errorf("point outside the screen: %d, %d (%d x %d)", p.X, p.Y, size.X, size.Y)
		}
	}
	if (req.Name == "hold_drag" || req.Name == "long_press") && (req.MS < 1 || req.MS > MaxHoldMS) {
		return nil, 0, fmt.Errorf("duration must be between 1 and %d ms", MaxHoldMS)
	}

	start := req.Points[0]
	var steps []Step
	switch req.Name {
	case "tap", "tap_exact", "taps":
		for i, p := range req.Points {
			if i > 0 {
				steps = append(steps, Step{Action: "sleep", MS: s.draw(85, 195)})
			}
			var path []samplePoint
			if req.Name == "tap_exact" {
				path = s.exactTap(p)
			} else {
				p.X += s.draw(-4, 4)
				p.Y += s.draw(-4, 4)
				path = s.tapPath(p, size)
			}
			steps = append(steps, s.sequence(size, false, path)...)
		}
	case "pinch":
		if min(req.StartGap, req.EndGap) < 1 || max(req.StartGap, req.EndGap) > MaxPinchGap {
			return nil, 0, fmt.Errorf("gaps must be between 1 and %d px", MaxPinchGap)
		}
		left, right := s.pinch(start, req.StartGap, req.EndGap, size)
		if left == nil {
			return nil, 0, fmt.Errorf("pinch does not fit on the screen; move the center inward or reduce the gaps")
		}
		steps = s.sequence(size, false, left, right)
	case "long_press":
		steps = s.sequence(size, true, s.hold(start, req.MS, size))
	default:
		if req.Name == "hold_drag" && (start.X < HoldEdge || start.X >= size.X-HoldEdge) {
			return nil, 0, fmt.Errorf("hold_drag must start at least %d px from the left and right edges", HoldEdge)
		}
		steps = s.sequence(size, req.Name == "hold_drag", s.stroke(req, size))
	}

	waitMS := 0
	for _, step := range steps {
		waitMS += step.MS
	}
	return steps, waitMS, nil
}

// The player groups adjacent contacts into one frame, delimited by sleep or up.
// Every gesture sleeps briefly before lifting so the final move and up never
// collide on the same millisecond; multi-finger lifts are staggered slightly.
func (s sampler) sequence(size Point, wander bool, paths ...[]samplePoint) []Step {
	count := len(paths[0])
	fingers := make([][]Contact, len(paths))
	for id, path := range paths {
		fingers[id] = s.contacts(path, size, wander)
	}
	steps := make([]Step, 0, (len(paths)+1)*count+2*len(paths))
	for i := range count {
		action := "down"
		if i > 0 {
			steps = append(steps, Step{Action: "sleep", MS: paths[0][i].waitMS})
			action = "move"
		}
		for id, finger := range fingers {
			steps = append(steps, Step{Action: action, ID: id, Contact: &finger[i]})
		}
	}
	// Pre-lift dwell so the lift event lands on a distinct frame timestamp.
	steps = append(steps, Step{Action: "sleep", MS: s.draw(9, 17)})
	for id := range fingers {
		if id > 0 {
			steps = append(steps, Step{Action: "sleep", MS: s.draw(6, 20)})
		}
		steps = append(steps, Step{Action: "up", ID: id})
	}
	return steps
}

// Contact axes use the measured raw ranges in docs/devices/DNY-NX9.md.
// A long hold has less pressure noise and a single change in contact area.
func (s sampler) contacts(path []samplePoint, size Point, wander bool) []Contact {
	hold, down, up, rise := s.draw(480, 760), s.draw(140, 380), s.draw(120, 400), s.draw(50, 130)
	major := s.draw(160, 250)
	minor, shrink, facing := major-s.draw(0, 40), s.draw(24, 56), s.draw(-70, 70)
	climb, noise, change, at := 0, 40, 0, len(path)
	if wander {
		climb, noise = s.draw(-30, 80), 12
		change = []int{18, -19}[s.IntN(2)]
		if len(path) >= 8 {
			at = s.draw(len(path)/3, 2*len(path)/3-1)
		}
	}
	contacts := make([]Contact, len(path))
	last := len(path) - 1
	age := 0
	for i, sp := range path {
		if i > 0 {
			age += sp.waitMS
		}
		pt, subX, subY := splitRaw(sp.rx, sp.ry, size)
		c := Contact{
			Point:       pt,
			SubX:        subX,
			SubY:        subY,
			Major:       major,
			Minor:       minor,
			Orientation: facing + s.draw(-12, 12),
		}
		switch {
		case i == 0:
			c.Pressure = down
			c.Major -= shrink
			c.Minor -= shrink
		case i == last:
			c.Pressure = up
			if up >= contacts[i-1].Pressure {
				c.Pressure = down
			}
		case age < rise:
			c.Pressure = down + (hold-down)*age/rise
		default:
			c.Pressure = hold + climb*i/last + s.draw(-noise, noise)
		}
		if i >= at {
			c.Major += change
			c.Minor = min(c.Major, c.Minor)
		}
		contacts[i] = c
	}
	return contacts
}
