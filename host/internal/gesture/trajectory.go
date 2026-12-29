package gesture

import (
	"math"
	"math/rand/v2"
)

type sampler struct{ *rand.Rand }

// samplePoint holds coordinates in 1/8-pixel raw units and the delay (ms)
// before emitting this sample (0 for the initial down frame).
type samplePoint struct {
	rx, ry int
	waitMS int
}

func (s sampler) draw(lo, hi int) int            { return lo + s.IntN(hi-lo+1) }
func (s sampler) uniform(lo, hi float64) float64 { return lo + (hi-lo)*s.Float64() }
func (s sampler) sign() float64                  { return float64(2*s.IntN(2) - 1) }
func round(f float64) int                        { return int(math.RoundToEven(f)) }
func (s sampler) activeWait() int                { return s.draw(6, 9) }
func (s sampler) tapWait() int                   { return s.draw(11, 18) }
func (s sampler) holdWait() int                  { return s.draw(16, 32) }

func toRaw(x, y float64) (int, int) {
	return round(x * SubpixelScale), round(y * SubpixelScale)
}

func clampRaw(rx, ry int, size Point) (int, int) {
	maxX := size.X*SubpixelScale - 1
	maxY := size.Y*SubpixelScale - 1
	return min(maxX, max(0, rx)), min(maxY, max(0, ry))
}

func splitRaw(rx, ry int, size Point) (Point, int, int) {
	rx, ry = clampRaw(rx, ry, size)
	return Point{X: rx / SubpixelScale, Y: ry / SubpixelScale}, rx % SubpixelScale, ry % SubpixelScale
}

func (s sampler) activeFrames(ms, jitter, minimum int) int {
	drawn := ms + s.draw(-jitter, jitter)
	return max(minimum, round(float64(drawn)/activeStepMS))
}

func (s sampler) tapFrames(ms, jitter, minimum int) int {
	drawn := ms + s.draw(-jitter, jitter)
	return max(minimum, round(float64(drawn)/tapStepMS))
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

func (s sampler) exactTap(p Point) []samplePoint {
	n := s.tapFrames(68, 22, 3) + 1
	rx, ry := p.X*SubpixelScale, p.Y*SubpixelScale
	path := make([]samplePoint, n)
	path[0] = samplePoint{rx: rx, ry: ry}
	for i := 1; i < n; i++ {
		path[i] = samplePoint{rx: rx, ry: ry, waitMS: s.tapWait()}
	}
	return path
}

// tapPath matches the measured DNY-NX9 human tap baseline: 1/8-px subpixel
// landing coordinates with ~85% static contacts (pathPx = 0) and ~15% gentle
// unidirectional micro-slip (1–3 px) rather than random zig-zag jitter.
func (s sampler) tapPath(p Point, size Point) []samplePoint {
	n := s.tapFrames(72, 24, 3) + 1
	rx0, ry0 := clampRaw(p.X*SubpixelScale+s.draw(1, SubpixelScale-1), p.Y*SubpixelScale+s.draw(1, SubpixelScale-1), size)
	path := make([]samplePoint, n)
	path[0] = samplePoint{rx: rx0, ry: ry0}
	slip := s.IntN(100) < 15
	var slipX, slipY float64
	if slip {
		ang := s.Float64() * 2 * math.Pi
		dist := s.uniform(8, 22) // 1.0–2.75 px in raw units
		slipX = dist * math.Cos(ang)
		slipY = dist * math.Sin(ang)
	}
	for i := 1; i < n; i++ {
		rx, ry := rx0, ry0
		if slip {
			t := float64(i) / float64(n-1)
			rx, ry = clampRaw(rx0+round(slipX*t), ry0+round(slipY*t), size)
		}
		path[i] = samplePoint{rx: rx, ry: ry, waitMS: s.tapWait()}
	}
	return path
}

// hold matches DNY-NX9's measured human hold profile (~14–30 ms sparse reporting
// while stationary, with ~120–140 Hz landing).
func (s sampler) hold(start Point, ms int, size Point) []samplePoint {
	jitter := max(25, round(.08*float64(ms)))
	target := max(35, ms+s.draw(-jitter, jitter))
	if target > ms+800 {
		target = ms + 800
	}
	curve := s.drift(start, s.uniform(2, 4.5), s.uniform(.5, 2))
	waits := []int{0}
	elapsed := 0
	// Two active landing frames while finger settles.
	for step := 0; step < 2 && elapsed+10 < target; step++ {
		w := s.activeWait()
		waits = append(waits, w)
		elapsed += w
	}
	// Stationary hold reporting (~16–32 ms, slightly sparser on multi-second holds
	// to keep 10 s holds compact well inside the 256 KiB HTTP body limit).
	maxStep := 32
	if ms > 3000 {
		maxStep = 50
	}
	for elapsed < target {
		rem := target - elapsed
		var w int
		if rem <= 22 {
			w = max(8, rem)
		} else {
			w = min(rem-8, s.draw(16, maxStep))
		}
		waits = append(waits, w)
		elapsed += w
	}
	if len(waits) < 3 {
		waits = append(waits, s.activeWait())
	}
	subX := float64(s.draw(1, SubpixelScale-1)) / SubpixelScale
	subY := float64(s.draw(1, SubpixelScale-1)) / SubpixelScale
	path := make([]samplePoint, len(waits))
	cum := 0
	for i, w := range waits {
		cum += w
		t := 0.0
		if elapsed > 0 {
			t = min(1.0, float64(cum)/float64(elapsed))
		}
		x, y := curve(t)
		if i > 0 {
			x += subX
			y += subY
		}
		rx, ry := toRaw(x, y)
		rx, ry = clampRaw(rx, ry, size)
		if i == 0 {
			rx, ry = start.X*SubpixelScale, start.Y*SubpixelScale
		}
		path[i] = samplePoint{rx: rx, ry: ry, waitMS: w}
	}
	return path
}

func (s sampler) backSwipe(size Point) []samplePoint {
	fromLeft := s.IntN(2) == 0
	y0 := s.draw(size.Y*42/100, size.Y*72/100)
	y1 := min(size.Y-80, max(80, y0+s.draw(-45, 45)))
	span := s.draw(250, min(390, size.X/2))
	var start, end Point
	if fromLeft {
		start = Point{X: s.draw(1, 5), Y: y0}
		end = Point{X: min(size.X-1, start.X+span), Y: y1}
	} else {
		start = Point{X: size.X - 1 - s.draw(1, 5), Y: y0}
		end = Point{X: max(0, start.X-span), Y: y1}
	}
	return s.edgeSwipe(start, end, size, 165, 30)
}

func (s sampler) homeSwipe(size Point) []samplePoint {
	x0 := s.draw(size.X*38/100, size.X*62/100)
	x1 := min(size.X-80, max(80, x0+s.draw(-45, 45)))
	start := Point{X: x0, Y: size.Y - 1 - s.draw(1, 4)}
	lift := s.draw(460, min(680, size.Y*45/100))
	end := Point{X: x1, Y: max(0, start.Y-lift)}
	return s.edgeSwipe(start, end, size, 155, 25)
}

func (s sampler) edgeSwipe(start, end Point, size Point, ms, jitter int) []samplePoint {
	dx, dy := float64(end.X-start.X), float64(end.Y-start.Y)
	length := max(1, math.Hypot(dx, dy))
	count := s.activeFrames(ms, jitter, 14)
	offset := min(float64(s.draw(6, 22)), length/5)
	curve := bow(start, dx, dy, offset*s.sign())
	power := s.uniform(1.6, 2.4)
	coast := s.uniform(.18, .35)
	progress := func(t float64) float64 { return (1-coast)*math.Pow(t, power) + coast*t }

	path := make([]samplePoint, 0, count+1)
	rx0, ry0 := clampRaw(start.X*SubpixelScale+s.draw(0, SubpixelScale-1), start.Y*SubpixelScale+s.draw(0, SubpixelScale-1), size)
	path = append(path, samplePoint{rx: rx0, ry: ry0})
	for i := 1; i <= count; i++ {
		fx, fy := curve(progress(float64(i) / float64(count)))
		rx, ry := toRaw(fx, fy)
		rx, ry = clampRaw(rx, ry, size)
		path = append(path, samplePoint{rx: rx, ry: ry, waitMS: s.activeWait()})
	}
	return path
}

func (s sampler) stroke(req Request, size Point) []samplePoint {
	start, end := req.Points[0], req.Points[1]
	var path []samplePoint
	if req.Name == "hold_drag" {
		path = s.hold(start, req.MS, size)
		endHoldPt, _, _ := splitRaw(path[len(path)-1].rx, path[len(path)-1].ry, size)
		start = endHoldPt
	} else {
		path = []samplePoint{{rx: start.X * SubpixelScale, ry: start.Y * SubpixelScale}}
	}
	dx, dy := float64(end.X-start.X), float64(end.Y-start.Y)
	length := max(1, math.Hypot(dx, dy))
	minBow, maxBow := 8, 40
	var count, settleMS int
	var progress func(float64) float64

	switch req.Name {
	case "drag":
		count = s.activeFrames(760, 120, 18)
		settleMS = 460 + s.draw(-90, 90)
		progress = s.brake()
	case "hold_drag":
		travel := round(min(1500, max(280, length/.55)))
		count = s.activeFrames(travel, 60, 18)
		settleMS = 100 + s.draw(-30, 30)
		progress = s.brake()
		maxBow = 16
	case "slow_drag":
		// Leave the final sample moving at roughly 80–150 px/s by
		// blending a linear term with an ease-out curve.
		lastPX := s.uniform(80, 150) * activeStepMS / 1000
		count = min(240, max(16, round(s.uniform(.14, .28)*length/lastPX)))
		slope := min(.85, max(.05, lastPX*float64(count)/length))
		power := s.uniform(1.8, 2.6)
		progress = func(t float64) float64 {
			return (1-slope)*(1-math.Pow(1-t, power)) + slope*t
		}
	case "flick":
		count = s.activeFrames(175, 45, 14)
		power, coast := s.uniform(2.3, 3.0), s.uniform(.05, .12)
		progress = func(t float64) float64 { return (1-coast)*math.Pow(t, power) + coast*t }
		minBow, maxBow = 4, 18
	}
	// For very short strokes the usual bow could exceed the drag distance.
	offset := min(float64(s.draw(minBow, maxBow)), length/4)
	if length < 2 {
		offset = 0
	}
	curve := bow(start, dx, dy, offset*s.sign())
	endRX, endRY := end.X*SubpixelScale, end.Y*SubpixelScale
	for i := 1; i < count; i++ {
		fx, fy := curve(progress(float64(i) / float64(count)))
		rx, ry := toRaw(fx, fy)
		rx, ry = clampRaw(rx, ry, size)
		pt, _, _ := splitRaw(rx, ry, size)
		if req.Name == "slow_drag" && (pt == end || (length < 2 && pt != start)) {
			// Even a one-pixel drag should move into the final sample without straying.
			rx, ry = path[len(path)-1].rx, path[len(path)-1].ry
		}
		path = append(path, samplePoint{rx: rx, ry: ry, waitMS: s.activeWait()})
	}
	// Arrive at the target endpoint.
	path = append(path, samplePoint{rx: endRX, ry: endRY, waitMS: s.activeWait()})
	// Sparse settle frames when drag/hold_drag pauses before lifting.
	elapsed := 0
	for elapsed < settleMS {
		rem := settleMS - elapsed
		w := s.holdWait()
		if rem <= 24 {
			w = max(10, rem)
		} else if w > rem {
			w = rem
		}
		rx, ry := endRX, endRY
		if elapsed+w < settleMS {
			rx, ry = clampRaw(endRX+s.draw(0, 2), endRY+s.draw(0, 2), size)
			pt, _, _ := splitRaw(rx, ry, size)
			if pt != end {
				rx, ry = endRX, endRY
			}
		}
		path = append(path, samplePoint{rx: rx, ry: ry, waitMS: w})
		elapsed += w
	}
	return path
}

// pinch keeps both fingers in the same frame at ~133 Hz active cadence.
// Reject out-of-bounds arcs instead of clipping a finger and silently changing the requested gap.
func (s sampler) pinch(center Point, from, to int, size Point) ([]samplePoint, []samplePoint) {
	n := s.activeFrames(520, 110, 28)
	left, right := make([]samplePoint, n+1), make([]samplePoint, n+1)
	progress := pace(s.uniform(.2, .45), s.uniform(0, .08), s.uniform(.55, .85), s.uniform(.62, .88))
	for attempt := 0; attempt <= 8; attempt++ {
		angle := s.Float64() * 2 * math.Pi
		spin := s.uniform(-14, 14) * math.Pi / 180
		curve := s.drift(center, s.uniform(15, 60), s.uniform(8, 30))
		lbow, rbow := s.uniform(4, 24)*s.sign(), s.uniform(4, 24)*s.sign()
		if attempt == 8 {
			x := min(center.X, size.X-1-center.X)
			y := min(center.Y, size.Y-1-center.Y)
			angle = math.Atan2(float64(y), float64(x))
			spin, lbow, rbow = 0, 0, 0
			curve = bow(center, 0, 0, 0)
		}
		waits := make([]int, n+1)
		for i := 1; i <= n; i++ {
			waits[i] = s.activeWait()
		}
		for i := range left {
			t := progress(float64(i) / float64(n))
			cx, cy := curve(t)
			sin, cos := math.Sincos(angle + spin*t)
			half := (float64(from) + float64(to-from)*t) / 2
			hump := math.Sin(math.Pi * t)
			ax, ay := cx-cos*half-sin*lbow*hump, cy-sin*half+cos*lbow*hump
			bx, by := cx+cos*half-sin*rbow*hump, cy+sin*half+cos*rbow*hump
			arx, ary := toRaw(ax, ay)
			brx, bry := toRaw(bx, by)
			maxX, maxY := size.X*SubpixelScale-1, size.Y*SubpixelScale-1
			if arx < 0 || arx > maxX || ary < 0 || ary > maxY || brx < 0 || brx > maxX || bry < 0 || bry > maxY {
				break
			}
			ap, _, _ := splitRaw(arx, ary, size)
			bp, _, _ := splitRaw(brx, bry, size)
			if ap == bp {
				if math.Abs(cos) >= math.Abs(sin) {
					step := SubpixelScale
					if cos < 0 {
						step = -SubpixelScale
					}
					brx += step
				} else {
					step := SubpixelScale
					if sin < 0 {
						step = -SubpixelScale
					}
					bry += step
				}
				if brx < 0 || brx > maxX || bry < 0 || bry > maxY {
					break
				}
			}
			left[i] = samplePoint{rx: arx, ry: ary, waitMS: waits[i]}
			right[i] = samplePoint{rx: brx, ry: bry, waitMS: waits[i]}
			if i == n {
				return left, right
			}
		}
	}
	return nil, nil
}
