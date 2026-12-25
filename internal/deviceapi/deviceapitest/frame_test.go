package deviceapitest

import (
	"bytes"
	"image/color"
	"image/png"
	"testing"
)

func TestAFrameIsAPictureOfOneColour(t *testing.T) {
	t.Parallel()
	for _, s := range []frame{{1, 1, 0}, {7, 3, 2}, {64, 150, 9}} {
		img, err := png.Decode(bytes.NewReader(Frame(s.w, s.h, s.seed)))
		if err != nil || img.Bounds().Dx() != s.w || img.Bounds().Dy() != s.h {
			t.Fatalf("%+v: %v", s, err)
		}
		want := color.RGBA{R: uint8(s.seed * 40), G: uint8(120 + s.seed*7), B: 200, A: 255}
		for y := range s.h {
			for x := range s.w {
				if img.At(x, y) != want {
					t.Fatalf("%+v: %v at %d,%d, want %v", s, img.At(x, y), x, y, want)
				}
			}
		}
	}
}
