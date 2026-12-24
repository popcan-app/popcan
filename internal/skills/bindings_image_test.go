package skills

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math/rand/v2"
	"testing"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/scripthost"
)

func noise(t *testing.T, w, h int) []byte {
	r := rand.New(rand.NewPCG(1, 2))
	pic := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			pic.Set(x, y, color.RGBA{uint8(r.Uint32()), uint8(r.Uint32()), uint8(r.Uint32()), 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, pic); err != nil {
		t.Fatal(err)
	}
	if buf.Len() <= maxScreenshotBytes {
		t.Fatalf("the test image is only %d bytes", buf.Len())
	}
	return buf.Bytes()
}

func TestLargeScreenshotsReachScriptsAsJPEG(t *testing.T) {
	t.Parallel()
	limit := scripthost.DefaultLimits().MaxValueBytes - 1<<10
	big, err := encodeImage(agenttools.Image{Format: "png", Data: noise(t, 1080, 1200), Width: 1080, Height: 1200})
	if err != nil || big["format"] != "jpeg" || big["width"] != 1080 || len(big["data"].(string)) > limit {
		t.Fatalf("%v %v %v", err, big["format"], big["width"])
	}
	huge, err := encodeImage(agenttools.Image{Format: "png", Data: noise(t, 1440, 3200), Width: 1440, Height: 3200})
	if err != nil || huge["format"] != "jpeg" || len(huge["data"].(string)) > limit {
		t.Fatalf("%v %v", err, huge["format"])
	}
	small, err := encodeImage(agenttools.Image{Format: "png", Data: []byte("png"), Width: 1, Height: 1})
	if err != nil || small["format"] != "png" {
		t.Fatal(err, small["format"])
	}
}

func TestMaxScreenshotBytesFitsAHostValue(t *testing.T) {
	t.Parallel()
	if n := (maxScreenshotBytes+2)/3*4 + 1<<10; n > scripthost.DefaultLimits().MaxValueBytes {
		t.Fatalf("%d encoded bytes", n)
	}
}
