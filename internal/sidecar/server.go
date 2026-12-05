package sidecar

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/traffic"
)

const (
	DefaultMaxTunnels = 16
	DefaultMaxUploads = 4
	tunnelReadLimit   = 1 << 20
)

type Server struct {
	Token      string
	Dialer     Dialer
	Log        *slog.Logger
	MaxTunnels int
	MaxUploads int
	MaxUpload  int64
	Net        NetPlane

	once    sync.Once
	tunnels chan struct{}
	uploads chan struct{}
	digest  [32]byte
	events  eventQueue
}

func (s *Server) init() {
	s.once.Do(func() {
		if s.MaxTunnels <= 0 {
			s.MaxTunnels = DefaultMaxTunnels
		}
		if s.MaxUploads <= 0 {
			s.MaxUploads = DefaultMaxUploads
		}
		if s.MaxUpload <= 0 || s.MaxUpload > deviceapi.MaxUploadSize {
			s.MaxUpload = deviceapi.MaxUploadSize
		}
		if s.Log == nil {
			s.Log = slog.New(slog.DiscardHandler)
		}
		s.tunnels = make(chan struct{}, s.MaxTunnels)
		s.uploads = make(chan struct{}, s.MaxUploads)
		s.digest = sha256.Sum256([]byte(s.Token))
		s.events.ch = make(chan traffic.Event, EventQueue)
	})
}

func (s *Server) Handler() http.Handler {
	s.init()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/health", s.health)
	mux.HandleFunc("GET /v1/hello", s.hello)
	mux.HandleFunc("GET /v1/proto", s.proto)
	mux.HandleFunc("GET /v1/sockets/{name}", s.side)
	mux.HandleFunc("PUT /v1/packages/uploads", s.upload)
	s.netRoutes(mux)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.authorized(r) {
			writeErr(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func (s *Server) authorized(r *http.Request) bool {
	if len(s.Token) < MinTokenLen {
		return false
	}
	h := r.Header.Get("Authorization")
	tok, ok := strings.CutPrefix(h, "Bearer ")
	if !ok {
		return false
	}
	got := sha256.Sum256([]byte(strings.TrimSpace(tok)))
	return subtle.ConstantTimeCompare(got[:], s.digest[:]) == 1
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code}})
}

func wantPeer(r *http.Request) (uint32, bool, error) {
	v := r.URL.Query().Get("peer")
	if v == "" {
		return 0, false, nil
	}
	n, err := strconv.ParseUint(v, 10, 32)
	if err != nil {
		return 0, false, deviceapi.ErrInvalid
	}
	return uint32(n), true, nil
}

func (s *Server) dial(ctx context.Context, r *http.Request, sock Socket) (net.Conn, error) {
	want, pinned, err := wantPeer(r)
	if err != nil {
		return nil, err
	}
	conn, err := s.Dialer.Dial(ctx, sock)
	if err != nil {
		return nil, err
	}
	if pinned {
		if uid, ok := peerUID(conn); !ok || uid != want {
			_ = conn.Close()
			s.Log.Warn("socket peer mismatch", "socket", string(sock))
			return nil, ErrPeer
		}
	}
	return conn, nil
}

func (s *Server) dialFailed(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrPeer):
		writeErr(w, http.StatusBadGateway, "peer_mismatch")
	case errors.Is(err, deviceapi.ErrInvalid):
		writeErr(w, http.StatusBadRequest, "bad_params")
	default:
		writeErr(w, http.StatusServiceUnavailable, "device_unavailable")
	}
}

func (s *Server) dialDevice(ctx context.Context, r *http.Request) (*deviceapi.Client, *uint32, error) {
	conn, err := s.dial(ctx, r, SocketDevice)
	if err != nil {
		return nil, nil, err
	}
	var seen *uint32
	if uid, ok := peerUID(conn); ok {
		seen = &uid
	}
	c, err := deviceapi.New(ctx, conn, deviceapi.Options{HelloTimeout: 5 * time.Second})
	return c, seen, err
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	c, seen, err := s.dialDevice(ctx, r)
	if errors.Is(err, ErrPeer) || errors.Is(err, deviceapi.ErrInvalid) {
		s.dialFailed(w, err)
		return
	}
	if err != nil {
		writeJSON(w, http.StatusOK, Health{OK: true})
		return
	}
	_ = c.Close()
	writeJSON(w, http.StatusOK, Health{OK: true, Device: true, PeerUID: seen})
}

func (s *Server) hello(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	c, _, err := s.dialDevice(ctx, r)
	if err != nil {
		s.dialFailed(w, err)
		return
	}
	defer c.Close()
	writeJSON(w, http.StatusOK, c.Hello())
}

func (s *Server) proto(w http.ResponseWriter, r *http.Request) {
	s.tunnel(w, r, SocketDevice)
}

func (s *Server) side(w http.ResponseWriter, r *http.Request) {
	sock, ok := SideSocket(r.PathValue("name"))
	if !ok {
		writeErr(w, http.StatusNotFound, "not_found")
		return
	}
	s.tunnel(w, r, sock)
}

func (s *Server) tunnel(w http.ResponseWriter, r *http.Request, sock Socket) {
	select {
	case s.tunnels <- struct{}{}:
	default:
		writeErr(w, http.StatusServiceUnavailable, "busy")
		return
	}
	defer func() { <-s.tunnels }()
	dctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	dev, err := s.dial(dctx, r, sock)
	cancel()
	if err != nil {
		s.dialFailed(w, err)
		return
	}
	defer dev.Close()
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	ws.SetReadLimit(tunnelReadLimit)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	nc := websocket.NetConn(ctx, ws, websocket.MessageBinary)
	defer nc.Close()
	pipe(nc, dev)
	s.Log.Debug("tunnel closed")
}

func pipe(a, b net.Conn) {
	done := make(chan struct{}, 2)
	cp := func(dst, src net.Conn) {
		defer func() {
			_ = recover()
			done <- struct{}{}
		}()
		_, _ = io.Copy(dst, src)
		_ = dst.Close()
		_ = src.Close()
	}
	go cp(a, b)
	go cp(b, a)
	<-done
	<-done
}

func (s *Server) upload(w http.ResponseWriter, r *http.Request) {
	h := deviceapi.UploadHeader{ID: r.URL.Query().Get("id"), Name: r.URL.Query().Get("name"), Size: r.ContentLength}
	if h.Size > s.MaxUpload {
		writeErr(w, http.StatusRequestEntityTooLarge, "too_large")
		return
	}
	if h.Validate() != nil {
		writeErr(w, http.StatusBadRequest, "bad_params")
		return
	}
	select {
	case s.uploads <- struct{}{}:
	default:
		writeErr(w, http.StatusServiceUnavailable, "busy")
		return
	}
	defer func() { <-s.uploads }()
	conn, err := s.dial(r.Context(), r, SocketPackages)
	if err != nil {
		s.dialFailed(w, err)
		return
	}
	defer conn.Close()
	res, err := deviceapi.Upload(r.Context(), conn, h, http.MaxBytesReader(w, r.Body, h.Size))
	var de *deviceapi.Error
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, res)
	case errors.As(err, &de):
		writeErr(w, http.StatusBadGateway, de.Code)
	default:
		writeErr(w, http.StatusBadGateway, "upload_failed")
	}
}

type Health struct {
	OK      bool    `json:"ok"`
	Device  bool    `json:"device"`
	PeerUID *uint32 `json:"peerUid,omitempty"`
}
