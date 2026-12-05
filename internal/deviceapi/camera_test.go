package deviceapi_test

import (
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
)

var (
	tinyJPEG = []byte{0xFF, 0xD8, 0xFF, 0xE0, 0, 0x10}
	tinyPNG  = []byte("\x89PNG\r\n\x1a\n\x00")
	tinyWebP = []byte("RIFF\x00\x00\x00\x00WEBPVP8 ")
)

func TestImageKind(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   []byte
		want string
	}{
		{"jpeg", tinyJPEG, "jpeg"},
		{"png", tinyPNG, "png"},
		{"webp", tinyWebP, "webp"},
		{"gif", []byte("GIF89a"), ""},
		{"html", []byte("<svg onload=x>"), ""},
		{"empty", nil, ""},
		{"truncated png", tinyPNG[:4], ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := deviceapi.ImageKind(tc.in); got != tc.want {
				t.Fatalf("got %q", got)
			}
		})
	}
}

func TestDecodeFeedAnswer(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   string
		want error
	}{
		{"ok", `{"ok":true}`, nil},
		{"ok with newline", "{\"ok\":true}\r\n", nil},
		{"refused", `{"ok":false,"error":{"code":"bad_params"}}`, deviceapi.ErrRefused},
		{"garbage", `not json`, deviceapi.ErrProtocol},
		{"oversized", `{"ok":true,"x":"` + strings.Repeat("a", 5000) + `"}`, deviceapi.ErrTooLarge},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := deviceapi.DecodeFeedAnswer([]byte(tc.in)); !errors.Is(err, tc.want) {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func FuzzDecodeFeedAnswer(f *testing.F) {
	for _, s := range []string{`{"ok":true}`, `{"ok":false}`, `{`, ``, `[]`} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		_ = deviceapi.DecodeFeedAnswer(b)
	})
}

func TestCameraFeedAgainstFake(t *testing.T) {
	srv := deviceapitest.New(deviceapitest.Default())
	conn, ok := srv.SidePipe("camera.feed")
	if !ok {
		t.Fatal("no camera.feed socket")
	}
	ctx := t.Context()
	if _, err := deviceapi.OpenCameraFeed(ctx, conn, "side"); !errors.Is(err, deviceapi.ErrInvalid) {
		t.Fatal(err)
	}
	feed, err := deviceapi.OpenCameraFeed(ctx, conn, "back")
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if err := feed.Send(tinyJPEG); err != nil {
			t.Fatal(err)
		}
	}
	if err := feed.Send(nil); !errors.Is(err, deviceapi.ErrInvalid) {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for srv.State().FeedFrames < 3 {
		if time.Now().After(deadline) {
			t.Fatal("frames not received", srv.State().FeedFrames)
		}
		time.Sleep(time.Millisecond)
	}
	if srv.State().Cameras["back"] != "stream" {
		t.Fatal(srv.State().Cameras)
	}
	_ = feed.Close()
}

func TestCameraFeedRefusedAndSilent(t *testing.T) {
	a, b := net.Pipe()
	go func() {
		buf := make([]byte, 256)
		_, _ = b.Read(buf)
		_, _ = b.Write([]byte(`{"ok":false}` + "\n"))
		_ = b.Close()
	}()
	if _, err := deviceapi.OpenCameraFeed(t.Context(), a, "front"); !errors.Is(err, deviceapi.ErrRefused) {
		t.Fatal(err)
	}
	a2, b2 := net.Pipe()
	go func() {
		buf := make([]byte, 256)
		_, _ = b2.Read(buf)
		_ = b2.Close()
	}()
	if _, err := deviceapi.OpenCameraFeed(t.Context(), a2, "both"); !errors.Is(err, deviceapi.ErrClosed) {
		t.Fatal(err)
	}
}

func TestCameraStorageAndSuppressAgainstFake(t *testing.T) {
	st := deviceapitest.Default()
	srv := deviceapitest.New(st)
	c, err := deviceapi.New(t.Context(), srv.Pipe(), deviceapi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx := t.Context()
	if err := c.CameraImage(ctx, "front", tinyPNG); err != nil {
		t.Fatal(err)
	}
	cams, err := c.Cameras(ctx)
	if err != nil || cams[1].Camera != "front" || cams[1].Source != "image" || cams[0].Source != "none" {
		t.Fatal(cams, err)
	}
	if err := c.CameraClear(ctx, "both"); err != nil {
		t.Fatal(err)
	}
	if err := c.CameraImage(ctx, "back", make([]byte, deviceapi.MaxCameraImage+1)); !errors.Is(err, deviceapi.ErrInvalid) {
		t.Fatal(err)
	}
	if _, err := c.DeviceStorage(ctx); deviceapi.Code(err) != "unknown_method" {
		t.Fatal(err)
	}
	if err := c.ImeSuppress(ctx, true); deviceapi.Code(err) != "unknown_method" {
		t.Fatal(err)
	}
	srv.Update(func(s *deviceapitest.State) {
		s.Features = append(s.Features, deviceapi.FeatureStorage, deviceapi.FeatureSuppress)
		s.Storage = &deviceapi.Storage{DataBytes: 5 << 30, DataTotal: 32 << 30}
	})
	if got, err := c.DeviceStorage(ctx); err != nil || got.DataTotal != 32<<30 {
		t.Fatal(got, err)
	}
	if err := c.ImeSuppress(ctx, true); err != nil || !*srv.State().Suppressed {
		t.Fatal(err)
	}
}
