package helper

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/disks"
	"github.com/popcan-app/popcan/internal/doctor"
	"github.com/popcan-app/popcan/internal/machines/machinetest"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/osupdates"
	"github.com/popcan-app/popcan/internal/wgnet"
)

// side is a machinetest.Side as a Tunnel.
type side struct {
	*machinetest.Side
	looked chan wire.Addresses
}

func (s side) Close() error { s.Down(); return nil }
func (s side) Look(a wire.Addresses) error {
	s.looked <- a
	return nil
}

func caller(from wire.Net, to netip.Addr) *http.Client {
	return &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return from.Dial(ctx, netip.AddrPortFrom(to, wire.PortOrders))
	}}}
}

func call[T any](t *testing.T, c *http.Client, method, path string, body any) (int, T) {
	t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(short(t), method, "http://machine"+path, bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	var v T
	if err := json.NewDecoder(res.Body).Decode(&v); err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, v
}

func TestTheMainMachineWorksThroughTheTunnel(t *testing.T) {
	t.Parallel()
	w := machinetest.New(t)
	p := bonded(t)
	looked := make(chan wire.Addresses, 1)
	p.o.Open = func(_ context.Context, l Line) (Tunnel, error) {
		if l.Address != w.Helper.Address || l.Key.IsZero() || l.Main.IsZero() {
			t.Errorf("a tunnel of %+v", l)
		}
		return side{w.Helper, looked}, nil
	}
	h := p.start(t)
	h.linger = 0
	wayOut := make(chan net.Addr, 1)
	h.listen = func(_ context.Context, at netip.AddrPort) (net.Listener, error) {
		if at.Port() != wire.PortEgress || !at.Addr().IsLoopback() {
			t.Errorf("the way out is at %s", at)
		}
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err == nil {
			wayOut <- l.Addr()
		}
		return l, err
	}
	ended := make(chan error, 1)
	go func() { ended <- h.serve(t.Context()) }()
	c := caller(w.Main, w.Helper.Address)

	req, _ := http.NewRequestWithContext(short(t), http.MethodGet, "http://machine"+wire.EventsPath, nil)
	events, err := c.Do(req)
	// The helper may not listen yet.
	for req.Context().Err() == nil && errors.Is(err, wgnet.ErrRefused) {
		time.Sleep(5 * time.Millisecond)
		events, err = c.Do(req)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = events.Body.Close() }()

	do := func(o wire.Order) wire.Report {
		t.Helper()
		if status, r := call[wire.Report](t, c, http.MethodPost, wire.OrdersPath, o); status != http.StatusAccepted || r.ID != o.ID {
			t.Fatalf("%s: %d %+v", o.Kind, status, r)
		}
		status, r := call[wire.Report](t, c, http.MethodGet, wire.OrdersPath+"/"+o.ID+"?wait=20s", nil)
		if status != http.StatusOK || r.State != wire.Done || r.Answer.Refusal != nil {
			t.Fatalf("%s: %d %+v", o.Kind, status, r)
		}
		return r
	}
	d, err := wire.Hear[devices.Device](do(order(t, wire.PhoneCreate, wire.Phone{Spec: &spec})).Answer)
	if err != nil || d.ID != "phone" {
		t.Fatalf("%+v %v", d, err)
	}
	do(order(t, wire.PhoneStart, phone(wire.Phone{})))
	line, err := bufio.NewReader(events.Body).ReadBytes('\n')
	var e wire.Event
	if err != nil || wire.Decode(bytes.NewReader(line), wire.MaxMessage, &e) != nil || e.Phone.State != devices.Running {
		t.Fatalf("%q %v", line, err)
	}

	old := order(t, wire.PhoneStop, phone(wire.Phone{}))
	old.Placement = 1
	if status, r := call[wire.Refusal](t, c, http.MethodPost, wire.OrdersPath, old); status != http.StatusConflict || !errors.Is(r.Err(), wire.ErrPlacement) {
		t.Errorf("%d %+v", status, r)
	}
	if status, r := call[wire.Refusal](t, c, http.MethodGet, wire.OrdersPath+"/o_none", nil); status != http.StatusNotFound || !errors.Is(r.Err(), wire.ErrOrder) {
		t.Errorf("%d %+v", status, r)
	}
	if _, a := call[wire.Answer](t, c, http.MethodPost, wire.AskPath, wire.Question{Protocol: wire.Protocol, Kind: wire.AskPhone, Phone: phone(wire.Phone{})}); a.Refusal != nil {
		t.Errorf("%+v", a.Refusal)
	}
	if _, f := call[wire.Facts](t, c, http.MethodGet, wire.FactsPath, nil); f.Protocol != wire.Protocol || f.Placed != 3 {
		t.Errorf("%+v", f)
	}

	conn, err := w.Main.Dial(short(t), netip.AddrPortFrom(w.Helper.Address, wire.PortPhone))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(conn, "GET / HTTP/1.0\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	if b, err := io.ReadAll(conn); err != nil || !bytes.HasPrefix(b, []byte("HTTP/1.")) {
		t.Errorf("the sidecar says %q %v", b, err)
	}

	exits, err := w.Main.Listen(netip.AddrPortFrom(wire.Main, wire.PortEgress))
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		if c, err := exits.Accept(); err == nil {
			_, _ = io.Copy(c, c)
			_ = c.Close()
		}
	}()
	out, err := net.Dial("tcp", (<-wayOut).String())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(out, "token"); err != nil {
		t.Fatal(err)
	}
	_ = out.(*net.TCPConn).CloseWrite()
	if b, err := io.ReadAll(out); err != nil || string(b) != "token" {
		t.Errorf("the way out says %q %v", b, err)
	}

	want := wire.Addresses{UDP: []string{"192.0.2.9:20001"}}
	do(order(t, wire.MachineAddresses, want))
	if got := <-looked; got.UDP[0] != want.UDP[0] {
		t.Errorf("%+v", got)
	}

	leave := order(t, wire.MachineLeave, wire.Leave{Data: true})
	if status, _ := call[wire.Report](t, c, http.MethodPost, wire.OrdersPath, leave); status != http.StatusAccepted {
		t.Fatal(status)
	}
	select {
	case err := <-ended:
		t.Fatal("the machine left before the main one heard of it", err)
	case <-time.After(100 * time.Millisecond):
	}
	heard, _ := http.NewRequestWithContext(short(t), http.MethodGet, "http://machine"+wire.OrdersPath+"/"+leave.ID+"?wait=20s", nil)
	if res, err := c.Do(heard); err == nil {
		_ = res.Body.Close()
	}
	if err := <-ended; !errors.Is(err, ErrLeft) {
		t.Fatal(err)
	}
	for _, f := range []string{bondFile, placedFile, ordersFile, heardFile} {
		if _, err := os.Stat(filepath.Join(p.o.Dir, f)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s stays: %v", f, err)
		}
	}
	if err := Run(t.Context(), p.o); !errors.Is(err, ErrNotJoined) {
		t.Error(err)
	}
}

func TestAMachineThatLeftStillSaysSoAfterACrash(t *testing.T) {
	t.Parallel()
	p := bonded(t)
	h := p.start(t)
	o := order(t, wire.MachineLeave, wire.Leave{})
	done(t, h, o)
	h.Close()
	h = p.start(t)
	select {
	case <-h.left:
	default:
		t.Fatal("it forgot that it left")
	}
	done(t, h, o)
}

func TestThePhonePortLeadsNowhereElse(t *testing.T) {
	t.Parallel()
	p := bonded(t)
	h := p.start(t)
	if _, err := h.dialPhone(t.Context()); !errors.Is(err, devices.ErrNotFound) {
		t.Errorf("no phone: %v", err)
	}
	create(t, p)
	done(t, h, order(t, wire.PhoneStop, phone(wire.Phone{})))
	if _, err := h.dialPhone(t.Context()); !errors.Is(err, devices.ErrUnavailable) {
		t.Errorf("a phone that is off: %v", err)
	}
}

type fixedListener struct {
	net.Listener
	conns chan net.Conn
}

func (l fixedListener) Accept() (net.Conn, error) {
	c, ok := <-l.conns
	if !ok {
		return nil, net.ErrClosed
	}
	return c, nil
}

type from struct {
	net.Conn
	at     string
	closed chan struct{}
}

func (f from) RemoteAddr() net.Addr { return net.TCPAddrFromAddrPort(netip.MustParseAddrPort(f.at)) }
func (f from) Close() error         { close(f.closed); return nil }

func TestOnlyTheMainMachineIsHeard(t *testing.T) {
	t.Parallel()
	conns := make(chan net.Conn, 2)
	stranger := from{at: "10.77.0.3:1000", closed: make(chan struct{})}
	main := from{at: "10.77.0.1:1000", closed: make(chan struct{})}
	conns <- stranger
	conns <- main
	got, err := fromMain{fixedListener{conns: conns}}.Accept()
	if err != nil || got.RemoteAddr().String() != main.at {
		t.Fatalf("%v %v", got, err)
	}
	<-stranger.closed
}

// loop answers with everything it got once the caller has ended.
func loop(t *testing.T) net.Listener {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = c.Close() }()
				b, _ := io.ReadAll(c)
				_, _ = c.Write(b)
			}()
		}
	}()
	return l
}

func TestSpliceCarriesTheEndOfOneWay(t *testing.T) {
	t.Parallel()
	far := loop(t)
	near, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	over := make(chan struct{})
	go func() {
		splice(ctx, near, func(context.Context, net.Conn) (net.Conn, error) { return net.Dial("tcp", far.Addr().String()) })
		close(over)
	}()
	open := func() *net.TCPConn {
		t.Helper()
		c, err := net.Dial("tcp", near.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		_ = c.SetDeadline(time.Now().Add(20 * time.Second))
		return c.(*net.TCPConn)
	}
	c := open()
	sent := bytes.Repeat([]byte("popcan "), 20000)
	if _, err := c.Write(sent); err != nil {
		t.Fatal(err)
	}
	if err := c.CloseWrite(); err != nil {
		t.Fatal(err)
	}
	if got, err := io.ReadAll(c); err != nil || !bytes.Equal(got, sent) {
		t.Fatalf("%d of %d bytes: %v", len(got), len(sent), err)
	}
	idle := open()
	stop()
	_ = near.Close()
	<-over
	_, _ = io.ReadAll(idle)
}

func TestJoining(t *testing.T) {
	t.Parallel()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	at := netip.MustParseAddrPort("192.0.2.1:20001")
	main := n.Up(t, machinetest.NewKey(t), wire.Main, at)
	desk := machinetest.NewDesk(main.Key.Public(), clock, at.String())
	l, err := main.Listen(netip.AddrPortFrom(wire.Main, wire.PortOrders))
	if err != nil {
		t.Fatal(err)
	}
	lose := 1
	inside := &http.Server{ReadHeaderTimeout: time.Minute, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		who := netip.MustParseAddrPort(r.RemoteAddr).Addr()
		peers, _ := desk.Peers(r.Context())
		for _, p := range peers {
			if p.Address != who || p.Machine != "" || r.URL.Path != wire.JoinPath {
				continue
			}
			var j wire.Join
			if err := wire.Decode(r.Body, wire.MaxMessage, &j); err != nil {
				_ = json.NewEncoder(w).Encode(wire.Say(nil, err))
				return
			}
			got, err := desk.Join(r.Context(), p.Key, j)
			if lose > 0 {
				lose--
				if c, _, err := http.NewResponseController(w).Hijack(); err == nil {
					_ = c.Close()
				}
				return
			}
			_ = json.NewEncoder(w).Encode(wire.Say(got, err))
		}
	})}
	go func() { _ = inside.Serve(l) }()
	t.Cleanup(func() { _ = inside.Close() })
	panel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h, err := desk.Hello(r.Context())
		if err != nil || r.URL.Path != wire.HelloPath {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(h)
	}))
	t.Cleanup(panel.Close)

	o := Joining{Phone: fake.New(nil), Dir: filepath.Join(t.TempDir(), "machine"), Wishes: t.TempDir(), HTTP: panel.Client(), Facts: func(context.Context) wire.Facts { return wire.Facts{Protocol: wire.Protocol} }}
	o.Open = func(_ context.Context, l Line) (Tunnel, error) {
		peers, err := desk.Peers(t.Context())
		if err != nil {
			return nil, err
		}
		main.Allow(peers)
		s := n.Up(t, l.Key, l.Address, netip.MustParseAddrPort("198.51.100.2:20001"))
		s.Connect(l.Main, netip.MustParseAddrPort(l.Addresses.UDP[0]))
		return side{Side: s}, nil
	}
	refused := func(what, address, code string, want error) {
		t.Helper()
		if _, err := Join(short(t), o, address, code); !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", what, err, want)
		}
	}
	other, err := wire.NewCode(bytes.NewReader(make([]byte, 64)), machinetest.NewKey(t).Public())
	if err != nil {
		t.Fatal(err)
	}
	refused("no code open", panel.URL, other.Open(), ErrPanel)
	code := desk.NewCode(t)
	refused("another main machine", panel.URL, other.Open(), ErrStranger)
	refused("no code", panel.URL, "PCJ1-0", wire.ErrCode)
	refused("no address", "panel.example.com", code.Open(), ErrAddress)
	refused("a path", panel.URL+"/x", code.Open(), ErrAddress)
	if left, _ := os.ReadDir(o.Dir); len(left) != 0 {
		t.Errorf("a machine that was refused keeps %v", left)
	}

	if err := files(o.Wishes).put(wishImage, []byte(digest)); err != nil {
		t.Fatal(err)
	}
	got, err := Join(short(t), o, panel.URL+"/", code.Open())
	if err != nil || got.Name != "Helper" {
		t.Fatalf("%+v %v", got, err)
	}
	peers, _ := desk.Peers(t.Context())
	h, err := Load(Options{Dir: o.Dir})
	if err != nil {
		t.Fatal(err)
	}
	line, err := h.line()
	if err != nil || peers[0].Key != line.Key.Public() || peers[0].Address != line.Address || line.Main != main.Key.Public() {
		t.Fatalf("%+v %+v %v", peers, line, err)
	}
	if left, _ := os.ReadDir(o.Wishes); len(left) != 0 {
		t.Errorf("a wish of a Popcan before stays: %v", left)
	}
	if left, _ := os.ReadDir(o.Dir); len(left) != 1 {
		t.Errorf("after joining: %v", left)
	}
	refused("a used code", panel.URL, code.Open(), ErrPanel)

	own := files(o.Dir)
	was := func() {
		t.Helper()
		if err := os.Rename(filepath.Join(o.Dir, bondFile), filepath.Join(o.Dir, EarlierFile)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := o.Phone.Create(t.Context(), spec); err != nil {
		t.Fatal(err)
	}
	phones := func() int {
		t.Helper()
		list, err := o.Phone.List(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return len(list)
	}
	was()
	if back, err := Join(short(t), o, panel.URL, desk.NewCode(t).Open()); err != nil || back.Machine != got.Machine || phones() != 1 {
		t.Fatalf("a main server that was replaced came in as %+v with %d phones: %v", back, phones(), err)
	}
	was()
	desk.PhoneElsewhere.Store(true)
	refused("a second phone", panel.URL, desk.NewCode(t).Open(), ErrSecond)
	var b bond
	if err := own.read(bondFile, &b); !errors.Is(err, os.ErrNotExist) || phones() != 1 {
		t.Errorf("it was refused and has %+v, %d phones: %v", b, phones(), err)
	}
	o.DeletePhone = true
	if back, err := Join(short(t), o, panel.URL, desk.NewCode(t).Open()); err != nil || back.Machine != got.Machine || phones() != 0 {
		t.Errorf("without its phone it came in as %+v with %d phones: %v", back, phones(), err)
	}
}

type machineFiles struct {
	files map[string]string
	free  uint64
}

func (m machineFiles) ReadFile(p string) ([]byte, error) {
	s, ok := m.files[p]
	if !ok {
		return nil, os.ErrNotExist
	}
	return []byte(s), nil
}

func (m machineFiles) Statfs(string) (total, free uint64, err error) { return 1000, m.free, nil }

func TestFacts(t *testing.T) {
	t.Parallel()
	m := Machine{Version: "v1", Probe: machineFiles{map[string]string{
		"/proc/meminfo": "MemTotal: 2000 kB\nMemAvailable: 500 kB\n", "/proc/devices": "Character devices:\n 511 binder\n",
	}, 400}, Checks: func() []doctor.Result {
		return []doctor.Result{{ID: "memory", Status: doctor.Warn, Detail: "low"}, {ID: "bad", Status: doctor.OK, Detail: "a\nb"}}
	}, Networks: func(context.Context) wire.Networks {
		return wire.Networks{Home: []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}}
	}}
	f := m.Facts(t.Context())
	if f.Check() != nil || f.Memory != 2000<<10 || f.MemoryFree != 500<<10 || f.Disk != 1000 || f.DiskFree != 400 || f.Binder != "511" || f.CPUs < 1 || f.Arch == "" || len(f.Networks.Home) != 1 {
		t.Errorf("%+v", f)
	}
	if len(f.Checks) != 1 || f.Checks[0].Status != "warn" {
		t.Errorf("%+v", f.Checks)
	}
	m = Machine{Probe: machineFiles{free: 2000}, Networks: func(context.Context) wire.Networks { return wire.Networks{Guard: make([]netip.Prefix, 1)} }}
	if f := m.Facts(t.Context()); f.Check() != nil || f.Binder != "" || f.Disk != 0 || f.Networks.Guard != nil {
		t.Errorf("a machine that tells nothing: %+v", f)
	}
}

func TestWhatIsWrongWithTheDisksHidesNothingElse(t *testing.T) {
	t.Parallel()
	report, err := os.ReadFile("../../../host/testdata/disks/report.txt")
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{osupdates.File: "alpine 3.25.1\nkernel 7.3.11-0-lts\n", disks.File: string(report)}
	m := Machine{Probe: machineFiles{files, 1}}
	if f := m.Facts(t.Context()); f.Check() != nil || f.System == nil || f.Disks == nil || len(f.Disks.Disks) == 0 {
		t.Errorf("%+v", f)
	}
	files[disks.File] = "format 1\nboot \u202e\nat 1\n"
	if f := m.Facts(t.Context()); f.Check() != nil || f.System == nil || f.Disks != nil {
		t.Errorf("%+v", f)
	}
}

func TestAPhoneNobodyAsksForStops(t *testing.T) {
	t.Parallel()
	p := bonded(t)
	h := p.start(t)
	done(t, h, order(t, wire.PhoneCreate, wire.Phone{Spec: &spec}))
	done(t, h, order(t, wire.PhoneStart, phone(wire.Phone{})))
	h.quietAsk = 10 * time.Millisecond
	ctx, stop := context.WithCancel(t.Context())
	over := make(chan struct{})
	go func() { defer close(over); h.quiet(ctx) }()
	defer func() { stop(); <-over }()
	state := func() devices.State {
		d, err := p.phone.Get(ctx, spec.ID)
		if err != nil {
			t.Fatal(err)
		}
		return d.State
	}
	file := filepath.Join(p.o.Dir, heardFile)
	for _, err := os.Stat(file); err != nil; _, err = os.Stat(file) {
		time.Sleep(time.Millisecond)
	}
	if state() != devices.Running {
		t.Fatal("it stopped at once")
	}
	old := time.Now().Add(-goesOn)
	if err := os.Chtimes(file, old, old); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(10 * time.Second); state() != devices.Stopped; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("it goes on for ever")
		}
	}
	h.noted(http.NotFoundHandler()).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	if at, err := h.files.when(heardFile); err != nil || time.Since(at) > time.Minute {
		t.Fatal(at, err)
	}
}
