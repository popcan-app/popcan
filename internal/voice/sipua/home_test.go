package sipua

import (
	"io"
	"net"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/voice"
	"github.com/popcan-app/popcan/internal/voice/sipua/siptest"
	"github.com/popcan-app/popcan/internal/voice/voicetest"
)

// home leaves out the attacks, which come as packets that a connection does not take.
type home struct {
	voicetest.Far
	voicetest.Registrar
}

func TestConformanceOverTCP(t *testing.T) {
	voicetest.Run(t, func(t *testing.T) voicetest.Env {
		f := siptest.New(t, siptest.Options{Challenge: true})
		return voicetest.Env{Phone: newPhone(t, Options{}, f), Far: home{f, f}, Config: voice.Config{Trunks: []voice.Account{f.HomeAccount(siptest.ID)}}, Account: siptest.ID}
	})
}

// router carries connections to the box from an address of its own, as address translation does.
func router(t *testing.T, to int) (port int, opened *atomic.Int32) {
	t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	opened = &atomic.Int32{}
	go func() {
		for {
			near, err := l.Accept()
			if err != nil {
				return
			}
			far, err := net.Dial("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(to)))
			if err != nil {
				_ = near.Close()
				continue
			}
			opened.Add(1)
			go func() { _, _ = io.Copy(far, near); _ = far.Close() }()
			go func() { _, _ = io.Copy(near, far); _ = near.Close() }()
		}
	}()
	return l.Addr().(*net.TCPAddr).Port, opened
}

func TestABoxBehindARouterCallsOverTheOpenConnection(t *testing.T) {
	t.Parallel()
	f := siptest.New(t, siptest.Options{})
	f.Grant(4)
	p := newPhone(t, Options{}, f)
	a := f.HomeAccount("box")
	var opened *atomic.Int32
	a.Port, opened = router(t, f.TCPPort())
	if err := p.Configure(t.Context(), voice.Config{Trunks: []voice.Account{a}}); err != nil {
		t.Fatal(err)
	}
	waitRegistered(t, p)
	first := f.Registers()
	soon(t, "second registration", func() bool { return f.Registers() > first })
	out, err := f.Call(ctxFor(t), voicetest.Call{From: "037000001", To: "037000000"})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case o := <-p.Incoming():
		if o.From().Number != "037000001" {
			t.Fatal(o.From())
		}
		if _, err := o.Answer(ctxFor(t)); err != nil {
			t.Fatal(err)
		}
	case <-time.After(waitLong):
		t.Fatal("the call did not arrive")
	}
	if _, code, err := out.Result(ctxFor(t)); err != nil || code != 200 {
		t.Fatal(code, err)
	}
	if n := opened.Load(); n != 1 {
		t.Fatalf("%d connections", n)
	}
	f.Drop()
	soon(t, "registration after the box started anew", func() bool { return opened.Load() > 1 && f.Bindings() == 1 })
}
