package link

import (
	"io"
	"net/netip"
	"slices"
	"testing"
	"time"

	"golang.org/x/time/rate"

	"github.com/popcan-app/popcan/internal/machines/machinetest"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

func TestCopiesGetAQuarterWhileSomebodyWatches(t *testing.T) {
	t.Parallel()
	clock := machinetest.NewClock()
	s := newShare(clock.Now)
	if s.limiter.Limit() != rate.Inf {
		t.Fatal("a copy waits for nobody")
	}
	s.measured(8_000_000)
	s.measured(1_000)
	s.sawPicture(pictureLeast)
	if got := s.limiter.Limit(); got != 2_000_000 {
		t.Fatal(got)
	}
	for range memory {
		s.measured(2_000_000)
	}
	clock.Advance(watching)
	s.measured(2_000_000)
	s.sawPicture(pictureLeast)
	if got := s.limiter.Limit(); got != 2_000_000 {
		t.Fatalf("the limit fed on itself: %v", got)
	}
	clock.Advance(watching + time.Second)
	s.measured(0)
	if s.limiter.Limit() != rate.Inf {
		t.Fatal("the limit outlives the picture")
	}
	for range memory {
		s.measured(100)
	}
	s.sawPicture(pictureLeast)
	if got := s.limiter.Limit(); got != copyLeast {
		t.Fatal(got)
	}
}

func TestSmallThingsOfThePhoneHoldNoCopyBack(t *testing.T) {
	t.Parallel()
	clock := machinetest.NewClock()
	s := newShare(clock.Now)
	for range memory {
		clock.Advance(time.Second)
		s.measured(1)
		s.sawPicture(pictureLeast - 1)
	}
	if s.limiter.Limit() != rate.Inf {
		t.Fatal("a question to the phone counts as a picture")
	}
}

func TestThePictureStaysAheadOfACopy(t *testing.T) {
	if slow > 1 {
		t.Skip("the race detector is slower than the line")
	}
	t.Parallel()
	w := newWorld(t, quick, false)
	w.known()
	w.net.Rate(2_000_000)
	echo(t, w.helper, netip.AddrPortFrom(w.joined.Address, wire.PortPhone))
	copies := netip.AddrPortFrom(wire.Main, wire.PortCopies)
	l, err := w.main.Listen(copies)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		out, err := w.helper.Dial(t.Context(), copies)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = out.Close() }()
		in, err := l.Accept()
		if err != nil {
			t.Fatal(err)
		}
		go func() { _, _ = io.Copy(out, endless{}) }()
		go func() { _, _ = io.Copy(io.Discard, in) }()
	}
	phone, err := w.main.Dial(t.Context(), netip.AddrPortFrom(w.joined.Address, wire.PortPhone))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = phone.Close() }()
	_ = phone.SetDeadline(time.Now().Add(patience))
	var late []time.Duration
	picture := make([]byte, 4000)
	for range 60 {
		began := time.Now()
		if _, err := phone.Write(picture); err != nil {
			t.Fatal(err)
		}
		if _, err := io.ReadFull(phone, picture); err != nil {
			t.Fatal(err)
		}
		late = append(late, time.Since(began))
		time.Sleep(30 * time.Millisecond)
	}
	slices.Sort(late[20:])
	t.Log("median", late[40], "worst", late[59], "at first", slices.Max(late[:20]))
	if late[40] > 60*time.Millisecond {
		t.Fatalf("a picture took %v beside a copy", late[40])
	}
}

type endless struct{}

func (endless) Read(b []byte) (int, error) { return len(b), nil }
