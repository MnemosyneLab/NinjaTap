package gesture

import (
	"math"
	"math/rand/v2"
)

type sampler struct{ *rand.Rand }

func (s sampler) draw(lo, hi int) int            { return lo + s.IntN(hi-lo+1) }
func (s sampler) uniform(lo, hi float64) float64 { return lo + (hi-lo)*s.Float64() }
func (s sampler) sign() float64                  { return float64(2*s.IntN(2) - 1) }
func round(f float64) int                        { return int(math.RoundToEven(f)) }
func rounded(x, y float64) Point                 { return Point{round(x), round(y)} }

func (s sampler) frames(ms, jitter, minimum int) int {
	drawn := ms + s.draw(-jitter, jitter)
	return max(minimum, round(float64(drawn)/frameMS))
}

// pace inverts the time axis of a cubic Bézier to sample at equal time
// intervals. The two handles have increasing x in (0,1), so dx is positive.
func pace(x1, y1, x2, y2 float64) func(float64) float64 {
	at := func(t, a, b float64) float64 {
		u := 1 - t
		return 3*u*u*t*a + 3*u*t*t*b + t*t*t
	}
	return func(elapsed float64) float64 {
		t := elapsed
		for range 8 {
			u := 1 - t
			dx := 3*u*u*x1 + 6*u*t*(x2-x1) + 3*t*t*(1-x2)
			t = min(1, max(0, t-(at(t, x1, x2)-elapsed)/dx))
		}
		return at(t, y1, y2)
	}
}

func (s sampler) brake() func(float64) float64 {
	return pace(s.uniform(.18, .38), s.uniform(0, .12), s.uniform(.55, .78), s.uniform(.88, 1))
}

// A quadratic arc bows to one side of its chord. offset is the distance
// between the control point and the midpoint of the chord.
type arc func(float64) (x, y float64)

func bow(start Point, dx, dy, offset float64) arc {
	scale := offset / max(1, math.Hypot(dx, dy))
	return func(t float64) (float64, float64) {
		k := 2 * (1 - t) * t * scale
		return float64(start.X) + t*dx - k*dy, float64(start.Y) + t*dy + k*dx
	}
}

func (s sampler) drift(start Point, distance, offset float64) arc {
	sin, cos := math.Sincos(s.Float64() * 2 * math.Pi)
	return bow(start, distance*cos, distance*sin, offset)
}

func repeat(path []Point, p Point, n int) []Point {
	for range n {
		path = append(path, p)
	}
	return path
}

func (s sampler) hold(start Point, ms int) []Point {
	n := s.frames(ms, max(40, round(.08*float64(ms))), 2)
	curve := s.drift(start, s.uniform(2, 4), s.uniform(.5, 2))
	path := make([]Point, n+1)
	for i := range path {
		path[i] = rounded(curve(float64(i) / float64(n)))
	}
	return path
}

func (s sampler) stroke(req Request) []Point {
	start, end := req.Points[0], req.Points[1]
	path := []Point{start}
	if req.Name == "hold_drag" {
		path = s.hold(start, req.MS)
		start = path[len(path)-1]
	}
	dx, dy := float64(end.X-start.X), float64(end.Y-start.Y)
	length := max(1, math.Hypot(dx, dy))
	minBow, maxBow := 8, 40
	var count, settle int
	var progress func(float64) float64

	switch req.Name {
	case "drag":
		count = s.frames(800, 8*frameMS, 8)
		settle = s.frames(500, 6*frameMS, 8)
		progress = s.brake()
	case "hold_drag":
		travel := round(min(1600, max(280, length/.55)))
		count = s.frames(travel, 50, 8)
		settle = s.frames(100, 30, 2)
		progress = s.brake()
		maxBow = 16
	case "slow_drag":
		// Leave the final sample moving at roughly 80–150 px/s by
		// blending a linear term with an ease-out curve.
		lastPX := s.uniform(80, 150) * frameMS / 1000
		count = min(130, max(12, round(s.uniform(.14, .28)*length/lastPX)))
		slope := min(.85, max(.05, lastPX*float64(count)/length))
		power := s.uniform(1.8, 2.6)
		progress = func(t float64) float64 {
			return (1-slope)*(1-math.Pow(1-t, power)) + slope*t
		}
	case "flick":
		count = s.frames(250, 30, 10)
		power, coast := s.uniform(2.7, 3.3), s.uniform(.02, .045)
		progress = func(t float64) float64 { return (1-coast)*math.Pow(t, power) + coast*t }
		minBow, maxBow = 4, 16
	}
	// For very short strokes the usual bow could exceed the drag distance.
	offset := min(float64(s.draw(minBow, maxBow)), length/4)
	curve := bow(start, dx, dy, offset*s.sign())
	for i := 1; i < count; i++ {
		point := rounded(curve(progress(float64(i) / float64(count))))
		if req.Name == "slow_drag" && point == end {
			// Even a one-pixel drag should move into the final sample.
			point = path[len(path)-1]
		}
		path = append(path, point)
	}
	return repeat(path, end, settle+1)
}

// pinch keeps both fingers in the same frame. Reject out-of-bounds arcs
// instead of clipping a finger and silently changing the requested gap.
func (s sampler) pinch(center Point, from, to int, size Point) ([]Point, []Point) {
	n := 36 + s.draw(-8, 8)
	left, right := make([]Point, n+1), make([]Point, n+1)
	progress := pace(s.uniform(.2, .45), s.uniform(0, .08), s.uniform(.55, .85), s.uniform(.62, .88))
	for attempt := 0; attempt <= 8; attempt++ {
		angle := s.Float64() * 2 * math.Pi
		spin := s.uniform(-14, 14) * math.Pi / 180
		curve := s.drift(center, s.uniform(15, 60), s.uniform(8, 30))
		lbow, rbow := s.uniform(4, 24)*s.sign(), s.uniform(4, 24)*s.sign()
		if attempt == 8 {
			// Near an edge, random angles can all miss even when the
			// gesture fits. Use the longest centered chord as a fallback.
			x := min(center.X, size.X-1-center.X)
			y := min(center.Y, size.Y-1-center.Y)
			angle = math.Atan2(float64(y), float64(x))
			spin, lbow, rbow = 0, 0, 0
			curve = bow(center, 0, 0, 0)
		}
		for i := range left {
			t := progress(float64(i) / float64(n))
			cx, cy := curve(t)
			sin, cos := math.Sincos(angle + spin*t)
			half := (float64(from) + float64(to-from)*t) / 2
			hump := math.Sin(math.Pi * t)
			a := rounded(cx-cos*half-sin*lbow*hump, cy-sin*half+cos*lbow*hump)
			b := rounded(cx+cos*half-sin*rbow*hump, cy+sin*half+cos*rbow*hump)
			if a == b {
				// A one-pixel gap can round both contacts to the center.
				if math.Abs(cos) >= math.Abs(sin) {
					b.X += round(cos)
				} else {
					b.Y += round(sin)
				}
			}
			if !a.inside(size) || !b.inside(size) {
				break
			}
			left[i], right[i] = a, b
			if i == n {
				return left, right
			}
		}
	}
	return nil, nil
}
