package deviceapi_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
)

const framedHeader = `{"ok":true,"width":720,"height":1280,"codec":"h264","format":"annexb","framing":"length","display":0}` + "\n"

func piece(b []byte) []byte {
	return append(binary.BigEndian.AppendUint32(nil, uint32(len(b))), b...)
}

func TestAFramedScreenDoesNotWaitForTheNextFrame(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	big := append(bytes.Clone(nP), bytes.Repeat([]byte{0x55}, 100_000)...)
	asked := make(chan string, 2)
	conn := screenPeer(t, func(req []byte, c net.Conn, br *bufio.Reader) {
		asked <- string(req)
		_, _ = c.Write([]byte(framedHeader))
		_, _ = c.Write(piece(annexb(true, nSPS, nPPS)))
		_, _ = c.Write(piece(annexb(true, nIDR)))
		_, _ = c.Write(piece(annexb(true, big)))
		line, _ := br.ReadString('\n')
		asked <- line
		<-ctx.Done()
	})
	s, err := deviceapi.OpenScreen(ctx, conn, deviceapi.ScreenRequest{Framed: true}, deviceapi.ScreenOptions{FlushAfter: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if r := <-asked; !strings.Contains(r, `"framing":"length"`) {
		t.Fatalf("request %s", r)
	}
	u, err := s.Next(ctx)
	if err != nil || !u.Keyframe || !bytes.Equal(u.Data, annexb(true, nSPS, nPPS, nIDR)) {
		t.Fatalf("keyframe %+v %v", u, err)
	}
	if u, err = s.Next(ctx); err != nil || u.Keyframe || u.Gap || !bytes.Equal(u.Data, annexb(true, big)) {
		t.Fatalf("frame of %d bytes, %v", len(u.Data), err)
	}
	if err := s.SetBitRate(300_000); err != nil {
		t.Fatal(err)
	}
	if r := <-asked; r != "{\"bitRate\":300000}\n" {
		t.Fatalf("rate %q", r)
	}
	for _, n := range []int{0, -1, 99_999, 100_000_001} {
		if err := s.SetBitRate(n); !errors.Is(err, deviceapi.ErrInvalid) {
			t.Errorf("%d: %v", n, err)
		}
	}
}

func TestAFramedScreenKeepsTheCaps(t *testing.T) {
	huge := append(bytes.Clone(nP), bytes.Repeat([]byte{0x55}, 200_000)...)
	conn := screenPeer(t, func(_ []byte, c net.Conn, _ *bufio.Reader) {
		_, _ = c.Write([]byte(framedHeader))
		_, _ = c.Write(piece(nil))
		_, _ = c.Write(piece(annexb(true, huge)))
		_, _ = c.Write(piece(annexb(true, nSPS, nPPS, nIDR)))
		_, _ = c.Write([]byte{0xff, 0xff, 0xff, 0xff, 0, 0, 1, 0x41})
	})
	s, err := deviceapi.OpenScreen(t.Context(), conn, deviceapi.ScreenRequest{Framed: true}, deviceapi.ScreenOptions{MaxAccessUnit: 1024})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	u, err := s.Next(t.Context())
	if err != nil || !u.Gap || !u.Keyframe {
		t.Fatalf("after a frame over the cap: %+v %v", u, err)
	}
	for err == nil {
		u, err = s.Next(t.Context())
		if len(u.Data) > 1024 {
			t.Fatal("cap")
		}
	}
	if !errors.Is(err, deviceapi.ErrClosed) {
		t.Fatal(err)
	}
}

func TestAPhoneWithoutFramesIsReadTheOldWay(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	conn := screenPeer(t, func(_ []byte, c net.Conn, _ *bufio.Reader) {
		_, _ = c.Write([]byte(strings.Replace(framedHeader, `"framing":"length",`, "", 1)))
		_, _ = c.Write(annexb(true, nSPS, nPPS, nIDR))
		<-ctx.Done()
	})
	s, err := deviceapi.OpenScreen(ctx, conn, deviceapi.ScreenRequest{Framed: true}, deviceapi.ScreenOptions{FlushAfter: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if u, err := s.Next(ctx); err != nil || !u.Keyframe {
		t.Fatalf("%+v %v", u, err)
	}
	if _, err := deviceapi.DecodeScreenHeader([]byte(strings.Replace(framedHeader, "length", "other", 1))); !errors.Is(err, deviceapi.ErrProtocol) {
		t.Fatalf("unknown framing: %v", err)
	}
}
