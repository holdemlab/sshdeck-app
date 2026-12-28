package desktop_test

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"testing"

	"github.com/holdemlab/sshdeck-app/internal/desktop"
)

func TestUpdateTexts(t *testing.T) {
	t.Parallel()
	if desktop.UpdateEvent != "sshdeck:update" {
		t.Errorf("UpdateEvent = %q", desktop.UpdateEvent)
	}
	english := [2]string{"Version v1.2.3 is available", "Update…"}
	for lang, want := range map[string][2]string{
		"uk": {"Доступна версія v1.2.3", "Оновити…"},
		"en": english, "": english, "de": english, "auto": english,
	} {
		notice, install := desktop.UpdateLabels(lang, "1.2.3")
		if got := [2]string{notice, install}; got != want {
			t.Errorf("UpdateLabels(%q) = %q, want %q", lang, got, want)
		}
	}
}

// The icon with a mark: a disc of radius 13 at (54,18) of the 72-unit square,
// a background ring out to radius 16, and elsewhere the plain icon. Pixels
// that an edge crosses are left out.
func TestIconBadgePNG(t *testing.T) {
	t.Parallel()
	red := color.NRGBA{0xf3, 0x8b, 0xa8, 0xff}
	for _, size := range []int{16, 22, 24, 32, 48, 64, 256} {
		what := fmt.Sprintf("IconBadgePNG(%d)", size)
		data, err := desktop.IconBadgePNG(size)
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		img := decode(t, what, data)
		if img.Bounds() != image.Rect(0, 0, size, size) {
			t.Fatalf("%s: bounds %v", what, img.Bounds())
		}
		got, plain := pixels(img), pixels(icon(t, size))
		u := float64(size) / 72
		centre := int(18*u)*size + int(54*u)
		if got[centre] != red || plain[centre] == red {
			t.Errorf("%s: the disc's centre is %v, plain %v", what, got[centre], plain[centre])
		}
		marked, wrong := 0, 0
		for i, c := range got {
			x, y := (float64(i%size)+0.5)/u, (float64(i/size)+0.5)/u
			d, edge := math.Hypot(x-54, y-18), 1/u
			if c == red {
				marked++
			}
			var want color.NRGBA
			switch {
			case d <= 13-edge:
				want = red
			case d >= 13+edge && d <= 16-edge:
				want = background
			case d >= 16+edge:
				want = plain[i]
			default:
				continue
			}
			if c != want {
				if wrong++; wrong == 1 {
					t.Errorf("%s: pixel (%d,%d) is %v, want %v", what, i%size, i/size, c, want)
				}
			}
		}
		if size == 16 && marked < 12 {
			t.Errorf("%s: %d pixels have the mark's colour, want 12 or more", what, marked)
		}
	}
}

func TestIconBadgeSizeLimits(t *testing.T) {
	t.Parallel()
	for _, size := range []int{-1, 0, 15, 1025, 1 << 20} {
		if data, err := desktop.IconBadgePNG(size); err == nil || data != nil {
			t.Errorf("IconBadgePNG(%d) = %d bytes, %v; want nil and an error", size, len(data), err)
		}
	}
	for _, size := range []int{16, 1024} {
		if _, err := desktop.IconBadgePNG(size); err != nil {
			t.Errorf("IconBadgePNG(%d): %v", size, err)
		}
	}
}
