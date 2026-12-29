package vision

import "image"

// ScrollResult describes vertical motion in original screenshot pixels. DeltaY
// is negative for content that moved up. Overlap is the retained fraction of
// the moving area. Unchanged does not imply the list has reached its end.
type ScrollResult struct {
	State     string  `json:"state"`
	DeltaY    int     `json:"delta_y"`
	Overlap   float64 `json:"overlap"`
	NewRegion *Region `json:"new_region,omitempty"`
}

// EstimateScroll measures how far old content moved in the new frame. Passing
// the scrollable viewport as area gives the most precise new-content bounds.
func EstimateScroll(before, after image.Image, area image.Rectangle) ScrollResult {
	uncertain := ScrollResult{State: "uncertain"}
	if !comparableFrames(before, after, area) {
		return uncertain
	}
	a, b := pixels(before), pixels(after)
	minHeight := max(12, area.Dy()/3)
	old, current := sampleRows(a, area), sampleRows(b, area)
	// Exclude stationary toolbars. Compare the entire width here: the sampled
	// columns used to estimate motion could miss a narrow piece of new text.
	same := func(i int) bool {
		y := area.Min.Y + i
		return old[i] == current[i] && !differs(a, b, image.Rect(area.Min.X, y, area.Max.X, y+1), 1)
	}
	start, end := 0, area.Dy()
	for start < end && same(start) {
		start++
	}
	if start == end {
		return ScrollResult{State: "unchanged", Overlap: 1}
	}
	for same(end - 1) {
		end--
	}
	h := end - start
	if h < minHeight || area.Dx() < 8 {
		return uncertain
	}
	old, current = old[start:end], current[start:end]
	dy := scrollOffset(old, current)
	if dy == 0 {
		return uncertain
	}
	if dy < 0 {
		start = end + dy
	} else {
		end = start + dy
	}
	region := FromRect(image.Rect(area.Min.X, area.Min.Y+start, area.Max.X, area.Min.Y+end))
	return ScrollResult{
		State:     "moved",
		DeltaY:    dy,
		Overlap:   float64(h-abs(dy)) / float64(h),
		NewRegion: &region,
	}
}

// Sample every row to keep single-pixel accuracy. Independent strips allow a
// time label, scrollbar, or newly loaded thumbnail to change in another strip.
type scrollStrip [8]uint32
type scrollRow [8]scrollStrip

func sampleRows(p reader, area image.Rectangle) []scrollRow {
	const width = len(scrollStrip{})
	const samples = len(scrollRow{}) * width
	rows := make([]scrollRow, area.Dy())
	for y := range rows {
		for i := range samples {
			x := area.Min.X + (2*i+1)*area.Dx()/(2*samples)
			c := p.at(x, area.Min.Y+y)
			rows[y][i/width][i%width] = uint32(c.R>>8)<<24 | uint32(c.G>>8)<<16 | uint32(c.B>>8)<<8 | uint32(c.A>>8)
		}
	}
	return rows
}

// Vote for offsets using distinctive three-row strips. Indexing by strip
// rather than trying every possible pair of rows keeps the work linear.
func scrollOffset(old, current []scrollRow) int {
	type strip [3]scrollStrip
	type support struct{ count, first, last int }
	h := len(old)
	votes := make([]support, 2*h)
	index := make(map[strip]int, h)
	for x := range old[0] {
		clear(index)
		for y := 1; y < h-1; y++ {
			key := strip{old[y-1][x], old[y][x], old[y+1][x]}
			if _, found := index[key]; found {
				index[key] = 0 // repeated text, divider, or empty background
			} else {
				index[key] = y
			}
		}
		for y := 1; y < h-1; y++ {
			was := index[strip{current[y-1][x], current[y][x], current[y+1][x]}]
			if was == 0 || was == y {
				continue
			}
			v := &votes[h+y-was]
			if v.count == 0 || y < v.first {
				v.first = y
			}
			v.last = max(v.last, y)
			v.count++
		}
	}
	best, second := h, h
	for i, v := range votes {
		if v.count > votes[best].count {
			second, best = best, i
		} else if v.count > votes[second].count {
			second = i
		}
	}
	evaluate := func(i int) (shifted, original int, ok bool) {
		dy, v := i-h, votes[i]
		overlap := h - abs(dy)
		if v.count < 6 || overlap < max(8, h/6) || v.last-v.first < overlap/4 {
			return 0, 0, false
		}
		return alignment(old, current, dy)
	}
	bestErr, bestOrig, bestOK := evaluate(best)
	if votes[best].count <= 2*votes[second].count || !bestOK {
		return 0
	}
	// A periodic pattern can match equally well in both directions even
	// when one candidate has more votes simply due to greater overlap.
	// Only let a secondary candidate veto best when it also aligns cleanly
	// rather than scraping under the threshold via uniform list grids.
	if secErr, secOrig, secOK := evaluate(second); secOK {
		periodic := secErr*10 < secOrig
		comparable := int64(secErr)*int64(bestOrig) <= 4*int64(bestErr)*int64(secOrig)
		if periodic || comparable {
			return 0
		}
	}
	return best - h
}

// The proposed translation must remove at least half of the visual changes
// over the overlap. Count mismatches, not matching background pixels.
func alignment(old, current []scrollRow, dy int) (shifted, original int, ok bool) {
	start, end := max(0, -dy), len(old)-max(0, dy)
	for x := range old[0] {
		errors := 0
		for y := start; y < end; y++ {
			for i, c := range old[y][x] {
				j := y + dy
				sameSrc, sameDst := c == current[y][x][i], old[j][x][i] == current[j][x][i]
				if sameSrc && sameDst {
					continue // stationary sidebar or floating control
				}
				if !sameSrc {
					original++
				}
				if !sameDst {
					original++
				}
				if c != current[j][x][i] {
					errors++
				}
			}
		}
		// A whole strip of conflicting content (e.g. unrelated avatars
		// alongside repeated labels) invalidates the proposed match.
		if errors*3 > (end-start)*len(old[0][x]) {
			return 0, 0, false
		}
		shifted += errors
	}
	return shifted, original, shifted*4 < original
}
