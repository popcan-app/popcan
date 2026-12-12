package skills

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math/rand/v2"
	"testing"

	"github.com/popcan-app/popcan/internal/agenttools"
)

func TestLargeScreenshotsReachScriptsAsJPEG(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	pic := image.NewRGBA(image.Rect(0, 0, 1080, 1200))
	for y := range 1200 {
		for x := range 1080 {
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
	big := encodeImage(agenttools.Image{Format: "png", Data: buf.Bytes(), Width: 1080, Height: 1200})
	if big["format"] != "jpeg" || big["width"] != 1080 || len(big["data"].(string)) > 4<<20 {
		t.Fatalf("%v %v %d", big["format"], big["width"], len(big["data"].(string)))
	}
	small := encodeImage(agenttools.Image{Format: "png", Data: []byte("png"), Width: 1, Height: 1})
	if small["format"] != "png" {
		t.Fatal(small["format"])
	}
}
