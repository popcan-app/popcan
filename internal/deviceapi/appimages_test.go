package deviceapi_test

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/png"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
)

func cachePNG(t *testing.T, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestValidAppImagePath(t *testing.T) {
	for p, want := range map[string]bool{
		"data/cache/image_manager_disk_cache/a.0":            true,
		"data/app_webview/Default/HTTP Cache/Cache_Data/f_0": true,
		"data/files/coil/a.1":                                true,
		"data/cache":                                         false,
		"data/databases/x.db":                                false,
		"user_de/cache/a":                                    false,
		"data/cache/../databases/x.db":                       false,
	} {
		if deviceapi.ValidAppImagePath(p) != want {
			t.Errorf("%q: want %v", p, want)
		}
	}
}

func TestAppImages(t *testing.T) {
	srv := deviceapitest.New(deviceapitest.Default())
	pic := cachePNG(t, 30, 20)
	srv.PutAppImage("com.example.notes", "data/cache/img/a.0", pic, 2000)
	srv.PutAppImage("com.example.notes", "data/cache/http/b.1", append([]byte("HEAD"), pic...), 3000)
	srv.PutAppImage("com.example.notes", "data/cache/http/c.0", []byte(strings.Repeat("not a picture ", 10)), 3000)
	c := client(t, srv)
	list, err := c.AppImages(t.Context(), "com.example.notes", 0, 0)
	if err != nil || len(list.Images) != 2 {
		t.Fatalf("%+v %v", list, err)
	}
	if e := list.Images[0]; e.Path != "data/cache/http/b.1" || e.Offset != 4 || e.Width != 30 || e.Height != 20 || e.Format != "png" {
		t.Fatalf("%+v", e)
	}
	list, err = c.AppImages(t.Context(), "com.example.notes", 2500, 0)
	if err != nil || len(list.Images) != 2 || list.Images[1].Probed || list.Images[1].Width != 0 {
		t.Fatalf("since: %+v %v", list, err)
	}
	b, err := c.AppImage(t.Context(), "com.example.notes", "data/cache/http/b.1", 4)
	if err != nil || !bytes.Equal(b, pic) {
		t.Fatalf("read %d %v", len(b), err)
	}
	if _, err := c.AppImage(t.Context(), "com.example.notes", "data/cache/http/b.1", 0); deviceapi.Code(err) != "rejected" {
		t.Fatalf("header read: %v", err)
	}
	if _, err := c.AppImage(t.Context(), "com.example.notes", "data/databases/notes.db", 0); !errors.Is(err, deviceapi.ErrInvalid) {
		t.Fatalf("database: %v", err)
	}
	if _, err := c.AppImages(t.Context(), "../x", 0, 0); !errors.Is(err, deviceapi.ErrInvalid) {
		t.Fatalf("package: %v", err)
	}
}

func TestDecodeAppImages(t *testing.T) {
	got, err := deviceapi.DecodeAppImages([]byte(`{"package":"com.example.notes","images":[
		{"path":"data/cache/a","size":100,"mtime":5,"probed":true,"format":"png","width":10,"height":10},
		{"path":"data/cache/a","size":100,"mtime":6,"probed":true,"format":"png","width":10,"height":10},
		{"path":"data/cache/b","size":100,"mtime":7,"probed":true,"format":"svg","width":10,"height":10},
		{"path":"data/cache/c","size":100,"mtime":8,"probed":true,"format":"png","width":10,"height":10,"offset":100},
		{"path":"data/cache/d","size":100,"mtime":9,"probed":false,"format":"png","width":10,"height":10,"offset":3},
		{"path":"data/shared_prefs/e","size":100,"mtime":9,"probed":true,"format":"png","width":10,"height":10},
		{"path":"data/cache/f","size":-1,"mtime":9}
	]}`), "com.example.notes", 0)
	if err != nil || len(got.Images) != 2 || got.Images[0].Path != "data/cache/d" || got.Images[0].Width != 0 || got.Images[1].Path != "data/cache/a" {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := deviceapi.DecodeAppImages([]byte(`{"package":"com.example.other","images":[]}`), "com.example.notes", 0); !errors.Is(err, deviceapi.ErrProtocol) {
		t.Fatal("another package was accepted")
	}
	if _, err := deviceapi.DecodeAppImage([]byte(`{"package":"com.example.notes","path":"data/cache/b","data":"aGk="}`), "com.example.notes", "data/cache/a"); !errors.Is(err, deviceapi.ErrProtocol) {
		t.Fatal("another file was accepted")
	}
}

func TestDecodeAppImageEscapedSlashes(t *testing.T) {
	raw := make([]byte, deviceapi.MaxAppImageBytes-1024)
	_, _ = rand.NewChaCha8([32]byte{1}).Read(raw)
	enc := strings.ReplaceAll(base64.StdEncoding.EncodeToString(raw), "/", `\/`)
	got, err := deviceapi.DecodeAppImage([]byte(`{"package":"com.example.notes","path":"data\/cache\/a","data":"`+enc+`"}`), "com.example.notes", "data/cache/a")
	if err != nil || !bytes.Equal(got, raw) {
		t.Fatalf("%d %v", len(got), err)
	}
}
