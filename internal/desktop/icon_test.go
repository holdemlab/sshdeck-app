package desktop_test

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/holdemlab/sshdeck-app/internal/desktop"
)

var (
	mark       = color.NRGBA{0xcb, 0xa6, 0xf7, 0xff}
	background = color.NRGBA{0x1e, 0x1e, 0x2e, 0xff}
)

func decode(t *testing.T, what string, data []byte) image.Image {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("%s: %v", what, err)
	}
	return img
}

func icon(t *testing.T, size int) image.Image {
	t.Helper()
	data, err := desktop.IconPNG(size)
	if err != nil {
		t.Fatalf("IconPNG(%d): %v", size, err)
	}
	return decode(t, fmt.Sprintf("IconPNG(%d)", size), data)
}

func pixels(img image.Image) []color.NRGBA {
	b := img.Bounds()
	out := make([]color.NRGBA, 0, b.Dx()*b.Dy())
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			out = append(out, color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA))
		}
	}
	return out
}

// checkPicture holds what every size of the icon must show. Points are in the
// icon's 72-unit square.
func checkPicture(t *testing.T, what string, img image.Image, size int) {
	t.Helper()
	if img.Bounds() != image.Rect(0, 0, size, size) {
		t.Fatalf("%s: bounds %v, want %d x %d", what, img.Bounds(), size, size)
	}
	u := float64(size) / 72
	all := pixels(img)
	at := func(x, y int) color.NRGBA { return all[y*size+x] }
	point := func(x, y float64, want color.NRGBA) {
		t.Helper()
		if got := at(int(math.Floor(x*u)), int(math.Floor(y*u))); got != want {
			t.Errorf("%s: at (%v,%v) %v, want %v", what, x, y, got, want)
		}
	}
	for _, p := range [][2]float64{{16, 21}, {23.5, 28.5}, {31, 36}, {16, 51}, {39, 51}, {48, 51}, {57, 51}} {
		point(p[0], p[1], mark)
	}
	for _, p := range [][2]float64{{36, 8}, {60, 30}, {48, 36}, {8, 36}, {22, 36}, {36, 66}} {
		point(p[0], p[1], background)
	}
	if got := at(size/2, 0); got != background {
		t.Errorf("%s: the middle of the top edge is %v", what, got)
	}
	for _, p := range [][2]int{{0, 0}, {size - 1, 0}, {0, size - 1}, {size - 1, size - 1}} {
		if got := at(p[0], p[1]); got.A != 0 {
			t.Errorf("%s: corner %v is %v, want transparent", what, p, got)
		}
	}

	between := func(v, a, b uint8) bool { return v >= min(a, b) && v <= max(a, b) }
	distance := func(a, b color.NRGBA) int {
		d := func(x, y uint8) int { return (int(x) - int(y)) * (int(x) - int(y)) }
		return d(a.R, b.R) + d(a.G, b.G) + d(a.B, b.B)
	}
	marked := 0
	for i, c := range all {
		if c.A == 0 {
			continue
		}
		if c.A == 0xff && !(between(c.R, background.R, mark.R) && between(c.G, background.G, mark.G) && between(c.B, background.B, mark.B)) {
			t.Errorf("%s: pixel (%d,%d) is %v, not between the two colours", what, i%size, i/size, c)
			return
		}
		if distance(c, mark) < distance(c, background) {
			marked++
		}
	}
	if share := float64(marked) / float64(size*size); share < 0.05 || share > 0.14 {
		t.Errorf("%s: the mark covers %.1f%% of the icon, want 5%% to 14%%", what, 100*share)
	}
}

func TestIconSizes(t *testing.T) {
	t.Parallel()
	if want := []int{32, 48, 64, 128, 256}; !slices.Equal(desktop.IconSizes[:], want) {
		t.Errorf("IconSizes = %v, want %v", desktop.IconSizes, want)
	}
}

func TestIconPNG(t *testing.T) {
	t.Parallel()
	for _, size := range []int{32, 48, 64, 128, 256} {
		what := fmt.Sprintf("size %d", size)
		img := icon(t, size)
		checkPicture(t, what, img, size)
		if !slices.Equal(pixels(img), pixels(icon(t, size))) {
			t.Errorf("%s: two calls differ", what)
		}
	}
}

func TestIconSizeLimits(t *testing.T) {
	t.Parallel()
	for _, size := range []int{-1, 0, 15, 1025, 1 << 20} {
		if data, err := desktop.IconPNG(size); err == nil || data != nil {
			t.Errorf("IconPNG(%d) = %d bytes, %v; want nil and an error", size, len(data), err)
		}
	}
	for _, size := range []int{16, 1024} {
		if got := icon(t, size).Bounds(); got != image.Rect(0, 0, size, size) {
			t.Errorf("IconPNG(%d): bounds %v", size, got)
		}
	}
}

// Golden: the files the installer copies are what IconPNG draws, pixel for
// pixel.
//
// NEEDS-BASELINE: the files are written once by the implementation
//
//	ICON_GOLDEN_WRITE=1 go test -run TestIconFiles ./internal/desktop/
//
// and then pinned.
func TestIconFiles(t *testing.T) {
	t.Parallel()
	for _, size := range []int{32, 48, 64, 128, 256} {
		path := filepath.Join("..", "..", "build", "linux", "icons", fmt.Sprintf("%d.png", size))
		if _, err := os.Stat(path); os.IsNotExist(err) && os.Getenv("ICON_GOLDEN_WRITE") == "1" {
			data, err := desktop.IconPNG(size)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, data, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("NEEDS-BASELINE (ICON_GOLDEN_WRITE=1): %v", err)
		}
		file := decode(t, path, data)
		checkPicture(t, path, file, size)
		if !slices.Equal(pixels(file), pixels(icon(t, size))) {
			t.Errorf("%s differs from IconPNG(%d)", path, size)
		}
	}
}
