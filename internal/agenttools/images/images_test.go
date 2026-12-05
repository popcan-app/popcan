package images_test

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/images"
)

func sample(w, h int, c color.RGBA) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, c)
		}
	}
	return img
}

func encoded(t testing.TB, img image.Image) []byte {
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestRoundTrip(t *testing.T) {
	img, info, err := images.Decode(encoded(t, sample(40, 20, color.RGBA{R: 200, A: 255})))
	if err != nil || info.Format != "png" || info.Width != 40 {
		t.Fatal(err, info)
	}
	cases := []struct {
		name string
		op   func() (image.Image, error)
		w, h int
		err  error
	}{
		{"crop", func() (image.Image, error) { return images.Crop(img, 10, 5, 100, 100) }, 30, 15, nil},
		{"crop outside", func() (image.Image, error) { return images.Crop(img, 100, 100, 5, 5) }, 0, 0, agenttools.ErrInvalid},
		{"resize keeps ratio", func() (image.Image, error) { return images.Resize(img, 20, 0) }, 20, 10, nil},
		{"resize too big", func() (image.Image, error) { return images.Resize(img, 9000, 9000) }, 0, 0, agenttools.ErrTooLarge},
		{"thumb", func() (image.Image, error) { return images.Thumb(img, 8) }, 8, 4, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			out, err := c.op()
			if c.err != nil {
				if !errors.Is(err, c.err) {
					t.Fatal(err)
				}
				return
			}
			if err != nil || out.Bounds().Dx() != c.w || out.Bounds().Dy() != c.h {
				t.Fatal(err, out.Bounds())
			}
		})
	}
	for _, f := range []string{"png", "jpeg"} {
		if b, err := images.Encode(img, f, 0); err != nil || len(b) == 0 {
			t.Fatal(f, err)
		}
	}
	if _, err := images.Encode(img, "bmp", 0); !errors.Is(err, agenttools.ErrInvalid) {
		t.Fatal(err)
	}
}

func TestCompare(t *testing.T) {
	a := sample(10, 10, color.RGBA{A: 255})
	b := image.NewRGBA(image.Rect(0, 0, 10, 10))
	for y := range 10 {
		for x := range 10 {
			b.Set(x, y, color.RGBA{A: 255})
		}
	}
	b.Set(3, 4, color.RGBA{R: 255, A: 255})
	d, err := images.Compare(a, b, 2)
	if err != nil || d.Changed != 0.01 || d.Box != [4]int{3, 4, 4, 5} {
		t.Fatal(err, d)
	}
	d, _ = images.Compare(a, sample(5, 5, color.RGBA{A: 255}), 0)
	if d.Changed != 1 {
		t.Fatal(d)
	}
}

func TestDecodeRejects(t *testing.T) {
	ihdr := []byte("IHDR\x00\x00\xff\xff\x00\x00\xff\xff\x08\x02\x00\x00\x00")
	huge := append([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\r"), ihdr...)
	huge = binary.BigEndian.AppendUint32(huge, crc32.ChecksumIEEE(ihdr))
	if _, _, err := images.Decode(huge); !errors.Is(err, agenttools.ErrTooLarge) {
		t.Fatalf("bomb: %v", err)
	}
	if _, _, err := images.Decode([]byte("not an image")); !errors.Is(err, agenttools.ErrInvalid) {
		t.Fatal(err)
	}
	if _, _, err := images.Decode(nil); !errors.Is(err, agenttools.ErrTooLarge) {
		t.Fatal(err)
	}
}

func FuzzDecode(f *testing.F) {
	f.Add(encoded(f, sample(3, 3, color.RGBA{G: 9, A: 255})))
	f.Add([]byte("GIF89a"))
	f.Add([]byte("RIFF\x00\x00\x00\x00WEBPVP8 "))
	f.Fuzz(func(t *testing.T, b []byte) {
		img, _, err := images.Decode(b)
		if err == nil {
			_, _ = images.Thumb(img, 16)
			_ = images.DHash(img)
		}
	})
}
