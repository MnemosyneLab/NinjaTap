package vision

import (
	"bytes"
	"errors"
	"image"
	"image/png"

	"golang.org/x/image/draw"
)

// Preview maps output PNG pixels back to original screen coordinates.
type Preview struct {
	Region Region `json:"region"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

func Layout(region *Region, width, w, h int) (*Preview, error) {
	area, err := region.Bounds(w, h)
	if err != nil {
		return nil, err
	}
	if width < 0 || width > area.Dx() {
		return nil, errors.New("preview width exceeds the region or is negative")
	}
	if width == 0 {
		width = area.Dx()
	}
	return &Preview{FromRect(area), width, max(1, (width*area.Dy()+area.Dx()/2)/area.Dx())}, nil
}

func (p Preview) Render(src image.Image) ([]byte, error) {
	bounds := image.Rect(0, 0, p.Width, p.Height)
	dst := image.NewRGBA(bounds)
	draw.ApproxBiLinear.Scale(dst, bounds, src, p.Region.Rect(), draw.Src, nil)
	var out bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&out, dst); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
