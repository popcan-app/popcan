package sipua

import (
	"io"
	"net"
	"strconv"
	"testing"
	"time"

	"github.com/emiago/sipgo/sip"

	"github.com/popcan-app/popcan/internal/voice"
	"github.com/popcan-app/popcan/internal/voice/sipua/siptest"
	"github.com/popcan-app/popcan/internal/voice/voicetest"
)

// translate stands between the phone and its server as a router does: the server sees another address than the phone's own.
func translate(t *testing.T, to int) int {
	t.Helper()
	var lc net.ListenConfig
	l, err := lc.Listen(t.Context(), "tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			in, err := l.Accept()
			if err != nil {
				return
			}
			out, err := (&net.Dialer{}).DialContext(t.Context(), "tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(to)))
			if err != nil {
				_ = in.Close()
				continue
			}
			for _, way := range [][2]net.Conn{{in, out}, {out, in}} {
				go func() {
					_, _ = io.Copy(way[0], way[1])
					_ = way[0].Close()
					_ = way[1].Close()
				}()
			}
		}
	}()
	return l.Addr().(*net.TCPAddr).Port
}

func TestAServerIsToldTheAddressItSees(t *testing.T) {
	t.Parallel()
	for name, o := range map[string]siptest.Options{
		"several contacts":        {Keeps: true},
		"one contact at all":      {OneContact: 403},
		"one contact and request": {OneContact: 503, OneHeader: 400},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := siptest.New(t, o)
			c := f.SecureConfig()
			c.Trunks[0].Port = translate(t, f.TLSPort())
			p := newPhone(t, Options{}, f)
			if err := p.Configure(t.Context(), c); err != nil {
				t.Fatal(err)
			}
			for range 3 {
				waitRegistered(t, p)
				contact, source := f.Bound()
				if contact != source || f.Bindings() != 1 {
					t.Fatalf("the server is asked to call %s and sees %s, %d contacts", contact, source, f.Bindings())
				}
				if p.Registrations()[0].Unseen {
					t.Fatal("the server said the address and the line says it did not")
				}
				if _, err := f.Call(ctxFor(t), voicetest.Call{From: "+15550100", To: "+15550199"}); err != nil {
					t.Fatal(err)
				}
				select {
				case o := <-p.Incoming():
					_ = o.Reject(t.Context(), voice.RejectBusy)
				case <-time.After(waitLong):
					t.Fatal("the call did not arrive")
				}
				f.Drop()
				soon(t, "new contact", func() bool { now, at := f.Bound(); return now != contact && now == at })
			}
		})
	}
}

func TestARefreshKeepsTheLearnedAddress(t *testing.T) {
	t.Parallel()
	f := siptest.New(t, siptest.Options{Keeps: true})
	f.Grant(4)
	c := f.SecureConfig()
	c.Trunks[0].Port = translate(t, f.TLSPort())
	p := newPhone(t, Options{}, f)
	if err := p.Configure(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	waitRegistered(t, p)
	was, before := f.Registers(), ours(f)
	soon(t, "refresh", func() bool { return f.Registers() > was })
	waitRegistered(t, p)
	if now := ours(f); len(now) != 1 || now[0] != before[0] || f.Registers() != was+1 {
		t.Fatalf("%v, before %v, %d registrations", now, before, f.Registers()-was)
	}
}

func TestWhatAServerSaysOfTheAddress(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		transport voice.Transport
		host      string
		params    map[string]string
		want      string
		again     bool
		unseen    bool
	}{
		"both":             {voice.TLS, "10.0.0.5", map[string]string{"received": "192.0.2.4", "rport": "4711"}, "192.0.2.4:4711", true, false},
		"nothing new":      {voice.TLS, "10.0.0.5", map[string]string{"received": "10.0.0.5", "rport": "5000"}, "10.0.0.5:5000", false, false},
		"only the port":    {voice.TCP, "10.0.0.5", map[string]string{"rport": "4711"}, "10.0.0.5:4711", true, false},
		"nothing":          {voice.TLS, "10.0.0.5", map[string]string{"rport": ""}, "10.0.0.5:5000", false, true},
		"only the address": {voice.TCP, "10.0.0.5", map[string]string{"received": "192.0.2.4"}, "10.0.0.5:5000", false, true},
		"no address":       {voice.TLS, "10.0.0.5", map[string]string{"received": "0.0.0.0", "rport": "4711"}, "10.0.0.5:5000", false, true},
		"a name":           {voice.TLS, "10.0.0.5", map[string]string{"received": "far.example", "rport": "4711"}, "10.0.0.5:5000", false, true},
		"bad port":         {voice.TLS, "10.0.0.5", map[string]string{"received": "192.0.2.4", "rport": "70000"}, "10.0.0.5:5000", false, true},
		"udp":              {voice.UDP, "10.0.0.5", map[string]string{"received": "192.0.2.4", "rport": "4711"}, "192.0.2.4:4711", true, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tr := &trunk{acc: voice.Account{Transport: c.transport}, contactHost: "10.0.0.5", contactPort: 5000}
			res := sip.NewResponse(200, "OK")
			via := &sip.ViaHeader{ProtocolName: "SIP", ProtocolVersion: "2.0", Transport: "TLS", Host: c.host, Port: 5000, Params: sip.NewParams()}
			for k, v := range c.params {
				via.Params.Add(k, v)
			}
			res.AppendHeader(via)
			again := tr.learnPublic(res)
			got := net.JoinHostPort(tr.contactHost, strconv.Itoa(tr.contactPort))
			if again != c.again || got != c.want || tr.unseen != c.unseen {
				t.Fatalf("%s, again %v, unseen %v", got, again, tr.unseen)
			}
		})
	}
}
