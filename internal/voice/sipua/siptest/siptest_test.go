package siptest

import (
	"bytes"
	"context"
	"crypto/tls"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/voice"
	"github.com/popcan-app/popcan/internal/voice/voicetest"
)

func ctx(t *testing.T) context.Context {
	t.Helper()
	c, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	t.Cleanup(cancel)
	return c
}

func TestRegistrar(t *testing.T) {
	reg := New(t, Options{})
	dev := New(t, Options{})
	cases := []struct {
		name, user, pass string
		code             int
	}{
		{"wrong password", User, "nope", 403},
		{"wrong user", "mallory", Password, 403},
		{"good", User, Password, 200},
	}
	for _, c := range cases {
		r, err := dev.Register(ctx(t), Registration{Port: reg.UDPPort(), AOR: "a", User: c.user, Password: c.pass})
		if err != nil || r.Code != c.code {
			t.Errorf("%s: %d %v", c.name, r.Code, err)
		}
	}
	if reg.Bindings() != 1 || reg.Registers() != 1 || reg.Token() == "" {
		t.Fatalf("bindings %d registers %d", reg.Bindings(), reg.Registers())
	}
}

func TestCallBetweenProviders(t *testing.T) {
	cases := []struct {
		name   string
		secure bool
	}{{"plain", false}, {"tls and srtp", true}}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cert, pool := Cert(t)
			shared := Options{Certificate: &cert, ClientTLS: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}}
			reg, dev := New(t, shared), New(t, shared)
			port, transport := reg.UDPPort(), "UDP"
			if c.secure {
				port, transport = reg.TLSPort(), "TLS"
			}
			if r, err := dev.Register(ctx(t), Registration{Port: port, AOR: "a", User: User, Password: Password, Transport: transport}); err != nil || r.Code != 200 {
				t.Fatalf("register %d %v", r.Code, err)
			}
			out, err := reg.Call(ctx(t), voicetest.Call{From: "+15550100", To: "+15550199"})
			if err != nil {
				t.Fatal(err)
			}
			in, err := dev.NextDial(ctx(t))
			if err != nil {
				t.Fatal(err)
			}
			if in.From() != "+15550100" {
				t.Fatalf("from %q", in.From())
			}
			b, err := in.Answer(ctx(t))
			if err != nil {
				t.Fatal(err)
			}
			a, code, err := out.Result(ctx(t))
			if err != nil || code != 200 {
				t.Fatalf("result %d %v", code, err)
			}
			flow(t, a, b, 0x21)
			flow(t, b, a, 0x22)
			if err := a.SendDTMF(ctx(t), '4'); err != nil {
				t.Fatal(err)
			}
			select {
			case d := <-b.DTMF():
				if d != '4' {
					t.Fatalf("digit %q", d)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("no digit")
			}
			if err := a.Hangup(ctx(t)); err != nil {
				t.Fatal(err)
			}
			select {
			case <-b.Done():
			case <-time.After(10 * time.Second):
				t.Fatal("bye not seen")
			}
		})
	}
}

func flow(t *testing.T, w, r voicetest.Leg, v byte) {
	t.Helper()
	want := bytes.Repeat([]byte{v}, voice.FrameSamples)
	c := ctx(t)
	for {
		if err := w.WriteFrame(want); err != nil {
			t.Fatal(err)
		}
		rc, cancel := context.WithTimeout(c, 100*time.Millisecond)
		f, err := r.ReadFrame(rc)
		cancel()
		if err == nil && bytes.Equal(f, want) {
			return
		}
		if c.Err() != nil {
			t.Fatal("frames did not flow")
		}
	}
}

func TestSDP(t *testing.T) {
	key := newKey()
	cases := []struct {
		name string
		body []byte
		ok   bool
		te   int
	}{
		{"offer", buildSDP(4000, protoSAVP, []format{{voice.PCMA, 8}, {voice.PCMU, 0}}, offerTE, key, 1), true, offerTE},
		{"no te", buildSDP(4000, protoAVP, []format{{voice.PCMU, 0}}, -1, nil, 0), true, -1},
		{"no g711", []byte("v=0\r\no=- 1 1 IN IP4 127.0.0.1\r\ns=-\r\nc=IN IP4 127.0.0.1\r\nt=0 0\r\nm=audio 4000 RTP/AVP 18\r\n"), false, 0},
		{"garbage", []byte("nope"), false, 0},
	}
	for _, c := range cases {
		m, err := parseSDP(c.body)
		if (err == nil) != c.ok {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if c.ok && (m.te != c.te || m.remote.Port() != 4000) {
			t.Errorf("%s: %+v", c.name, m)
		}
	}
	m, _ := parseSDP(cases[0].body)
	if !bytes.Equal(m.key, key) || m.audio[0].codec != voice.PCMA {
		t.Fatal("offer round trip")
	}
	for _, d := range "0123456789*#ABCD" {
		ev, ok := eventOf(d)
		if !ok || digitOf(ev) != d {
			t.Fatalf("digit %q", d)
		}
	}
}
