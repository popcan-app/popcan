package app

import (
	"bytes"
	"image"
	"image/png"
	"testing"
)

func TestCacheImagesOverTheDeviceAPI(t *testing.T) {
	ad, id, dev := startedPhone(t)
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, 40, 30))); err != nil {
		t.Fatal(err)
	}
	dev.PutAppImage("com.example.notes", "data/cache/img/a.0", append([]byte("HDR"), b.Bytes()...), 5000)
	c := cacheImages{m: ad.m}
	if _, err := c.TopApp(t.Context(), id, 0); err != nil {
		t.Fatal(err)
	}
	list, err := c.Images(t.Context(), id, "com.example.notes", 0, 10)
	if err != nil || len(list.Entries) != 1 {
		t.Fatalf("%+v %v", list, err)
	}
	e := list.Entries[0]
	if !e.Probed || e.Width != 40 || e.Height != 30 || e.Offset != 3 || e.Format != "png" {
		t.Fatalf("%+v", e)
	}
	got, err := c.Image(t.Context(), id, "com.example.notes", e.Path, e.Offset)
	if err != nil || !bytes.Equal(got, b.Bytes()) {
		t.Fatalf("%d bytes, %v", len(got), err)
	}
}
