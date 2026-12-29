package riyue

import (
	"reflect"
	"strings"
	"testing"

	"github.com/MnemosyneLab/NinjaTap/host/internal/gesture"
)

func TestSequence(t *testing.T) {
	for _, keys := range []string{"a", "ooo ,", strings.Repeat("a", gesture.MaxTaps)} {
		steps, wait, err := Sequence(keys)
		if err != nil || len(steps) != 4*len(keys)-1 {
			t.Fatal(keys, len(steps), err)
		}
		again, againWait, err := Sequence(keys)
		if err != nil || wait != againWait || !reflect.DeepEqual(steps, again) {
			t.Fatalf("unstable sequence for %q", keys)
		}
		points, _ := Points(keys)
		elapsed := 0
		for i, pt := range points {
			down, hold, up := steps[4*i], steps[4*i+1], steps[4*i+2]
			if down.Action != "down" || down.Contact == nil || down.Point != pt || down.SubX != 0 || down.SubY != 0 || down.ID != 0 || up.Action != "up" || up.ID != 0 || up.Contact != nil {
				t.Fatal(i, down, up)
			}
			if hold.Action != "sleep" || hold.MS <= 0 || hold.MS != steps[1].MS {
				t.Fatal(hold)
			}
			elapsed += hold.MS
			if i > 0 {
				gap := steps[4*i-1]
				if gap.Action != "sleep" || gap.MS <= 0 || gap.MS != steps[3].MS {
					t.Fatal(gap)
				}
				elapsed += gap.MS
			}
		}
		if wait != elapsed {
			t.Fatal(wait, elapsed)
		}
	}
	for _, keys := range []string{"", "oo1", strings.Repeat("o", gesture.MaxTaps+1)} {
		if steps, wait, err := Sequence(keys); err == nil || wait != 0 || steps != nil {
			t.Fatal(keys, err)
		}
	}
}
