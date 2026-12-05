package sidecar

import (
	"errors"
	"io"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/popcan-app/popcan/internal/netplan"
	"github.com/popcan-app/popcan/internal/traffic"
)

const (
	HeaderSHA256 = "Popcan-SHA256"
	EventQueue   = 4096
)

type NetPlane interface {
	Apply(s netplan.Sidecar) (netplan.Applied, error)
	PutBlocklist(ref netplan.BlocklistRef, body []byte) error
	State() netplan.State
}

type eventQueue struct {
	ch      chan traffic.Event
	dropped atomic.Int64
	reader  sync.Mutex
}

func (s *Server) Emit(e traffic.Event) {
	s.init()
	select {
	case s.events.ch <- e:
	default:
		s.events.dropped.Add(1)
	}
}

func (s *Server) netRoutes(mux *http.ServeMux) {
	mux.HandleFunc("PUT /v1/net", s.putNet)
	mux.HandleFunc("PUT /v1/net/blocklists/{id}", s.putBlocklist)
	mux.HandleFunc("GET /v1/net/state", s.netState)
	mux.HandleFunc("GET /v1/net/events", s.netEvents)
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
	if !s.events.reader.TryLock() {
		writeErr(w, http.StatusServiceUnavailable, "busy")
		return
	}
	defer s.events.reader.Unlock()
	fl, _ := w.(http.Flusher)
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.WriteHeader(http.StatusOK)
	if fl != nil {
		fl.Flush()
	}
	write := func(e traffic.Event) bool {
		line, err := traffic.EncodeEvent(e)
		if err != nil {
			return true
		}
		if _, err := w.Write(line); err != nil {
			return false
		}
		return true
	}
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
		}
		select {
		case <-r.Context().Done():
			return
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
			if fl != nil {
				fl.Flush()
			}
		}
	}
}
