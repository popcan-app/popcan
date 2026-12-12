package mesh

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/contracts/relay"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/fleet"
)

const (
	StateOff        = "off"
	StateConnecting = "connecting"
	StateOnline     = "online"
	StateOffline    = "offline"

	maxHubConns    = 48
	maxPerServer   = 16
	maxInFlight    = 64
	maxGuardedBody = 64 << 10
	freshFor       = 4 * time.Second
	retryAfter     = 30 * time.Second
	listLimit      = 45 * time.Second
	answerLimit    = 60 * time.Second
	slowLimit      = 15 * time.Minute
	defaultWait    = 2 * time.Second
)

type ServerDevices struct {
	ID      string         `json:"id"`
	Name    string         `json:"name"`
	State   string         `json:"state" enum:"off,connecting,online,offline"`
	Devices []fleet.Device `json:"devices"`
}

type HubOptions struct {
	Roster    Roster
	Rotations Rotations
	On        func(ctx context.Context) bool
	Dial      func(ctx context.Context, key relay.EndpointID) (net.Conn, error)
	Now       func() time.Time
	Wait      time.Duration
}

type Hub struct {
	opt    HubOptions
	mux    *http.ServeMux
	tr     *http.Transport
	rev    *pool
	conns  conns
	flight chan struct{}
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	mu       sync.Mutex
	known    map[relay.EndpointID]*view
	rotating map[relay.EndpointID]bool
}

type view struct {
	at      time.Time
	state   string
	devices []fleet.Device
	busy    chan struct{}
}

func NewHub(s *api.Server, opt HubOptions) *Hub {
	if opt.Now == nil {
		opt.Now = time.Now
	}
	if opt.Wait <= 0 {
		opt.Wait = defaultWait
	}
	ctx, cancel := context.WithCancel(context.Background())
	h := &Hub{opt: opt, rev: newPool(opt.Now), mux: http.NewServeMux(), conns: conns{max: maxHubConns}, flight: make(chan struct{}, maxInFlight), ctx: ctx, cancel: cancel, known: map[relay.EndpointID]*view{}}
	h.tr = &http.Transport{
		DialContext:            h.dial,
		DisableCompression:     true,
		MaxConnsPerHost:        maxPerServer,
		MaxIdleConnsPerHost:    4,
		IdleConnTimeout:        time.Minute,
		MaxResponseHeaderBytes: maxHeader,
	}
	for _, r := range routes {
		h.mux.Handle(r.method+" "+r.base+"/{id}"+r.path, s.RawObserved(r.scope, r.op, func(w http.ResponseWriter, req *http.Request) { h.proxy(w, req, r) }))
	}
	h.register(s)
	h.wg.Go(h.watchRotations)
	return h
}

func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request) { h.mux.ServeHTTP(w, r) }

func (h *Hub) members(ctx context.Context) ([]Peer, error) {
	list, err := h.opt.Roster(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Peer, 0, len(list))
	for _, p := range list {
		if !p.Main && len(out) < maxServers {
			out = append(out, p)
		}
	}
	return out, nil
}

func (h *Hub) member(ctx context.Context, key relay.EndpointID) bool {
	list, err := h.members(ctx)
	if err != nil {
		return false
	}
	for _, p := range list {
		if p.Key == key {
			return true
		}
	}
	return false
}

func (h *Hub) dial(ctx context.Context, _, addr string) (net.Conn, error) {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, ErrWire
	}
	key, err := relay.ParseEndpointID(host)
	if err != nil || !h.member(ctx, key) {
		return nil, ErrClosed
	}
	c, err := h.open(ctx, key)
	if err != nil {
		return nil, err
	}
	out, ok := h.conns.add(c, key)
	if !ok {
		_ = c.Close()
		return nil, ErrClosed
	}
	if !h.member(ctx, key) {
		_ = out.Close()
		return nil, ErrClosed
	}
	return out, nil
}

func (h *Hub) open(ctx context.Context, key relay.EndpointID) (net.Conn, error) {
	on := h.opt.On(ctx)
	if h.rev.attached(key) {
		wait, cancel := context.WithTimeout(ctx, h.opt.Wait)
		c, ok := h.rev.take(wait, key)
		cancel()
		if ok {
			return c, nil
		}
	}
	if !on || h.opt.Dial == nil {
		return nil, ErrClosed
	}
	return h.opt.Dial(ctx, key)
}

func (h *Hub) reachable(ctx context.Context, key relay.EndpointID) bool {
	return h.rev.attached(key) || h.opt.On(ctx)
}

func (h *Hub) Offer(c net.Conn, key relay.EndpointID) bool {
	if h.ctx.Err() != nil || !h.member(h.ctx, key) {
		return false
	}
	return h.rev.offer(c, key)
}

func (h *Hub) Sync(ctx context.Context) {
	list, err := h.members(ctx)
	if err != nil {
		return
	}
	keep := map[relay.EndpointID]bool{}
	for _, p := range list {
		keep[p.Key] = true
	}
	h.mu.Lock()
	for k := range h.known {
		if !keep[k] {
			delete(h.known, k)
		}
	}
	h.mu.Unlock()
	h.conns.drop(func(k relay.EndpointID) bool { return keep[k] })
	h.rev.drop(func(k relay.EndpointID) bool { return keep[k] })
}

func (h *Hub) Close() error {
	h.cancel()
	h.rev.close()
	h.conns.close()
	h.tr.CloseIdleConnections()
	h.mu.Lock()
	h.known = nil
	h.mu.Unlock()
	h.wg.Wait()
	return nil
}

func (h *Hub) Devices(ctx context.Context) ([]ServerDevices, error) {
	list, err := h.members(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]ServerDevices, 0, len(list))
	views := make([]*view, len(list))
	up := make([]bool, len(list))
	for i, p := range list {
		up[i] = h.reachable(ctx, p.Key)
	}
	h.mu.Lock()
	for i, p := range list {
		if up[i] {
			views[i] = h.refresh(p)
		}
	}
	h.mu.Unlock()
	wait, cancel := context.WithTimeout(ctx, h.opt.Wait)
	defer cancel()
	for i, p := range list {
		if views[i] == nil {
			out = append(out, ServerDevices{ID: p.ID, Name: p.Name, State: StateOff, Devices: []fleet.Device{}})
			continue
		}
		h.mu.Lock()
		busy := views[i].busy
		h.mu.Unlock()
		if busy != nil {
			select {
			case <-busy:
			case <-wait.Done():
			}
		}
		h.mu.Lock()
		out = append(out, ServerDevices{ID: p.ID, Name: p.Name, State: views[i].state, Devices: append([]fleet.Device{}, views[i].devices...)})
		h.mu.Unlock()
	}
	return out, nil
}

func (h *Hub) refresh(p Peer) *view {
	v := h.known[p.Key]
	if v == nil {
		v = &view{state: StateConnecting}
		if h.known == nil {
			return v
		}
		h.known[p.Key] = v
	}
	after := freshFor
	if v.state == StateOffline {
		after = retryAfter
	}
	if v.busy != nil || h.opt.Now().Sub(v.at) < after {
		return v
	}
	busy := make(chan struct{})
	v.busy = busy
	h.wg.Go(func() {
		list, err := h.fetch(p)
		h.mu.Lock()
		defer h.mu.Unlock()
		v.at, v.state, v.devices, v.busy = h.opt.Now(), StateOnline, list, nil
		if err != nil {
			v.state, v.devices = StateOffline, nil
		}
		close(busy)
	})
	return v
}

func (h *Hub) fetch(p Peer) ([]fleet.Device, error) {
	b, err := h.get(h.ctx, p, devicesPath)
	if err != nil {
		return nil, err
	}
	return DecodeDevices(b, p.ID)
}

func (h *Hub) get(ctx context.Context, p Peer, path string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, listLimit)
	defer cancel()
	stop := context.AfterFunc(h.ctx, cancel)
	defer stop()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+p.Key.String()+path, nil)
	if err != nil {
		return nil, err
	}
	res, err := h.tr.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	h.noticeRotation(res, p)
	if res.StatusCode != http.StatusOK {
		return nil, ErrWire
	}
	return io.ReadAll(io.LimitReader(res.Body, maxList+1))
}

func ownerFieldsAllowed(w http.ResponseWriter, r *http.Request, rt route) bool {
	if len(rt.owner) == 0 {
		return true
	}
	if p, ok := api.PrincipalFrom(r.Context()); ok && p.Kind == "owner" {
		return true
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, maxGuardedBody+1))
	if err != nil || len(b) > maxGuardedBody {
		problem(w, http.StatusBadRequest, "invalid request")
		return false
	}
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(b, &fields)
	for k := range fields {
		for _, f := range rt.owner {
			if strings.EqualFold(k, f) {
				problem(w, http.StatusForbidden, "only the owner can change "+f)
				return false
			}
		}
	}
	r.Body = io.NopCloser(bytes.NewReader(b))
	r.ContentLength = int64(len(b))
	return true
}

func problem(w http.ResponseWriter, status int, detail string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"title": http.StatusText(status), "status": status, "detail": detail})
}

func (h *Hub) target(r *http.Request, rt route, device string, key relay.EndpointID) (*url.URL, error) {
	rest := strings.TrimPrefix(r.URL.EscapedPath(), rt.base+"/")
	_, tail, _ := strings.Cut(rest, "/")
	path := rt.base + "/" + device
	if tail != "" {
		path += "/" + tail
	}
	u, err := url.ParseRequestURI(path)
	if err != nil {
		return nil, err
	}
	u.Scheme, u.Host, u.RawQuery = "http", key.String(), r.URL.RawQuery
	return u, nil
}

func (h *Hub) proxy(w http.ResponseWriter, r *http.Request, rt route) {
	if p, _ := api.PrincipalFrom(r.Context()); rt.session && p.Kind != "owner" {
		problem(w, http.StatusForbidden, "only the owner's own session can do this")
		return
	}
	device, server, ok := ParseID(r.PathValue("id"))
	if !ok {
		problem(w, http.StatusNotFound, "device not found")
		return
	}
	list, err := h.members(r.Context())
	if err != nil {
		problem(w, http.StatusInternalServerError, "internal error")
		return
	}
	var peer Peer
	for _, p := range list {
		if p.ID == server {
			peer = p
		}
	}
	if peer.ID == "" {
		problem(w, http.StatusNotFound, "no such server")
		return
	}
	if !h.reachable(r.Context(), peer.Key) {
		problem(w, http.StatusConflict, "the relay is off")
		return
	}
	up := rt.upgrade && wantsUpgrade(r.Header)
	if rt.upgrade && !up {
		problem(w, http.StatusUpgradeRequired, "a WebSocket is needed")
		return
	}
	select {
	case h.flight <- struct{}{}:
		defer func() { <-h.flight }()
	default:
		problem(w, http.StatusServiceUnavailable, "too many requests to other servers")
		return
	}
	if !ownerFieldsAllowed(w, r, rt) {
		return
	}
	u, err := h.target(r, rt, device, peer.Key)
	if err != nil {
		problem(w, http.StatusBadRequest, "invalid request")
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	stop := context.AfterFunc(h.ctx, cancel)
	defer stop()
	out := (&http.Request{Method: r.Method, URL: u, Host: "mesh", Header: inbound(r.Header, up), Body: r.Body, ContentLength: r.ContentLength}).WithContext(ctx)
	if r.ContentLength == 0 {
		out.Body = http.NoBody
	}
	out.Header.Set("User-Agent", "")
	wait := answerLimit
	if rt.slow {
		wait = slowLimit
	}
	late := time.AfterFunc(wait, cancel)
	res, err := h.tr.RoundTrip(out)
	late.Stop()
	if err != nil {
		if r.Context().Err() == nil {
			problem(w, http.StatusServiceUnavailable, "the other server is not reachable")
		}
		return
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode == http.StatusSwitchingProtocols {
		if !up {
			problem(w, http.StatusBadGateway, "the other server sent an unexpected answer")
			return
		}
		h.tunnel(ctx, w, res)
		return
	}
	h.noticeRotation(res, peer)
	if rt.answer == answerDevice && res.StatusCode == http.StatusOK {
		h.answerDevice(w, res, server)
		return
	}
	h.answer(w, r, res)
}

func (h *Hub) answerDevice(w http.ResponseWriter, res *http.Response, server string) {
	b, err := io.ReadAll(io.LimitReader(res.Body, maxList+1))
	if err != nil {
		problem(w, http.StatusBadGateway, "the other server sent an unexpected answer")
		return
	}
	d, err := DecodeDevice(b, server)
	if err != nil {
		problem(w, http.StatusBadGateway, "the other server sent an unexpected answer")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(d)
}

func (h *Hub) answer(w http.ResponseWriter, r *http.Request, res *http.Response) {
	code := res.StatusCode
	framed := res.ContentLength >= 0 || len(res.TransferEncoding) > 0 || r.Method == http.MethodHead
	if code < 200 || (code >= 300 && code < 400) || code == http.StatusUnauthorized || code == http.StatusForbidden || !framed {
		problem(w, http.StatusBadGateway, "the other server sent an unexpected answer")
		return
	}
	out := w.Header()
	if code != http.StatusNoContent {
		out.Set("Content-Type", safeType(res.Header.Get("Content-Type")))
		if res.ContentLength >= 0 {
			out.Set("Content-Length", strconv.FormatInt(res.ContentLength, 10))
		}
		if v := safeDisposition(res.Header.Get("Content-Disposition")); v != "" {
			out.Set("Content-Disposition", v)
		}
	}
	out.Set("Cache-Control", "no-store")
	out.Set("X-Content-Type-Options", "nosniff")
	out.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.WriteHeader(code)
	if _, err := io.Copy(w, res.Body); err != nil && !errors.Is(err, http.ErrBodyNotAllowed) {
		if c, _, err := http.NewResponseController(w).Hijack(); err == nil {
			_ = c.Close()
		}
	}
}

func (h *Hub) tunnel(ctx context.Context, w http.ResponseWriter, res *http.Response) {
	far, ok := res.Body.(io.ReadWriteCloser)
	if !ok || !strings.EqualFold(res.Header.Get("Upgrade"), "websocket") {
		problem(w, http.StatusBadGateway, "the other server sent an unexpected answer")
		return
	}
	near, buf, err := http.NewResponseController(w).Hijack()
	if err != nil {
		problem(w, http.StatusInternalServerError, "internal error")
		return
	}
	defer func() { _ = near.Close() }()
	_ = near.SetDeadline(time.Time{})
	head := pick(res.Header, upgradeAnswer...)
	head.Set("Connection", "Upgrade")
	head.Set("Upgrade", "websocket")
	if _, err := buf.WriteString("HTTP/1.1 101 Switching Protocols\r\n"); err != nil {
		return
	}
	if head.Write(buf) != nil {
		return
	}
	if _, err := buf.WriteString("\r\n"); err != nil || buf.Flush() != nil {
		return
	}
	done := make(chan struct{}, 2)
	go func() { _, _ = io.Copy(far, buf.Reader); done <- struct{}{} }()
	go func() { _, _ = io.Copy(near, far); done <- struct{}{} }()
	pending := 2
	select {
	case <-done:
		pending--
	case <-ctx.Done():
	}
	_ = far.Close()
	_ = near.Close()
	for range pending {
		<-done
	}
}
