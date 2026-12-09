package mesh

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"errors"
	"io"
	"net"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/popcan-app/contracts/relay"
)

const (
	rotationPath   = "/mesh/rotation"
	commitPath     = "/mesh/rotation/commit"
	rotationHeader = "Popcan-Rotation"
	maxStatement   = 1024
	rotationEvery  = 5 * time.Minute
	rotationLimit  = 30 * time.Second
)

type Rotations interface {
	PendingRotation() ([]byte, bool)
	Repin(ctx context.Context, statement []byte, from ed25519.PublicKey) error
	Unpin(ctx context.Context, statement []byte) error
	CommitRotation(ctx context.Context, statement []byte) error
	Changed()
}

func (n *Node) rotationRoutes() {
	n.allow.HandleFunc("GET "+rotationPath, func(w http.ResponseWriter, _ *http.Request) {
		if n.opt.Rotations == nil {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		b, ok := n.opt.Rotations.PendingRotation()
		if !ok {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(b)
	})
	n.allow.HandleFunc("POST "+rotationPath, func(w http.ResponseWriter, r *http.Request) {
		key, _ := r.Context().Value(callerKey{}).(relay.EndpointID)
		b, ok := readStatement(r)
		if !ok || n.opt.Rotations == nil || n.opt.Rotations.Repin(r.Context(), b, ed25519.PublicKey(key[:])) != nil {
			http.Error(w, "the key rotation is not valid", http.StatusUnprocessableEntity)
			return
		}
		w.Header().Set("Connection", "close")
		w.WriteHeader(http.StatusNoContent)
		_ = http.NewResponseController(w).Flush()
		n.opt.Rotations.Changed()
	})
	n.allow.HandleFunc("POST "+commitPath, func(w http.ResponseWriter, r *http.Request) {
		b, ok := readStatement(r)
		if !ok || n.opt.Rotations == nil || n.opt.Rotations.CommitRotation(context.WithoutCancel(r.Context()), b) != nil {
			http.Error(w, "no such key rotation", http.StatusConflict)
			return
		}
		w.Header().Set("Connection", "close")
		w.WriteHeader(http.StatusNoContent)
	})
}

func (n *Node) markRotation(w http.ResponseWriter) {
	if n.opt.Rotations == nil {
		return
	}
	if _, ok := n.opt.Rotations.PendingRotation(); ok {
		w.Header().Set(rotationHeader, "pending")
	}
}

func readStatement(r *http.Request) ([]byte, bool) {
	b, err := io.ReadAll(io.LimitReader(r.Body, maxStatement+1))
	return b, err == nil && len(b) > 0 && len(b) <= maxStatement
}

type held struct {
	mu sync.Mutex
	c  net.Conn
}

func (h *held) dial(context.Context, string, string) (net.Conn, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.c == nil {
		return nil, ErrClosed
	}
	c := h.c
	h.c = nil
	return c, nil
}

func (h *Hub) session(ctx context.Context, p Peer) (*http.Transport, error) {
	c, err := h.open(ctx, p.Key)
	if err != nil {
		return nil, err
	}
	out, ok := h.conns.add(c, p.Key)
	if !ok {
		_ = c.Close()
		return nil, ErrClosed
	}
	return &http.Transport{DialContext: (&held{c: out}).dial, DisableCompression: true, MaxConnsPerHost: 1, MaxResponseHeaderBytes: maxHeader}, nil
}

func call(ctx context.Context, tr *http.Transport, method string, p Peer, path string, body []byte) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, "http://"+p.Key.String()+path, bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	if body == nil {
		req.Body, req.ContentLength = http.NoBody, 0
	}
	res, err := tr.RoundTrip(req)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = res.Body.Close() }()
	b, err := io.ReadAll(io.LimitReader(res.Body, maxStatement+1))
	if err != nil || len(b) > maxStatement {
		return 0, nil, ErrWire
	}
	return res.StatusCode, b, nil
}

func (h *Hub) PushRotation(ctx context.Context, statement []byte) []string {
	list, err := h.members(ctx)
	if err != nil {
		return nil
	}
	var mu sync.Mutex
	var missed []string
	var wg sync.WaitGroup
	for _, p := range list {
		wg.Go(func() {
			ctx, cancel := context.WithTimeout(ctx, rotationLimit)
			defer cancel()
			code := 0
			if tr, err := h.session(ctx, p); err == nil {
				code, _, _ = call(ctx, tr, http.MethodPost, p, rotationPath, statement)
				tr.CloseIdleConnections()
			}
			if code != http.StatusNoContent {
				mu.Lock()
				missed = append(missed, p.ID)
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	slices.Sort(missed)
	return missed
}

func (h *Hub) noticeRotation(res *http.Response, p Peer) {
	if res.Header.Get(rotationHeader) != "" && h.ctx.Err() == nil && h.opt.Rotations != nil {
		h.wg.Go(func() { _ = h.pickRotation(h.ctx, p) })
	}
}

func (h *Hub) pickRotation(ctx context.Context, p Peer) error {
	if h.opt.Rotations == nil {
		return nil
	}
	h.mu.Lock()
	if h.rotating == nil {
		h.rotating = map[relay.EndpointID]bool{}
	}
	if h.rotating[p.Key] {
		h.mu.Unlock()
		return nil
	}
	h.rotating[p.Key] = true
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.rotating, p.Key)
		h.mu.Unlock()
	}()
	ctx, cancel := context.WithTimeout(ctx, rotationLimit)
	defer cancel()
	tr, err := h.session(ctx, p)
	if err != nil {
		return err
	}
	defer tr.CloseIdleConnections()
	code, b, err := call(ctx, tr, http.MethodGet, p, rotationPath, nil)
	if err != nil || code != http.StatusOK {
		return err
	}
	if err := h.opt.Rotations.Repin(ctx, b, ed25519.PublicKey(p.Key[:])); err != nil {
		return err
	}
	code, _, err = call(ctx, tr, http.MethodPost, p, commitPath, b)
	if err != nil || code != http.StatusNoContent {
		_ = h.opt.Rotations.Unpin(context.WithoutCancel(ctx), b)
		return errors.Join(err, ErrWire)
	}
	h.opt.Rotations.Changed()
	return nil
}

func (h *Hub) watchRotations() {
	t := time.NewTicker(rotationEvery)
	defer t.Stop()
	for {
		select {
		case <-h.ctx.Done():
			return
		case <-t.C:
		}
		list, err := h.members(h.ctx)
		if err != nil {
			continue
		}
		for _, p := range list {
			if h.reachable(h.ctx, p.Key) {
				_ = h.pickRotation(h.ctx, p)
			}
		}
	}
}
