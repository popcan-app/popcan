package telephonytest

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/telephony"
)

type Sent struct {
	From, To, Text string
}

type Env struct {
	Provider    telephony.Provider
	Cred        telephony.Credentials
	Bad         telephony.Credentials
	Number      string
	Inbound     func(from, to, text string, at time.Time) telephony.Request
	Sent        func() []Sent
	Now         time.Time
	Timestamped bool
	Seed        func(m telephony.Message)
}

func one(t *testing.T, evs []telephony.Event) telephony.Message {
	t.Helper()
	if len(evs) != 1 || evs[0].Message == nil {
		t.Fatalf("events: %+v", evs)
	}
	return *evs[0].Message
}

func Run(t *testing.T, factory func(t *testing.T) Env) {
	ctx := context.Background()
	t.Run("Numbers", func(t *testing.T) {
		e := factory(t)
		nums, err := e.Provider.Numbers(ctx, e.Cred)
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(nums, func(n telephony.Number) bool { return n.Number == e.Number })
		if i < 0 || !slices.Contains(nums[i].Caps, telephony.CapSMS) {
			t.Fatalf("numbers: %+v", nums)
		}
		if _, err := e.Provider.Numbers(ctx, e.Bad); !errors.Is(err, telephony.ErrAuth) {
			t.Fatalf("bad credentials: %v", err)
		}
		if _, err := e.Provider.Numbers(ctx, telephony.Credentials{}); !errors.Is(err, telephony.ErrAuth) {
			t.Fatalf("empty credentials: %v", err)
		}
	})
	t.Run("Send", func(t *testing.T) {
		e := factory(t)
		m, err := e.Provider.Send(ctx, e.Cred, e.Number, "+1 555 0142", "Yes! 19:00 at Café Example.")
		if err != nil {
			t.Fatal(err)
		}
		if m.Direction != telephony.Out || m.To != "+15550142" || m.Text != "Yes! 19:00 at Café Example." {
			t.Fatalf("message: %+v", m)
		}
		sent := e.Sent()
		if len(sent) != 1 || telephony.Normalize(sent[0].To) != "+15550142" || sent[0].Text != m.Text {
			t.Fatalf("provider got %+v", sent)
		}
		if _, err := e.Provider.Send(ctx, e.Bad, e.Number, "+15550142", "x"); !errors.Is(err, telephony.ErrAuth) {
			t.Fatalf("bad credentials: %v", err)
		}
		for name, c := range map[string][2]string{
			"empty":    {"+15550142", ""},
			"too long": {"+15550142", strings.Repeat("a", telephony.MaxText+1)},
			"bad to":   {"not a number", "x"},
		} {
			if _, err := e.Provider.Send(ctx, e.Cred, e.Number, c[0], c[1]); !errors.Is(err, telephony.ErrInvalid) {
				t.Errorf("%s: %v", name, err)
			}
		}
		if len(e.Sent()) != 1 {
			t.Fatal("invalid sends reached the provider")
		}
	})
	t.Run("Inbound", func(t *testing.T) {
		e := factory(t)
		req := e.Inbound("+1 555 0150", e.Number, "Your Greenleaf code is 739 204.", e.Now)
		evs, reply, err := e.Provider.Webhook(ctx, e.Cred, req, e.Now)
		if err != nil {
			t.Fatal(err)
		}
		if reply.Status < 200 || reply.Status > 299 {
			t.Fatalf("reply %d", reply.Status)
		}
		m := one(t, evs)
		if m.Direction != telephony.In || m.From != "+15550150" || m.To != e.Number || m.Text != "Your Greenleaf code is 739 204." || m.RemoteID == "" {
			t.Fatalf("message: %+v", m)
		}
		again, _, err := e.Provider.Webhook(ctx, e.Cred, e.Inbound("+1 555 0150", e.Number, "Your Greenleaf code is 739 204.", e.Now), e.Now)
		if err != nil || one(t, again).RemoteID == "" {
			t.Fatalf("second delivery: %v", err)
		}
	})
	t.Run("InboundAttacks", func(t *testing.T) {
		e := factory(t)
		valid := func() telephony.Request { return e.Inbound("+15550150", e.Number, "code 739204", e.Now) }
		tamper := func(r telephony.Request) telephony.Request {
			r.Body = bytes.Replace(r.Body, []byte("739204"), []byte("000000"), 1)
			return r
		}
		strip := func(r telephony.Request) telephony.Request {
			h := http.Header{}
			for k, v := range r.Header {
				if strings.EqualFold(k, "Content-Type") {
					h[k] = v
				}
			}
			r.Header = h
			return r
		}
		cases := map[string]struct {
			req  telephony.Request
			cred telephony.Credentials
			now  time.Time
		}{
			"tampered body": {tamper(valid()), e.Cred, e.Now},
			"no signature":  {strip(valid()), e.Cred, e.Now},
			"wrong secret":  {valid(), e.Bad, e.Now},
			"empty secret":  {valid(), telephony.Credentials{}, e.Now},
			"garbage":       {telephony.Request{Method: http.MethodPost, URL: valid().URL, Header: valid().Header, Body: []byte("\x00{]garbage")}, e.Cred, e.Now},
			"oversized":     {telephony.Request{Method: http.MethodPost, URL: valid().URL, Header: valid().Header, Body: bytes.Repeat([]byte("a"), 1<<20)}, e.Cred, e.Now},
		}
		if e.Timestamped {
			cases["replayed later"] = struct {
				req  telephony.Request
				cred telephony.Credentials
				now  time.Time
			}{valid(), e.Cred, e.Now.Add(time.Hour)}
		}
		for name, c := range cases {
			evs, _, err := e.Provider.Webhook(ctx, c.cred, c.req, c.now)
			if err == nil || len(evs) != 0 {
				t.Errorf("%s: accepted (%d events)", name, len(evs))
			}
			if err != nil && !errors.Is(err, telephony.ErrSignature) && !errors.Is(err, telephony.ErrMalformed) {
				t.Errorf("%s: unexpected error %v", name, err)
			}
		}
	})
	t.Run("InboundCaps", func(t *testing.T) {
		e := factory(t)
		long := strings.Repeat("я", telephony.MaxText+100) + "\u202e\x00"
		evs, _, err := e.Provider.Webhook(ctx, e.Cred, e.Inbound("+15550150", e.Number, long, e.Now), e.Now)
		if err != nil {
			t.Fatal(err)
		}
		m := one(t, evs)
		if n := len([]rune(m.Text)); n > telephony.MaxText || strings.ContainsAny(m.Text, "\u202e\x00") {
			t.Fatalf("text not capped: %d runes", n)
		}
	})
	t.Run("Poll", func(t *testing.T) {
		e := factory(t)
		p, ok := e.Provider.(telephony.Poller)
		if !ok {
			t.Skip("provider does not poll")
		}
		e.Seed(telephony.Message{RemoteID: "r1", From: "+15550150", To: e.Number, Text: "first", At: e.Now.Add(-time.Hour), Direction: telephony.In})
		e.Seed(telephony.Message{RemoteID: "r2", From: e.Number, To: "+15550150", Text: "outgoing", At: e.Now.Add(-time.Hour), Direction: telephony.Out})
		got, err := p.Poll(ctx, e.Cred, e.Number, e.Now.Add(-2*time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 || got[0].RemoteID != "r1" || got[0].Direction != telephony.In || got[0].To != e.Number || got[0].From != "+15550150" {
			t.Fatalf("poll: %+v", got)
		}
		if _, err := p.Poll(ctx, e.Bad, e.Number, e.Now); !errors.Is(err, telephony.ErrAuth) {
			t.Fatalf("bad credentials: %v", err)
		}
	})
}
