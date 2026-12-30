package helper

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

const (
	maxSplices  = 256
	dialWait    = 10 * time.Second
	egressEvery = 30 * time.Second
	egressRetry = 2 * time.Second
)

// Run serves the main machine until ctx ends or the machine leaves: ErrNotJoined, ErrLeft.
func Run(ctx context.Context, o Options) error {
	h, err := Load(o)
	if err != nil {
		return err
	}
	defer h.Close()
	return h.serve(ctx)
}

func (h *Helper) serve(ctx context.Context) error {
	line, err := h.line()
	if err != nil {
		return err
	}
	tun, err := h.o.Open(ctx, line)
	if err != nil {
		return err
	}
	defer func() { _ = tun.Close() }()
	h.mu.Lock()
	h.tunnel = tun
	machine := h.bond.Joined.Machine
	h.mu.Unlock()
	if h.o.Apps != nil {
		if err := h.o.Apps.Belong(machine); err != nil {
			return err
		}
	}

	orders, err := tun.Listen(netip.AddrPortFrom(line.Address, wire.PortOrders))
	if err != nil {
		return err
	}
	phone, err := tun.Listen(netip.AddrPortFrom(line.Address, wire.PortPhone))
	if err != nil {
		_ = orders.Close()
		return err
	}
	out, err := tun.Listen(netip.AddrPortFrom(line.Address, wire.PortPublic))
	if err != nil {
		_, _ = orders.Close(), phone.Close()
		return err
	}
	doors, err := tun.Listen(netip.AddrPortFrom(line.Address, wire.PortApps))
	if err != nil {
		_, _, _ = orders.Close(), phone.Close(), out.Close()
		return err
	}
	var shelf net.Listener
	if h.o.Shelf != nil {
		if shelf, err = tun.Listen(netip.AddrPortFrom(line.Address, wire.PortShelf)); err != nil {
			_, _, _, _ = orders.Close(), phone.Close(), out.Close(), doors.Close()
			return err
		}
	}
	ctx, stop := context.WithCancel(ctx)
	srv := &http.Server{
		Handler: h.noted(h.Handler()), ReadHeaderTimeout: dialWait, IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 8 << 10,
		BaseContext: func(net.Listener) context.Context { return ctx },
	}
	var wg sync.WaitGroup
	defer wg.Wait()
	defer func() {
		stop()
		_, _, _, _ = srv.Close(), phone.Close(), out.Close(), doors.Close()
	}()
	wg.Go(func() { _ = srv.Serve(fromMain{orders}) })
	if shelf != nil {
		keeps := &http.Server{
			Handler: h.o.Shelf, ReadHeaderTimeout: dialWait, IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 8 << 10,
			BaseContext: func(net.Listener) context.Context { return ctx },
		}
		defer func() { _ = keeps.Close() }()
		wg.Go(func() { _ = keeps.Serve(fromMain{shelf}) })
	}
	wg.Go(func() {
		splice(ctx, fromMain{phone}, func(ctx context.Context, _ net.Conn) (net.Conn, error) { return h.dialPhone(ctx) })
	})
	wg.Go(func() { splice(ctx, fromMain{out}, h.o.Public.Open) })
	wg.Go(func() { h.egress(ctx, tun) })
	wg.Go(func() { h.quiet(ctx) })
	wg.Go(func() { h.gone(ctx) })
	wg.Go(func() { spliceMost(ctx, fromMain{doors}, maxDoors, h.dialApp) })
	if h.o.Apps != nil {
		if a, ok := h.o.Apps.(interface {
			Through(dial func(ctx context.Context, address string) (net.Conn, error))
		}); ok {
			a.Through(h.dial)
		}
		wg.Go(func() {
			select {
			case <-ctx.Done():
			case <-h.runs:
				h.o.Apps.Run(ctx)
			}
		})
	}
	h.o.Log.Info("listening", "machine", machine)

	select {
	case <-ctx.Done():
		return nil
	case <-h.left:
	}
	t := time.NewTimer(unheard)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return nil
	case <-h.told:
		t.Reset(h.linger)
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
	case <-t.C:
	}
	return errors.Join(ErrLeft, h.forget())
}

// quiet stops the phone when the main machine said nothing for goesOn. Its data stays, and an order starts it again.
func (h *Helper) quiet(ctx context.Context) {
	t := time.NewTicker(h.quietAsk)
	defer t.Stop()
	for {
		if at, err := h.files.when(heardFile); errors.Is(err, os.ErrNotExist) {
			h.note()
		} else if err == nil && time.Since(at) >= h.goesOn {
			if err := h.halt(ctx); err != nil {
				h.o.Log.Warn("a phone nobody asks for did not stop", "err", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (h *Helper) halt(ctx context.Context) error {
	list, err := h.o.Phone.List(ctx)
	if err != nil {
		return err
	}
	for _, d := range list {
		if d.State == devices.Stopped {
			continue
		}
		h.o.Log.Warn("the main machine said nothing for a long time, so the phone stops", "device", d.ID)
		if err := h.o.Phone.Stop(ctx, d.ID); err != nil && !errors.Is(err, devices.ErrNotFound) {
			return err
		}
	}
	return nil
}

// note writes down that the main machine was heard, once an hour at most.
func (h *Helper) note() {
	if at, err := h.files.when(heardFile); err == nil && time.Since(at).Abs() < h.quietAsk {
		return
	}
	if err := h.files.put(heardFile, []byte("{}")); err != nil {
		h.o.Log.Warn("that the main machine was heard is not written down", "err", err)
	}
}

// fromMain drops whoever is not the main machine. The tunnel lets nobody else in; this holds when it ever does.
type fromMain struct{ net.Listener }

func (l fromMain) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		if at, err := netip.ParseAddrPort(c.RemoteAddr().String()); err == nil && at.Addr().Unmap() == wire.Main {
			return c, nil
		}
		_ = c.Close()
	}
}

func (h *Helper) noted(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.note()
		if last := time.Unix(0, h.heard.Swap(time.Now().UnixNano())); time.Since(last) >= h.askGone {
			h.back()
		}
		next.ServeHTTP(w, r)
	})
}

// Handler is what the main machine reaches at wire.PortOrders.
func (h *Helper) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+wire.OrdersPath, func(w http.ResponseWriter, r *http.Request) {
		var o wire.Order
		err := wire.Decode(r.Body, wire.MaxOrder, &o)
		var rep wire.Report
		if err == nil {
			rep, err = h.Take(o)
		}
		if err != nil {
			say(w, http.StatusConflict, wire.Refuse(err))
			return
		}
		say(w, http.StatusAccepted, rep)
	})
	mux.HandleFunc("GET "+wire.OrdersPath+"/{id}", func(w http.ResponseWriter, r *http.Request) {
		wait, _ := time.ParseDuration(r.URL.Query().Get("wait"))
		rep, err := h.Report(r.Context(), r.PathValue("id"), wait)
		if err != nil {
			say(w, http.StatusNotFound, wire.Refuse(err))
			return
		}
		say(w, http.StatusOK, rep)
	})
	mux.HandleFunc("POST "+wire.AskPath, func(w http.ResponseWriter, r *http.Request) {
		var q wire.Question
		if err := wire.Decode(r.Body, wire.MaxMessage, &q); err != nil {
			say(w, http.StatusOK, wire.Say(nil, err))
			return
		}
		say(w, http.StatusOK, wire.Say(h.Ask(r.Context(), q)))
	})
	mux.HandleFunc("GET "+wire.FactsPath, func(w http.ResponseWriter, r *http.Request) {
		f := h.o.Facts(r.Context())
		if h.o.Apps != nil {
			f.Apps.Memory, f.Apps.Disk = h.o.Apps.Room(r.Context())
		}
		f.Held, f.Moves = h.held(r.Context()), moves(h.o.Phone)
		if h.o.Main != nil {
			f.Main = h.o.Main.Side()
		}
		h.mu.Lock()
		f.Term, f.Placed = h.bond.Joined.Term, h.placed.Placement
		f.Mains = h.bond.mains()
		h.mu.Unlock()
		say(w, http.StatusOK, f)
	})
	mux.HandleFunc("GET "+wire.SpeedPath, func(w http.ResponseWriter, r *http.Request) {
		b := make([]byte, 64<<10)
		for n := 0; n < wire.SpeedBytes && r.Context().Err() == nil; n += len(b) {
			if _, err := w.Write(b); err != nil {
				return
			}
		}
	})
	mux.HandleFunc("GET "+wire.EventsPath, h.events)
	return mux
}

func say(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (h *Helper) events(w http.ResponseWriter, r *http.Request) {
	ctx, stop := context.WithCancel(r.Context())
	defer stop()
	list, err := h.o.Phone.Events(ctx)
	if err != nil {
		say(w, http.StatusServiceUnavailable, wire.Refuse(err))
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	out, lines := http.NewResponseController(w), json.NewEncoder(w)
	if out.Flush() != nil {
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case e, ok := <-list:
			if !ok || lines.Encode(wire.Event{Phone: &e}) != nil || out.Flush() != nil {
				return
			}
		}
	}
}

// dialPhone leads to the sidecar of the phone that lies here and to nothing else: the caller names no address.
func (h *Helper) dialPhone(ctx context.Context) (net.Conn, error) {
	h.mu.Lock()
	id := h.placed.Phone
	h.mu.Unlock()
	if id == "" {
		return nil, devices.ErrNotFound
	}
	ctx, stop := context.WithTimeout(ctx, dialWait)
	defer stop()
	d, err := h.o.Phone.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	u, err := url.Parse(d.Endpoint)
	if err != nil || u.Host == "" {
		return nil, devices.ErrUnavailable
	}
	if r, ok := h.o.Phone.(devices.Reacher); ok {
		if err := r.Reach(ctx); err != nil {
			return nil, err
		}
	}
	return (&net.Dialer{}).DialContext(ctx, "tcp", u.Host)
}

// egress takes the connections of the phone's sidecar to its way out and hands them to the main machine, where the
// ways out are. The main machine asks for the token.
func (h *Helper) egress(ctx context.Context, tun wire.Net) {
	src, ok := h.o.Phone.(egressAddr)
	if !ok {
		return
	}
	dial := func(ctx context.Context, _ net.Conn) (net.Conn, error) {
		ctx, stop := context.WithTimeout(ctx, dialWait)
		defer stop()
		return tun.Dial(ctx, netip.AddrPortFrom(wire.Main, wire.PortEgress))
	}
	var (
		at netip.Addr
		ln net.Listener
		wg sync.WaitGroup
	)
	shut := func() {
		if ln != nil {
			_ = ln.Close()
			ln = nil
		}
	}
	defer wg.Wait()
	defer shut()
	for {
		h.mu.Lock()
		here := h.placed.Phone != ""
		h.mu.Unlock()
		wait := egressEvery
		if here {
			a, err := src.EgressAddr(ctx)
			if err == nil && a.IsValid() && (ln == nil || a != at) {
				shut()
				l, err := h.listen(ctx, netip.AddrPortFrom(a, wire.PortEgress))
				if err == nil {
					ln, at = l, a
					wg.Go(func() { splice(ctx, l, dial) })
				}
			}
			if ln == nil {
				wait = egressRetry
			}
		}
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-h.moved:
		case <-t.C:
		}
		t.Stop()
	}
}

// splice joins every connection to l with one that dial makes, until l closes.
func splice(ctx context.Context, l net.Listener, dial func(ctx context.Context, from net.Conn) (net.Conn, error)) {
	spliceMost(ctx, l, maxSplices, dial)
}

func spliceMost(ctx context.Context, l net.Listener, most int, dial func(ctx context.Context, from net.Conn) (net.Conn, error)) {
	var wg sync.WaitGroup
	defer wg.Wait()
	room := make(chan struct{}, most)
	for {
		c, err := l.Accept()
		if err != nil {
			return
		}
		select {
		case room <- struct{}{}:
		default:
			_ = c.Close()
			continue
		}
		wg.Go(func() {
			defer func() { <-room }()
			defer func() { _ = c.Close() }()
			up, err := dial(ctx, c)
			if err != nil {
				return
			}
			defer func() { _ = up.Close() }()
			join(ctx, c, up)
		})
	}
}

// join carries bytes both ways. The end of one way is passed on, a failure ends both.
func join(ctx context.Context, a, b net.Conn) {
	stop := context.AfterFunc(ctx, func() { _, _ = a.Close(), b.Close() })
	defer stop()
	carry := func(to, from net.Conn) {
		_, err := io.Copy(to, from)
		w, ok := to.(interface{ CloseWrite() error })
		if err != nil || !ok || w.CloseWrite() != nil {
			_, _ = a.Close(), b.Close()
		}
	}
	var wg sync.WaitGroup
	wg.Go(func() { carry(a, b) })
	carry(b, a)
	wg.Wait()
}
