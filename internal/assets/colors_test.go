package assets_test

import (
	"errors"
	"image"
	"image/color"
	"testing"

	"github.com/popcan-app/popcan/internal/assets"
)

func TestColorsDominantFirstTransparentIgnored(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 192, 192))
	for y := range 192 {
		for x := range 192 {
			switch {
			case y < 96:
				img.Set(x, y, color.NRGBA{R: 0x0b, G: 0x6e, B: 0x4f, A: 0xff})
			case x < 64:
				img.Set(x, y, color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff})
			default:
				img.Set(x, y, color.NRGBA{R: 0xe3, G: 0x06, B: 0x13, A: 0x10})
			}
		}
	}
	got, err := assets.Colors(pngBytes(t, img))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Color != "#0b6e4f" || got[1].Color != "#ffffff" {
		t.Fatalf("swatches %+v", got)
	}
	if got[0].Share < 0.7 || got[0].Share > 0.8 {
		t.Fatalf("share %v", got[0].Share)
	}
}

func TestColorsAtMostFourAndStable(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 80, 10))
	for x := range 80 {
		for y := range 10 {
			img.Set(x, y, color.RGBA{R: uint8(x * 3), G: uint8(255 - x*3), B: 40, A: 255})
		}
	}
	data := pngBytes(t, img)
	a, err := assets.Colors(data)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := assets.Colors(data)
	if len(a) == 0 || len(a) > 4 || a[0] != b[0] {
		t.Fatalf("swatches %+v then %+v", a, b)
	}
}

func TestColorsRefusesWhatNormalizeRefuses(t *testing.T) {
	for _, data := range [][]byte{nil, []byte("not an image"), make([]byte, assets.MaxBytes+1)} {
		if _, err := assets.Colors(data); err == nil {
			t.Fatalf("accepted %d bytes", len(data))
		}
	}
	if _, err := assets.Colors(pngBytes(t, pic(assets.MaxSide+1, 1, color.White))); !errors.Is(err, assets.ErrTooLarge) {
		t.Fatalf("err %v", err)
	}
	if got, err := assets.Colors(pngBytes(t, pic(4, 4, color.Transparent))); err != nil || len(got) != 0 {
		t.Fatalf("transparent %v %v", got, err)
	}
}
