package deviceapi_test

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
)

var (
	nSPS   = []byte{0x67, 0x42, 0xc0, 0x1f, 0xab, 0x40}
	nPPS   = []byte{0x68, 0xce, 0x3c, 0x80}
	nIDR   = []byte{0x65, 0x88, 0x84, 0x21, 0x00, 0x03, 0x01}
	nP     = []byte{0x41, 0x9a, 0x02, 0x10}
	nPNext = []byte{0x41, 0x40, 0x11}
	nSEI   = []byte{0x06, 0x05, 0x01}
)

func annexb(long bool, nals ...[]byte) []byte {
	var b []byte
	for _, n := range nals {
		if long {
			b = append(b, 0)
		}
		b = append(b, 0, 0, 1)
		b = append(b, n...)
	}
	return b
}

func split(maxUnit int, chunks [][]byte, flush bool) []deviceapi.AccessUnit {
	s := deviceapi.NewSplitter(maxUnit)
	var out []deviceapi.AccessUnit
	add := func(u deviceapi.AccessUnit) { out = append(out, u) }
	for _, c := range chunks {
		s.Write(c, add)
	}
	if flush {
		s.Flush(add)
	}
	return out
}

func bytewise(b []byte) [][]byte {
	out := make([][]byte, len(b))
	for i := range b {
		out[i] = b[i : i+1]
	}
	return out
}

func TestSplitter(t *testing.T) {
	stream := append(annexb(true, nSPS, nPPS, nIDR), annexb(false, nP, nPNext, nSEI, nP)...)
	for _, c := range []struct {
		name   string
		chunks [][]byte
	}{
		{"whole", [][]byte{stream}},
		{"bytes", bytewise(stream)},
		{"halves", [][]byte{stream[:7], stream[7:]}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := split(0, c.chunks, true)
			if len(got) != 3 {
				t.Fatalf("units: %d", len(got))
			}
			if !got[0].Keyframe || !bytes.Equal(got[0].SPS, nSPS) || !bytes.Equal(got[0].Config, annexb(true, nSPS, nPPS)) || !bytes.Equal(got[0].Data, annexb(true, nSPS, nPPS, nIDR)) {
				t.Fatalf("keyframe: %+v", got[0])
			}
			if got[1].Keyframe || got[1].SPS != nil || got[1].Config != nil || !bytes.Equal(got[1].Data, annexb(true, nP, nPNext)) {
				t.Fatalf("multi-slice frame: %x", got[1].Data)
			}
			if !bytes.Equal(got[2].Data, annexb(true, nSEI, nP)) {
				t.Fatalf("sei frame: %x", got[2].Data)
			}
			for _, u := range got {
				if u.Gap {
					t.Fatal("gap on a clean stream")
				}
			}
		})
	}
	if got := split(0, [][]byte{stream}, false); len(got) != 2 {
		t.Fatalf("the last unit must wait for a flush or the next unit: %d", len(got))
	}
}

func TestSplitterHostile(t *testing.T) {
	big := append([]byte{0x41, 0x80}, bytes.Repeat([]byte{0xaa}, 300)...)
	got := split(256, [][]byte{annexb(false, nSPS, nPPS, nIDR, big, nP, nSPS, nPPS, nIDR)}, true)
	if len(got) != 3 || !got[0].Keyframe || !got[1].Gap || got[1].Keyframe || got[2].Gap || !got[2].Keyframe {
		t.Fatalf("oversized unit: %+v", got)
	}
	for _, u := range got {
		if len(u.Data) > 256 {
			t.Fatal("cap")
		}
	}
	got = split(256, [][]byte{bytes.Repeat([]byte{0x41}, 1000), annexb(false, nSPS, nPPS, nIDR)}, true)
	if len(got) != 1 || !got[0].Gap {
		t.Fatalf("junk before a start code: %+v", got)
	}
	got = split(256, [][]byte{annexb(false, nIDR), bytes.Repeat([]byte{0x41}, 4000), annexb(false, nIDR)}, true)
	if len(got) != 1 || !got[0].Gap || !bytes.Equal(got[0].Data, annexb(true, nIDR)) {
		t.Fatalf("a NAL over the cap: %+v", got)
	}
	if got := split(0, [][]byte{annexb(false, nSPS, nPPS, []byte{0x80, 1})}, true); len(got) != 0 {
		t.Fatalf("config without a picture: %+v", got)
	}
}

func TestDecodeScreenHeader(t *testing.T) {
	h, err := deviceapi.DecodeScreenHeader([]byte(`{"ok":true,"width":1280,"height":576,"codec":"h264","format":"annexb","display":3}`))
	if err != nil || h.Width != 1280 || h.Height != 576 || h.Display != 3 {
		t.Fatal(h, err)
	}
	_, err = deviceapi.DecodeScreenHeader([]byte(`{"ok":false,"error":{"code":"busy","message":"x"}}`))
	if deviceapi.Code(err) != "busy" {
		t.Fatal(err)
	}
	for _, bad := range []string{
		`{"ok":true,"width":0,"height":1,"codec":"h264","format":"annexb"}`,
		`{"ok":true,"width":1,"height":99999,"codec":"h264","format":"annexb"}`,
		`{"ok":true,"width":1,"height":1,"codec":"h265","format":"annexb"}`,
		`{"ok":true,"width":1,"height":1,"codec":"h264","format":"avcc"}`,
		`[`, `{"ok":true,"width":1,"height":1,"codec":"h264","format":"annexb","display":-1}`,
	} {
		if _, err := deviceapi.DecodeScreenHeader([]byte(bad)); !errors.Is(err, deviceapi.ErrProtocol) {
			t.Errorf("%s: %v", bad, err)
		}
	}
	if _, err := deviceapi.DecodeScreenHeader([]byte(`{"ok":false,"error":{"code":"BAD CODE"}}`)); deviceapi.Code(err) != "internal" {
		t.Fatal(err)
	}
}

func TestScreenRequestValidate(t *testing.T) {
	if (deviceapi.ScreenRequest{Display: 2, MaxSize: 1280, BitRate: 4_000_000, MaxFPS: 30, IFrameInterval: 10}).Validate() != nil {
		t.Fatal("valid request refused")
	}
	for _, r := range []deviceapi.ScreenRequest{{Display: -1}, {MaxSize: 4097}, {BitRate: 99}, {MaxFPS: 121}, {IFrameInterval: 3601}} {
		if r.Validate() == nil {
			t.Errorf("%+v accepted", r)
		}
	}
}

func screenPeer(t *testing.T, serve func(req []byte, c net.Conn, br *bufio.Reader)) net.Conn {
	t.Helper()
	a, b := net.Pipe()
	go func() {
		defer b.Close()
		br := bufio.NewReader(b)
		req, err := br.ReadBytes('\n')
		if err != nil {
			return
		}
		serve(req, b, br)
	}()
	t.Cleanup(func() { _ = a.Close() })
	return a
}

func TestOpenScreen(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	keyframe := make(chan struct{}, 1)
	gotReq := make(chan string, 1)
	conn := screenPeer(t, func(req []byte, c net.Conn, br *bufio.Reader) {
		gotReq <- string(req)
		_, _ = c.Write([]byte(`{"ok":true,"width":720,"height":1280,"codec":"h264","format":"annexb","display":0}` + "\n"))
		_, _ = c.Write(annexb(true, nSPS, nPPS, nIDR))
		_, _ = c.Write(annexb(true, nP))
		line, err := br.ReadBytes('\n')
		if err == nil && string(line) == "{\"keyframe\":true}\n" {
			keyframe <- struct{}{}
		}
		<-ctx.Done()
	})
	s, err := deviceapi.OpenScreen(ctx, conn, deviceapi.ScreenRequest{MaxSize: 1280, MaxFPS: 30}, deviceapi.ScreenOptions{FlushAfter: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if r := <-gotReq; r != `{"display":0,"maxSize":1280,"maxFps":30}`+"\n" {
		t.Fatalf("request %s", r)
	}
	if h := s.Header(); h.Width != 720 || h.Height != 1280 {
		t.Fatal(h)
	}
	u, err := s.Next(ctx)
	if err != nil || !u.Keyframe {
		t.Fatal(u, err)
	}
	u, err = s.Next(ctx)
	if err != nil || u.Keyframe || !bytes.Equal(u.Data, annexb(true, nP)) {
		t.Fatalf("idle flush: %x %v", u.Data, err)
	}
	if err := s.RequestKeyframe(); err != nil {
		t.Fatal(err)
	}
	<-keyframe
	short, cancelShort := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancelShort()
	if _, err := s.Next(short); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("silence is not an error: %v", err)
	}
}

func TestOpenScreenErrors(t *testing.T) {
	ctx := t.Context()
	conn := screenPeer(t, func(_ []byte, c net.Conn, _ *bufio.Reader) {
		_, _ = c.Write([]byte(`{"ok":false,"error":{"code":"not_found","message":"no display"}}` + "\n"))
	})
	if _, err := deviceapi.OpenScreen(ctx, conn, deviceapi.ScreenRequest{Display: 9}, deviceapi.ScreenOptions{}); deviceapi.Code(err) != "not_found" {
		t.Fatal(err)
	}
	if _, err := deviceapi.OpenScreen(ctx, conn, deviceapi.ScreenRequest{MaxFPS: 999}, deviceapi.ScreenOptions{}); !errors.Is(err, deviceapi.ErrInvalid) {
		t.Fatal(err)
	}
	silent := screenPeer(t, func(_ []byte, c net.Conn, br *bufio.Reader) { _, _ = br.ReadByte() })
	short, cancel := context.WithTimeout(ctx, 30*time.Millisecond)
	defer cancel()
	if _, err := deviceapi.OpenScreen(short, silent, deviceapi.ScreenRequest{}, deviceapi.ScreenOptions{}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("no header: %v", err)
	}
	huge := screenPeer(t, func(_ []byte, c net.Conn, _ *bufio.Reader) { _, _ = c.Write(bytes.Repeat([]byte{'x'}, 8<<10)) })
	if _, err := deviceapi.OpenScreen(ctx, huge, deviceapi.ScreenRequest{}, deviceapi.ScreenOptions{}); !errors.Is(err, deviceapi.ErrTooLarge) {
		t.Fatalf("huge header: %v", err)
	}
	ended := screenPeer(t, func(_ []byte, c net.Conn, _ *bufio.Reader) {
		_, _ = c.Write([]byte(`{"ok":true,"width":8,"height":8,"codec":"h264","format":"annexb","display":0}` + "\n"))
		_, _ = c.Write(annexb(false, nSPS, nPPS, nIDR))
	})
	s, err := deviceapi.OpenScreen(ctx, ended, deviceapi.ScreenRequest{}, deviceapi.ScreenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if u, err := s.Next(ctx); err != nil || !u.Keyframe {
		t.Fatalf("last unit on close: %v", err)
	}
	if _, err := s.Next(ctx); !errors.Is(err, deviceapi.ErrClosed) {
		t.Fatal(err)
	}
	_ = s.Close()
}
