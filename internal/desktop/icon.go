package desktop

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
)

// IconSizes are the sizes of the installed icon files, in pixels.
var IconSizes = [...]int{32, 48, 64, 128, 256}

var (
	background = color.NRGBA{R: 0x1e, G: 0x1e, B: 0x2e, A: 0xff}
	mark       = color.NRGBA{R: 0xcb, G: 0xa6, B: 0xf7, A: 0xff}
	// the ">_" of the Android icon, as line segments in a 72-unit square
	strokes = [...][4]float64{{16, 21, 31, 36}, {31, 36, 16, 51}, {39, 51, 57, 51}}
)

// IconPNG is the app icon, size x size pixels, as a PNG file.
func IconPNG(size int) ([]byte, error) {
	if size < 16 || size > 1024 {
		return nil, fmt.Errorf("icon size %d is not within 16 and 1024", size)
	}
	u := float64(size) / 72 // pixels per unit
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for py := range size {
		for px := range size {
			x, y := (float64(px)+0.5)/u, (float64(py)+0.5)/u
			d := math.Inf(1)
			for _, s := range strokes {
				d = min(d, segmentDistance(x, y, s))
			}
			cover := clamp(0.5 + (3.5-d)*u) // half the stroke's width of 7

			// signed distance to the square with corners of radius 16
			qx, qy := math.Abs(x-36)-20, math.Abs(y-36)-20
			edge := math.Hypot(max(qx, 0), max(qy, 0)) + min(max(qx, qy), 0) - 16

			mix := func(from, to uint8) uint8 {
				return uint8(math.Round(float64(from) + (float64(to)-float64(from))*cover))
			}
			img.SetNRGBA(px, py, color.NRGBA{
				R: mix(background.R, mark.R),
				G: mix(background.G, mark.G),
				B: mix(background.B, mark.B),
				A: uint8(math.Round(255 * clamp(0.5-edge*u))),
			})
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// segmentDistance is how far (x, y) is from the segment x1, y1, x2, y2.
func segmentDistance(x, y float64, s [4]float64) float64 {
	dx, dy := s[2]-s[0], s[3]-s[1]
	t := clamp(((x-s[0])*dx + (y-s[1])*dy) / (dx*dx + dy*dy))
	return math.Hypot(x-s[0]-t*dx, y-s[1]-t*dy)
}

func clamp(v float64) float64 { return min(max(v, 0), 1) }
