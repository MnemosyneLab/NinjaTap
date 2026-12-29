package riyue

import (
	"crypto/sha256"
	"fmt"
	"image"
	"strings"

	"github.com/MnemosyneLab/NinjaTap/host/internal/gesture"
)

// Ready matches the calibrated dark Fcitx5 layout, including lowercase
// labels, Rime (日) spacebar and empty middle of the candidate strip.
// Hash the binary foreground mask, excluding the app-specific action key.
func Ready(img image.Image) bool {
	if img.Bounds() != image.Rect(0, 0, gesture.Width, gesture.Height) {
		return false
	}
	mask := make([]byte, 0, 1000000)
	for _, rect := range []image.Rectangle{
		image.Rect(130, 1620, 1120, 1750),
		image.Rect(0, 1760, 1264, 2350),
		image.Rect(490, 2400, 890, 2550),
	} {
		for y := rect.Min.Y; y < rect.Max.Y; y++ {
			for x := rect.Min.X; x < rect.Max.X; x++ {
				_, g, _, _ := img.At(x, y).RGBA()
				mask = append(mask, byte(g>>15))
			}
		}
	}
	return fmt.Sprintf("%x", sha256.Sum256(mask)) == "40c4ccb9bb63c5c3463802cbfbe28ba243cc7f1127736ceeb62320453cf9d79e"
}

func Points(keys string) ([]gesture.Point, error) {
	if len(keys) == 0 || len(keys) > gesture.MaxTaps {
		return nil, fmt.Errorf("need %d keys, use write_clipboard or verify separate batches of 1–%d keys", len(keys), gesture.MaxTaps)
	}
	var points []gesture.Point
	for _, k := range keys {
		x, y := 0, 2470
		switch k {
		case ' ':
			x = 695
		case ',':
			x = 253
		case '.':
			x = 1011
		default:
			for i, row := range []string{"qwertyuiop", "asdfghjkl", "zxcvbnm"} {
				if j := strings.IndexRune(row, k); j >= 0 {
					x = (11 - len(row) + 2*j) * gesture.Width / 20
					y = 1840 + i*205
					break
				}
			}
		}
		if x == 0 {
			return nil, fmt.Errorf("unsupported key %U", k)
		}
		points = append(points, gesture.Point{X: x, Y: y})
	}
	return points, nil
}
