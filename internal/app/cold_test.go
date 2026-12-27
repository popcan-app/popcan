package app

import (
	"context"
	"io"
	"net"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/work"
)

func TestWhateverNeedsThePhoneKeepsItsMemoryWarm(t *testing.T) {
	t.Parallel()
	e, _ := copyEnv(t)
	ctx := t.Context()
	e.until("nobody needs the phone", func() bool { return e.a.phoneQuiet(ctx) && e.a.phoneCalm(ctx) })
	e.dev.HandleSocket("audio", func(c net.Conn) {
		_, _ = c.Write([]byte("{}\n"))
		_, _ = io.Copy(io.Discard, c)
	})
	for name, begin := range map[string]func() func(){
		"sound, a microphone, a camera or a file": func() func() {
			c, err := e.a.Fleet.Socket(ctx, "audio")
			if err != nil {
				t.Fatal(err)
			}
			return func() { _ = c.Close() }
		},
		"an agent on a display": func() func() {
			w, err := e.a.Works.Begin(work.KindMCP, "token:x", "Desk client", 0)
			if err != nil {
				t.Fatal(err)
			}
			if err := e.a.Works.Acquire(ctx, w, work.Need{DisplaySet: true}, time.Second); err != nil {
				t.Fatal(err)
			}
			return func() { e.a.Works.Release(w) }
		},
		"work that holds automations": e.a.Upkeep.Hold,
	} {
		end := begin()
		if e.a.phoneQuiet(ctx) {
			t.Errorf("%s does not count", name)
		}
		end()
		e.until("the end of "+name, func() bool { return e.a.phoneQuiet(ctx) })
	}
	leave := e.a.Fleet.Watch()
	if e.a.phoneQuiet(ctx) {
		t.Error("a viewer does not count")
	}
	leave()
	if e.a.phoneQuiet(ctx) {
		t.Error("a viewer who just left does not count")
	}
}

func TestACallInAnAppIsNoTimeForAPass(t *testing.T) {
	t.Parallel()
	e, _ := copyEnv(t)
	e.dev.Update(func(s *deviceapitest.State) {
		s.Notifications = append(s.Notifications, deviceapi.Notification{Key: "call", Package: "com.example.chat", Category: "call", Ongoing: true})
	})
	if e.a.phoneCalm(t.Context()) {
		t.Fatal("a call does not count")
	}
}

func TestAnythingThePhoneSaysEndsAPassButPopcansOwnWork(t *testing.T) {
	t.Parallel()
	e, _ := copyEnv(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	signs, stop, err := e.a.phoneSigns(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	seen, unsee, err := e.a.Fleet.Subscribe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer unsee()
	e.dev.Emit(deviceapi.EventPermissionsReconciled, struct{}{})
	for ev := range seen {
		if ev.Name == deviceapi.EventPermissionsReconciled {
			break
		}
	}
	select {
	case <-signs:
		t.Fatal("the server's own poll ends a pass")
	case <-time.After(50 * time.Millisecond):
	}
	e.dev.Emit("notification.posted", deviceapi.Notification{Key: "code", Package: "com.example.bank"})
	select {
	case <-signs:
	case <-time.After(5 * time.Second):
		t.Fatal("a code does not end a pass")
	}
}
