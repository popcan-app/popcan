package remote

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/netip"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/machines/link"
	"github.com/popcan-app/popcan/internal/machines/machinetest"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

func TestMain(m *testing.M) {
	runtime.GOMAXPROCS(2)
	m.Run()
}

// helper is a machine that does what it is told, with a fake phone. Its faults are set by the test.
type helper struct {
	t *testing.T
	// w is only there for a machine behind the real tunnel.
	w     *machinetest.World
	net   wire.Net
	phone devices.Full
	fake  *fake.Provider

	mu     sync.Mutex
	orders map[string]chan wire.Report
	given  []wire.Order
	asked  []wire.Question
	// before may answer an order or a question in place of the machine; after runs when the work is done and not yet told.
	before func(kind wire.Kind) *wire.Answer
	after  func(kind wire.Kind)
	raw    func(path string) string
	term   int64
	place  int64
	// speed is how many ask for the speed at the moment, together when all are there.
	speed    atomic.Int64
	together chan struct{}
}

var address = wire.Main.Next()

var settings = wire.PhoneSettings{Image: "ghcr.io/popcan-app/device:16", CA: "certificate"}

// newHelper is behind a line without WireGuard, which is slow under the race detector.
func newHelper(t *testing.T) (*helper, *Provider) {
	t.Helper()
	l := &loop{at: map[netip.AddrPort]string{}}
	return helperOn(t, nil, l, l)
}

func newDistant(t *testing.T) (*helper, *Provider) {
	t.Helper()
	w := machinetest.New(t)
	return helperOn(t, w, w.Main, w.Helper)
}

// loop is a line on this machine.
type loop struct {
	mu sync.Mutex
	at map[netip.AddrPort]string
	// lose is how many of the next connections fail.
	lose int
}

func (l *loop) Dial(ctx context.Context, to netip.AddrPort) (net.Conn, error) {
	l.mu.Lock()
	at := l.at[to]
	if l.lose > 0 {
		l.lose--
		at = ""
	}
	l.mu.Unlock()
	return (&net.Dialer{}).DialContext(ctx, "tcp", at)
}

func (l *loop) Listen(at netip.AddrPort) (net.Listener, error) {
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.at[at] = ln.Addr().String()
	return ln, nil
}

func helperOn(t *testing.T, w *machinetest.World, main, side wire.Net) (*helper, *Provider) {
	t.Helper()
	h := &helper{t: t, w: w, net: side, fake: fake.New(nil), orders: map[string]chan wire.Report{}, term: 1, place: 1, together: make(chan struct{})}
	h.phone = devices.Fill(h.fake)
	t.Cleanup(func() { _ = h.fake.Close() })
	h.serve()
	p := New(Options{
		Net: main, Address: address, Term: func() wire.Term { return wire.Term{Number: 1} }, Placement: func() int64 { return 1 },
		Settings: func(context.Context, string) wire.PhoneSettings { return settings },
	})
	t.Cleanup(func() { _ = p.Close() })
	return h, p
}

func (h *helper) serve() {
	h.t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+wire.OrdersPath, h.order)
	mux.HandleFunc("GET "+wire.OrdersPath+"/{id}", h.report)
	mux.HandleFunc("POST "+wire.AskPath, h.ask)
	mux.HandleFunc("GET "+wire.EventsPath, h.events)
	mux.HandleFunc("GET "+wire.FactsPath, func(w http.ResponseWriter, _ *http.Request) {
		say(w, http.StatusOK, wire.Facts{Protocol: wire.Protocol, Version: "1", Arch: "arm64", Disk: 100, DiskFree: 40})
	})
	mux.HandleFunc("GET "+wire.SpeedPath, func(w http.ResponseWriter, r *http.Request) {
		if h.speed.Add(1) == link.CopyStreams {
			close(h.together)
		}
		select {
		case <-h.together:
			_, _ = w.Write(make([]byte, 1<<20))
		case <-r.Context().Done():
		}
	})
	outer := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.mu.Lock()
		raw := h.raw
		h.mu.Unlock()
		if raw != nil {
			if text := raw(r.URL.Path); text != "" {
				w.WriteHeader(map[bool]int{true: http.StatusAccepted, false: http.StatusOK}[r.Method == http.MethodPost && r.URL.Path == wire.OrdersPath])
				_, _ = w.Write([]byte(text))
				return
			}
		}
		mux.ServeHTTP(w, r)
	})
	at := func(port uint16) net.Listener {
		l, err := h.net.Listen(netip.AddrPortFrom(address, port))
		if err != nil {
			h.t.Fatal(err)
		}
		return l
	}
	srv := &http.Server{Handler: outer, ReadHeaderTimeout: time.Minute}
	orders, phone := at(wire.PortOrders), at(wire.PortPhone)
	go func() { _ = srv.Serve(orders) }()
	go h.splice(phone)
	h.t.Cleanup(func() { _, _ = srv.Close(), phone.Close() })
}

func (h *helper) splice(l net.Listener) {
	for {
		c, err := l.Accept()
		if err != nil {
			return
		}
		go func() {
			defer c.Close()
			d, err := h.fake.Get(context.Background(), "phone")
			if err != nil || d.Endpoint == "" {
				return
			}
			to, err := (&net.Dialer{}).Dial("tcp", strings.TrimPrefix(d.Endpoint, "http://"))
			if err != nil {
				return
			}
			defer to.Close()
			go func() {
				_, _ = io.Copy(to, c)
				_ = to.Close()
			}()
			_, _ = io.Copy(c, to)
		}()
	}
}

func say(w http.ResponseWriter, status int, v any) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (h *helper) order(w http.ResponseWriter, r *http.Request) {
	var o wire.Order
	if err := wire.Decode(r.Body, wire.MaxMessage, &o); err != nil {
		say(w, http.StatusConflict, wire.Refuse(err))
		return
	}
	h.mu.Lock()
	refuse := error(nil)
	switch {
	case o.Protocol != wire.Protocol:
		refuse = wire.ErrProtocol
	case o.Term.Number < h.term:
		refuse = wire.ErrTerm
	case o.Placement < h.place:
		refuse = wire.ErrPlacement
	}
	done, known := h.orders[o.ID]
	if refuse == nil && !known {
		done = make(chan wire.Report, 1)
		h.orders[o.ID] = done
		h.given = append(h.given, o)
	}
	before, after := h.before, h.after
	h.mu.Unlock()
	if refuse != nil {
		say(w, http.StatusConflict, wire.Refuse(refuse))
		return
	}
	if !known {
		go func() {
			var a wire.Answer
			if before != nil {
				if b := before(o.Kind); b != nil {
					a = *b
					state := wire.Done
					if a.Refusal != nil && a.Refusal.Code == "unknown" {
						state = wire.Cut
					}
					done <- wire.Report{ID: o.ID, State: state, Answer: a}
					return
				}
			}
			a = h.work(o)
			if after != nil {
				after(o.Kind)
			}
			done <- wire.Report{ID: o.ID, State: wire.Done, Answer: a}
		}()
	}
	say(w, http.StatusAccepted, wire.Report{ID: o.ID, State: wire.Running})
}

func (h *helper) report(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	h.mu.Lock()
	done, ok := h.orders[id]
	h.mu.Unlock()
	if !ok {
		say(w, http.StatusNotFound, wire.Refuse(wire.ErrOrder))
		return
	}
	wait, err := time.ParseDuration(r.URL.Query().Get("wait"))
	if err != nil || wait > wire.MaxWait {
		say(w, http.StatusConflict, wire.Refuse(wire.ErrMessage))
		return
	}
	select {
	case rep := <-done:
		done <- rep
		say(w, http.StatusOK, rep)
	case <-time.After(wait):
		say(w, http.StatusOK, wire.Report{ID: id, State: wire.Running, Progress: &devices.Fetched{Bytes: 5, Total: 20}})
	case <-r.Context().Done():
	}
}

func (h *helper) work(o wire.Order) wire.Answer {
	args, err := o.Read()
	if err != nil {
		return wire.Say(nil, err)
	}
	ctx, a, d := context.Background(), args.(wire.Phone), h.phone
	switch o.Kind {
	case wire.PhoneCreate:
		return wire.Say(d.Create(ctx, *a.Spec))
	case wire.PhoneStart:
		return wire.Say(nil, d.Start(ctx, a.ID))
	case wire.PhoneStop:
		return wire.Say(nil, d.Stop(ctx, a.ID))
	case wire.PhoneDelete:
		return wire.Say(nil, d.Delete(ctx, a.ID))
	case wire.PhoneResources:
		return wire.Say(nil, d.Update(ctx, a.ID, *a.Resources))
	case wire.PhoneFetch:
		return wire.Say(nil, d.FetchImage(ctx, nil))
	case wire.PhonePull:
		return wire.Say(d.PullImage(ctx, a.ID, func(devices.Fetched) {}))
	case wire.PhoneImage:
		return wire.Say(d.UpdateImage(ctx, a.ID, a.Image))
	case wire.PhoneImageRemove:
		return wire.Say(nil, d.RemoveImage(ctx, a.Image))
	case wire.PhoneSidecarPull:
		return wire.Say(nil, d.PullSidecar(ctx))
	case wire.PhoneSidecar:
		return wire.Say(d.UpdateSidecar(ctx, a.ID))
	case wire.PhoneToken:
		return wire.Say(nil, d.WriteToken(ctx, a.ID, a.Token))
	case wire.PhoneCopy:
		return wire.Say(d.CreateSnapshot(ctx, a.ID, a.Name, a.Peer))
	case wire.PhoneCopyRemove:
		return wire.Say(nil, d.DeleteSnapshot(ctx, a.ID, a.Snapshot))
	case wire.PhoneFit:
		r, err := h.fake.FitData(ctx, a.ID, *a.Fit)
		if r.Error != "" {
			err = nil
		}
		return wire.Say(r, err)
	case wire.PhoneRestore:
		return wire.Say(nil, d.RestoreSnapshot(ctx, a.ID, a.Snapshot))
	}
	return wire.Say(nil, wire.ErrMessage)
}

func (h *helper) ask(w http.ResponseWriter, r *http.Request) {
	var q wire.Question
	if err := wire.Decode(r.Body, wire.MaxMessage, &q); err != nil {
		say(w, http.StatusConflict, wire.Refuse(err))
		return
	}
	h.mu.Lock()
	h.asked = append(h.asked, q)
	before := h.before
	h.mu.Unlock()
	if before != nil {
		if a := before(q.Kind); a != nil {
			say(w, http.StatusOK, a)
			return
		}
	}
	ctx, d, id := r.Context(), h.phone, q.Phone.ID
	var a wire.Answer
	switch q.Kind {
	case wire.AskPhone:
		a = wire.Say(d.Get(ctx, id))
	case wire.AskPhones:
		a = wire.Say(d.List(ctx))
	case wire.AskData:
		a = wire.Say(d.DataID(ctx, id))
	case wire.AskCopies:
		a = wire.Say(d.ListSnapshots(ctx, id))
	case wire.AskHasImage:
		a = wire.Say(d.HasImage(ctx))
	case wire.AskStale:
		a = wire.Say(d.Stale(ctx, id))
	case wire.AskFault:
		a = wire.Say(d.Fault(ctx, id))
	case wire.AskSize:
		a = wire.Say(d.DataUsage(ctx, id))
	case wire.AskDisk:
		a = wire.Say(d.DiskUsage(ctx, q.Phone.Keep))
	case wire.AskEgress:
		a = wire.Say(d.EgressAddr(ctx))
	}
	say(w, http.StatusOK, a)
}

func (h *helper) events(w http.ResponseWriter, r *http.Request) {
	ch, err := h.phone.Events(r.Context())
	if err != nil {
		return
	}
	w.WriteHeader(http.StatusOK)
	_ = http.NewResponseController(w).Flush()
	for e := range ch {
		_ = json.NewEncoder(w).Encode(wire.Event{Phone: &e})
		_ = http.NewResponseController(w).Flush()
	}
}

func (h *helper) set(f func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	f()
}

func (h *helper) count(kind wire.Kind) (n int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, o := range h.given {
		if o.Kind == kind {
			n++
		}
	}
	return n
}

func (h *helper) spec() devices.Spec {
	return devices.Spec{ID: "phone", Name: "Phone", Kind: devices.Phone, SidecarToken: strings.Repeat("k", 40)}
}

func (h *helper) answers(kind wire.Kind, text string) {
	h.set(func() {
		h.before = func(k wire.Kind) *wire.Answer {
			if k == kind {
				return &wire.Answer{Result: json.RawMessage(text)}
			}
			return nil
		}
	})
}

func (h *helper) refuses(err error) {
	h.set(func() { h.before = func(wire.Kind) *wire.Answer { return new(wire.Say(nil, err)) } })
}
