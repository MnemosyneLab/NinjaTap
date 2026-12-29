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
	activeStepMS  = 7.5  // ~133 Hz active scan rate matching DNY-NX9 real touch (~6 ms resampled)
	tapStepMS     = 14.0 // sparser stationary cadence for taps
)

type Point struct {
	X int `json:"x"`
	Y int `json:"y"`
}

// Request holds one point for a tap, long press or pinch center, two for
// a stroke, up to MaxTaps for taps, and zero for edge navigation (back/home).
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
	case "back", "home":
		want = 0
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

	var steps []Step
	switch req.Name {
	case "back":
		steps = s.sequence(size, seqOptions{fallPct: 12, movingLift: true}, s.backSwipe(size))
	case "home":
		steps = s.sequence(size, seqOptions{fallPct: 12, movingLift: true}, s.homeSwipe(size))
	case "tap", "tap_exact", "taps":
		for i, p := range req.Points {
			if i > 0 {
				steps = append(steps, Step{Action: "sleep", MS: s.draw(85, 195)})
			}
			var path []samplePoint
			fallPct := 35
			if req.Name == "tap_exact" {
				path = s.exactTap(p)
				fallPct = 0
			} else {
				p.X += s.draw(-4, 4)
				p.Y += s.draw(-4, 4)
				path = s.tapPath(p, size)
			}
			steps = append(steps, s.sequence(size, seqOptions{fallPct: fallPct}, path)...)
		}
	case "pinch":
		start := req.Points[0]
		if min(req.StartGap, req.EndGap) < 1 || max(req.StartGap, req.EndGap) > MaxPinchGap {
			return nil, 0, fmt.Errorf("gaps must be between 1 and %d px", MaxPinchGap)
		}
		left, right := s.pinch(start, req.StartGap, req.EndGap, size)
		if left == nil {
			return nil, 0, fmt.Errorf("pinch does not fit on the screen; move the center inward or reduce the gaps")
		}
		steps = s.sequence(size, seqOptions{fallPct: 8}, left, right)
	case "long_press":
		steps = s.sequence(size, seqOptions{wander: true}, s.hold(req.Points[0], req.MS, size))
	default:
		start := req.Points[0]
		if req.Name == "hold_drag" && (start.X < HoldEdge || start.X >= size.X-HoldEdge) {
			return nil, 0, fmt.Errorf("hold_drag must start at least %d px from the left and right edges", HoldEdge)
		}
		movingLift := req.Name == "flick" || req.Name == "slow_drag"
		fallPct := 10
		if req.Name == "hold_drag" {
			fallPct = 0
		}
		steps = s.sequence(size, seqOptions{
			wander:     req.Name == "hold_drag",
			fallPct:    fallPct,
			movingLift: movingLift,
		}, s.stroke(req, size))
	}

	waitMS := 0
	for _, step := range steps {
		waitMS += step.MS
	}
	return steps, waitMS, nil
}

type seqOptions struct {
	wander     bool
	fallPct    int
	movingLift bool
}

// The player groups adjacent contacts into one frame, delimited by sleep or up.
// Every gesture sleeps briefly before lifting so the final move and up land on
// distinct frame timestamps; multi-finger lifts are staggered slightly.
func (s sampler) sequence(size Point, opt seqOptions, paths ...[]samplePoint) []Step {
	count := len(paths[0])
	fingers := make([][]Contact, len(paths))
	for id, path := range paths {
		fingers[id] = s.contacts(path, size, opt)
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
	preLift := s.draw(9, 16)
	if opt.movingLift {
		preLift = s.draw(5, 9)
	}
	steps = append(steps, Step{Action: "sleep", MS: preLift})
	for id := range fingers {
		if id > 0 {
			steps = append(steps, Step{Action: "sleep", MS: s.draw(6, 20)})
		}
		steps = append(steps, Step{Action: "up", ID: id})
	}
	return steps
}

func wrapOrientation(deg int) int {
	for deg > 90 {
		deg -= 180
	}
	for deg < -90 {
		deg += 180
	}
	return deg
}

// Contact axes are calibrated to the measured DNY-NX9 human baseline:
// elliptical major/minor ratio, natural lower edge pressure, bell+fall curves,
// and full [-90, 90] orientation wrapping.
func (s sampler) contacts(path []samplePoint, size Point, opt seqOptions) []Contact {
	hold := s.draw(280, 740)
	down := s.draw(70, min(240, hold-60))
	up := s.draw(65, min(220, hold-60))
	rise := s.draw(35, 105)
	fallMode := opt.fallPct > 0 && s.IntN(100) < opt.fallPct

	major := s.draw(190, 248)
	ecc := s.draw(18, 50) // 2.25–6.25 px elliptical flattening
	minor := major - ecc
	shrink := s.draw(14, 34) // keeps sizeSpan around 22–44
	facing := s.draw(-90, 90)
	oriDrift := s.draw(-25, 25)
	if len(path) >= 12 {
		oriDrift = s.draw(-45, 45)
	}

	climb, noise, change, at := 0, 36, 0, len(path)
	if opt.wander {
		climb, noise = s.draw(-30, 80), 14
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
		frac := 0.0
		if last > 0 {
			frac = float64(i) / float64(last)
		}
		ori := wrapOrientation(facing + round(float64(oriDrift)*frac) + s.draw(-10, 10))
		curMajor := major
		curMinor := minor
		// Subtle contact-area fluctuation on longer strokes.
		if i > 0 && i < last && len(path) >= 12 && i%8 == 0 {
			step := []int{-10, 0, 10}[s.IntN(3)]
			curMajor = max(150, min(260, curMajor+step))
			curMinor = max(120, min(curMajor-14, curMinor+step))
		}
		c := Contact{
			Point:       pt,
			SubX:        subX,
			SubY:        subY,
			Major:       curMajor,
			Minor:       curMinor,
			Orientation: ori,
		}
		if fallMode {
			// Finger lands near peak pressure and releases smoothly (matches ~21% human fall curves).
			switch {
			case i == 0:
				c.Pressure = hold + s.draw(0, 45)
				c.Major = max(140, curMajor-shrink/2)
				c.Minor = max(110, min(c.Major-14, curMinor-shrink/2))
			case i == last:
				c.Pressure = min(up, max(60, contacts[i-1].Pressure-s.draw(40, 160)))
			default:
				p := hold - round(float64(hold-up)*frac*0.55) + s.draw(-noise/2, noise/2)
				c.Pressure = max(up+20, min(contacts[0].Pressure, p))
			}
		} else {
			switch {
			case i == 0:
				c.Pressure = down
				c.Major = max(140, curMajor-shrink)
				c.Minor = max(110, min(c.Major-14, curMinor-shrink))
			case i == last:
				c.Pressure = up
				if up >= contacts[i-1].Pressure {
					c.Pressure = max(60, min(down, contacts[i-1].Pressure-s.draw(30, 120)))
				}
			case age < rise:
				c.Pressure = down + (hold-down)*age/rise
				if c.Pressure <= down {
					c.Pressure = down + s.draw(20, 60)
				}
			default:
				c.Pressure = max(down+20, hold+climb*i/last+s.draw(-noise, noise))
			}
		}
		if i >= at {
			c.Major = max(140, c.Major+change)
			c.Minor = max(110, min(c.Major-14, c.Minor))
		}
		contacts[i] = c
	}
	return contacts
}
