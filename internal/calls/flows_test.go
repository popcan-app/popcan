package calls

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	wire "github.com/popcan-app/contracts/calls"

	"github.com/popcan-app/popcan/internal/voice"
)

type flowStep struct {
	Device  string          `json:"device"`
	Send    json.RawMessage `json:"send"`
	Receive json.RawMessage `json:"receive"`
	Close   int             `json:"close"`
}

// replay plays one conversation of the contract against the server. Ids and times differ, everything else must not.
type replay struct {
	t      *testing.T
	e      *env
	line   string
	ids    *strings.Replacer
	known  map[string]string
	ends   map[string]*deviceEnd
	legs   map[string]*pipeLeg
	answer chan struct{}
}

func (r *replay) learn(theirs, ours string) {
	r.known[theirs] = ours
	pairs := []string{`"tl_main"`, `"` + r.line + `"`}
	for a, b := range r.known {
		pairs = append(pairs, `"`+a+`"`, `"`+b+`"`)
	}
	r.ids = strings.NewReplacer(pairs...)
}

func (r *replay) server(raw json.RawMessage) wire.Message {
	r.t.Helper()
	m, err := wire.DecodeServer([]byte(r.ids.Replace(string(raw))))
	if err != nil {
		r.t.Fatal(err)
	}
	return m
}

func timeless(s wire.State) wire.State {
	some := func(ms int64) int64 { return min(ms, 1) }
	s.Calls = slices.Clone(s.Calls)
	for i := range s.Calls {
		c := &s.Calls[i]
		c.Started, c.Answered, c.Until, c.Ended = some(c.Started), some(c.Answered), some(c.Until), some(c.Ended)
	}
	return s
}

// before brings the server to the first state of a flow.
func (r *replay) before(first wire.State) {
	r.t.Helper()
	r.e.svc.mu.Lock()
	for _, w := range first.Waits {
		r.e.svc.waits = append(r.e.svc.waits, &openWait{Wait: w})
	}
	r.e.svc.mu.Unlock()
	for _, c := range first.Calls {
		r.e.clock.Add(1)
		if c.By != nil && c.By.Kind == wire.ByAgent {
			live := r.e.svc.newCall(r.line, "+14155550123", "in", "active")
			live.answered, live.wait, live.by = r.e.svc.now(), c.Wait, "agent"
			live.holder = holder{kind: wire.ByAgent, name: c.By.Name, task: c.By.Task, site: c.By.Site}
			r.learn(c.ID, live.id)
			ours, _ := pair(voice.PCMU, voice.PCMU)
			r.e.svc.logCall(r.t.Context(), live.id, r.line, live.peer, "in", "ringing", "agent", "")
			r.e.svc.add(live)
			go func() {
				defer r.e.svc.remove(live)
				r.e.svc.bridge(context.Background(), live, ours, nil)
			}()
			continue
		}
		seen := len(r.e.svc.calls())
		r.e.phone.in <- newOffer(r.e.svc.phone.Registrations()[0].Account, caller("+14155550123"), "x")
		waitFor(r.t, "the call", func() bool { return len(r.e.svc.calls()) == seen+1 })
		for _, l := range r.e.svc.calls() {
			if l.State == wire.Ringing {
				r.learn(c.ID, l.ID)
			}
		}
		if c.State != wire.Active {
			continue
		}
		d := r.e.device(r.t, deviceA)
		d.send(wire.Answer{Req: 1, Call: r.known[c.ID], SDP: offer})
		d.reply()
		r.legs["a"] = <-r.e.soft.legs
		close(r.legs["a"].ready)
		d.wants(wire.OK{Req: 1})
		d.seesCall(wire.Active)
		_ = d.ws.CloseNow()
	}
}

func (r *replay) receive(device string, raw json.RawMessage) {
	r.t.Helper()
	d := r.ends[device]
	var head struct{ Type, Call, SDP string }
	if err := json.Unmarshal(raw, &head); err != nil {
		r.t.Fatal(err)
	}
	if head.Type == "media" {
		got, ok := d.reply().(wire.Sound)
		if !ok {
			r.t.Fatalf("got %+v instead of sound", got)
		}
		if r.known[head.Call] == "" {
			r.learn(head.Call, got.Call)
		}
		want := r.server(raw).(wire.Sound)
		if got.SDP = want.SDP; got != want {
			r.t.Fatalf("got %+v, want %+v", got, want)
		}
		r.legs[device] = <-r.e.soft.legs
		return
	}
	switch want := r.server(raw).(type) {
	case wire.State:
		if len(want.Calls) == 1 && want.Calls[0].State == wire.Active && want.Calls[0].Direction == wire.Out {
			close(r.answer)
		}
		r.sees(d, want)
	case wire.OK:
		if l := r.legs[device]; l != nil && !isDone(l.ready) {
			close(l.ready)
		}
		d.wants(want)
	case wire.Error:
		if want.Code == wire.CodeSound {
			_ = r.legs[device].Hangup(r.t.Context())
		}
		d.wants(want)
	case wire.Caption:
		r.e.svc.caption(r.e.svc.find(want.Call), want.Text, "")
		d.wants(want)
	case wire.Welcome:
		got, ok := d.reply().(wire.Welcome)
		if got.Time = want.Time; !ok || !reflect.DeepEqual(got, want) {
			r.t.Fatalf("got %+v, want %+v", got, want)
		}
	default:
		r.t.Fatalf("no idea how to receive %s", raw)
	}
}

func (r *replay) sees(d *deviceEnd, want wire.State) {
	r.t.Helper()
	want = timeless(want)
	defer func() {
		if r.t.Failed() {
			d.mu.Lock()
			defer d.mu.Unlock()
			r.t.Logf("want %+v", want)
			for _, s := range d.states {
				r.t.Logf("seen %+v", timeless(s))
			}
		}
	}()
	d.sees("what the contract says", func(s wire.State) bool { return reflect.DeepEqual(timeless(s), want) })
}

func TestTheConversationsOfTheContract(t *testing.T) {
	t.Parallel()
	var doc struct {
		Flows []struct {
			Name  string
			Steps []flowStep
		}
	}
	if err := json.Unmarshal(wire.Flows(), &doc); err != nil || len(doc.Flows) == 0 {
		t.Fatal(err)
	}
	for _, flow := range doc.Flows {
		t.Run(flow.Name, func(t *testing.T) {
			t.Parallel()
			e := setupHTTP(t)
			e.steady()
			e.svc.names = func(context.Context) map[string]string { return map[string]string{"+14155550123": "Anna Example"} }
			e.soft.slow = true
			e.svc.endedKeep = 300 * time.Millisecond
			r := &replay{t: t, e: e, line: e.trunk(t, SipTrunkInput{}).Line, known: map[string]string{}, ends: map[string]*deviceEnd{}, legs: map[string]*pipeLeg{}, answer: make(chan struct{})}
			r.learn("tl_main", r.line)
			e.phone.onDial = func(ctx context.Context, _ voice.DialRequest) (voice.Leg, error) {
				select {
				case <-r.answer:
				case <-ctx.Done():
					return nil, ctx.Err()
				}
				ours, _ := pair(voice.PCMU, voice.PCMU)
				return ours, nil
			}
			var states []string
			for _, s := range flow.Steps {
				if strings.Contains(string(s.Receive), `"state"`) {
					states = append(states, string(s.Receive))
				}
				if strings.Contains(string(s.Receive), `"lost"`) {
					e.svc.returnWait = 200 * time.Millisecond
				}
			}
			var first wire.State
			if err := json.Unmarshal([]byte(r.ids.Replace(states[0])), &first); err != nil {
				t.Fatal(err)
			}
			r.before(first)
			for i, s := range flow.Steps {
				t.Logf("step %d", i)
				switch {
				case s.Send != nil:
					if strings.Contains(string(s.Send), `"hello"`) {
						r.ends[s.Device] = e.connect(t)
					}
					r.ends[s.Device].raw(r.ids.Replace(string(s.Send)))
				case s.Receive != nil:
					r.receive(s.Device, s.Receive)
				case s.Close == 1006:
					_ = r.ends[s.Device].ws.CloseNow()
					if slices.ContainsFunc(flow.Steps[i:], func(s flowStep) bool { return strings.Contains(string(s.Receive), `"reconnecting"`) }) {
						_ = r.legs[s.Device].Hangup(t.Context())
					}
				default:
					r.ends[s.Device].closes(s.Close)
				}
			}
			for name, d := range r.ends {
				if len(d.replies) != 0 {
					t.Errorf("%s got more than the contract says: %+v", name, <-d.replies)
				}
			}
		})
	}
}

func TestEveryRequestOfTheContractGetsOneAnswer(t *testing.T) {
	t.Parallel()
	var doc struct {
		Device []struct {
			Name    string
			Message json.RawMessage
		}
	}
	if err := json.Unmarshal(wire.Examples(), &doc); err != nil || len(doc.Device) == 0 {
		t.Fatal(err)
	}
	e := setupHTTP(t)
	d := e.device(t, deviceA)
	for _, m := range doc.Device {
		req := wire.RequestOf(m.Message)
		if req == 0 {
			continue
		}
		d.raw(string(m.Message))
		if got, ok := d.reply().(wire.Error); !ok || got.Req != req {
			t.Errorf("%s: %+v", m.Name, got)
		}
	}
	if len(d.replies) != 0 {
		t.Fatalf("one answer too many: %+v", <-d.replies)
	}
}
