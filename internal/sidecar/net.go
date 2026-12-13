package sidecar

import (
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/popcan-app/popcan/internal/netplan"
	"github.com/popcan-app/popcan/internal/sidecar/netdata"
	"github.com/popcan-app/popcan/internal/traffic"
)

const (
	HeaderSHA256 = "Popcan-SHA256"
	EventQueue   = 4096
	EventBytes   = 16 << 20
	eventWrite   = 30 * time.Second
	dropFlush    = 10 * time.Second
)

type NetPlane interface {
	Apply(s netplan.Sidecar) (netplan.Applied, error)
	PutBlocklist(ref netplan.BlocklistRef, body []byte) error
	State() netplan.State
}

// NetReplayer is a NetPlane that sends replays of apps' requests (DECISIONS 122).
type NetReplayer interface {
	Replay(ctx context.Context, req traffic.ReplayRequest) (traffic.Flow, error)
}

type eventQueue struct {
	ch      chan traffic.Event
	dropped atomic.Int64
	bytes   atomic.Int64
	reader  sync.Mutex
	mu      sync.Mutex
	cancel  context.CancelFunc
}

func (s *Server) Emit(e traffic.Event) {
	s.init()
	if n := eventBytes(e); n > 0 && s.events.bytes.Add(n) > EventBytes {
		s.events.bytes.Add(-n)
		f := *e.Flow
		f.ReqHead, f.RespHead, f.ReqBody, f.RespBody, f.Truncated = nil, nil, nil, nil, true
		e.Flow = &f
	}
	select {
	case s.events.ch <- e:
	default:
		s.events.bytes.Add(-eventBytes(e))
		s.events.dropped.Add(1)
	}
}

func eventBytes(e traffic.Event) int64 {
	if e.Flow == nil {
		return 0
	}
	n := cap(e.Flow.ReqBody) + cap(e.Flow.RespBody)
	for _, h := range []map[string]string{e.Flow.ReqHead, e.Flow.RespHead} {
		for k, v := range h {
			n += len(k) + len(v)
		}
	}
	return int64(n)
}

func (s *Server) netRoutes(mux *http.ServeMux) {
	mux.HandleFunc("PUT /v1/net", s.putNet)
	mux.HandleFunc("PUT /v1/net/blocklists/{id}", s.putBlocklist)
	mux.HandleFunc("GET /v1/net/state", s.netState)
	mux.HandleFunc("GET /v1/net/events", s.netEvents)
	mux.HandleFunc("POST /v1/net/replay", s.netReplay)
}

func (s *Server) netReplay(w http.ResponseWriter, r *http.Request) {
	rp, ok := s.Net.(NetReplayer)
	if !ok {
		writeErr(w, http.StatusServiceUnavailable, "net_unavailable")
		return
	}
	b, ok := readCapped(w, r, traffic.MaxReplayLine)
	if !ok {
		return
	}
	req, err := traffic.DecodeReplay(b)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "bad_params")
		return
	}
	f, err := rp.Replay(r.Context(), req)
	switch {
	case errors.Is(err, traffic.ErrReplayRequest):
		writeErr(w, http.StatusBadRequest, "bad_params")
		return
	case errors.Is(err, netdata.ErrReplayBusy):
		writeErr(w, http.StatusServiceUnavailable, "busy")
		return
	case err != nil:
		writeErr(w, http.StatusForbidden, "refused")
		return
	}
	line, err := traffic.EncodeEvent(traffic.Event{Flow: &f})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "too_large")
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(line)
}

func readCapped(w http.ResponseWriter, r *http.Request, limit int64) ([]byte, bool) {
	if r.ContentLength > limit {
		writeErr(w, http.StatusRequestEntityTooLarge, "too_large")
		return nil, false
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "bad_params")
		return nil, false
	}
	if int64(len(b)) > limit {
		writeErr(w, http.StatusRequestEntityTooLarge, "too_large")
		return nil, false
	}
	return b, true
}

func (s *Server) putNet(w http.ResponseWriter, r *http.Request) {
	if s.Net == nil {
		writeErr(w, http.StatusServiceUnavailable, "net_unavailable")
		return
	}
	b, ok := readCapped(w, r, netplan.MaxConfig)
	if !ok {
		return
	}
	cfg, err := netplan.Decode(b)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "bad_config")
		return
	}
	applied, err := s.Net.Apply(cfg)
	switch {
	case errors.Is(err, netplan.ErrStale):
		writeErr(w, http.StatusConflict, "stale")
	case err != nil:
		writeErr(w, http.StatusBadRequest, "bad_config")
	default:
		s.Log.Info("net config applied", "generation", applied.Generation)
		writeJSON(w, http.StatusOK, applied)
	}
}

func (s *Server) putBlocklist(w http.ResponseWriter, r *http.Request) {
	if s.Net == nil {
		writeErr(w, http.StatusServiceUnavailable, "net_unavailable")
		return
	}
	ref := netplan.BlocklistRef{ID: r.PathValue("id"), SHA256: r.Header.Get(HeaderSHA256)}
	if !slices.Contains(netplan.Blocklists, ref.ID) || len(ref.SHA256) != 64 {
		writeErr(w, http.StatusBadRequest, "bad_params")
		return
	}
	b, ok := readCapped(w, r, netplan.MaxBlocklist)
	if !ok {
		return
	}
	if err := s.Net.PutBlocklist(ref, b); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_blocklist")
		return
	}
	writeJSON(w, http.StatusOK, ref)
}

func (s *Server) netState(w http.ResponseWriter, _ *http.Request) {
	if s.Net == nil {
		writeJSON(w, http.StatusOK, netplan.State{Blocklists: []netplan.BlocklistRef{}})
		return
	}
	writeJSON(w, http.StatusOK, s.Net.State())
}

func (s *Server) netEvents(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	s.events.mu.Lock()
	if s.events.cancel != nil {
		s.events.cancel()
	}
	s.events.cancel = cancel
	s.events.mu.Unlock()
	s.events.reader.Lock()
	defer s.events.reader.Unlock()
	if ctx.Err() != nil {
		writeErr(w, http.StatusServiceUnavailable, "busy")
		return
	}
	rc := http.NewResponseController(w)
	w.Header().Set("Content-Type", "application/x-ndjson")
	_ = rc.SetWriteDeadline(time.Now().Add(eventWrite))
	w.WriteHeader(http.StatusOK)
	_ = rc.Flush()
	write := func(e traffic.Event) bool {
		defer s.events.bytes.Add(-eventBytes(e))
		line, err := traffic.EncodeEvent(e)
		if err != nil {
			return true
		}
		_ = rc.SetWriteDeadline(time.Now().Add(eventWrite))
		_, err = w.Write(line)
		return err == nil
	}
	tick := time.NewTicker(dropFlush)
	defer tick.Stop()
	for {
		if n := s.events.dropped.Swap(0); n > 0 {
			gen := uint64(0)
			if s.Net != nil {
				gen = s.Net.State().Generation
			}
			if !write(traffic.Event{Health: &traffic.Health{Part: "config", Up: true, Error: "dropped:" + strconv.FormatInt(n, 10), Generation: gen, Time: time.Now()}}) {
				s.events.dropped.Add(n)
				return
			}
			_ = rc.Flush()
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case e := <-s.events.ch:
			if !write(e) {
				return
			}
			for more := true; more; {
				select {
				case e := <-s.events.ch:
					if !write(e) {
						return
					}
				default:
					more = false
				}
			}
			_ = rc.Flush()
		}
	}
}
