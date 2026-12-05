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
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/popcan-app/popcan/internal/deviceapi"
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

	once    sync.Once
	tunnels chan struct{}
	uploads chan struct{}
	digest  [32]byte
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
	})
}

func (s *Server) Handler() http.Handler {
	s.init()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/health", s.health)
	mux.HandleFunc("GET /v1/hello", s.hello)
	mux.HandleFunc("GET /v1/proto", s.proto)
	mux.HandleFunc("PUT /v1/packages/uploads", s.upload)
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

func (s *Server) dialDevice(ctx context.Context) (*deviceapi.Client, error) {
	conn, err := s.Dialer.Dial(ctx, SocketDevice)
	if err != nil {
		return nil, err
	}
	return deviceapi.New(ctx, conn, deviceapi.Options{HelloTimeout: 5 * time.Second})
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	c, err := s.dialDevice(ctx)
	if err != nil {
		writeJSON(w, http.StatusOK, Health{OK: true})
		return
	}
	_ = c.Close()
	writeJSON(w, http.StatusOK, Health{OK: true, Device: true})
}

func (s *Server) hello(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	c, err := s.dialDevice(ctx)
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, "device_unavailable")
		return
	}
	defer c.Close()
	writeJSON(w, http.StatusOK, c.Hello())
}

func (s *Server) proto(w http.ResponseWriter, r *http.Request) {
	select {
	case s.tunnels <- struct{}{}:
	default:
		writeErr(w, http.StatusServiceUnavailable, "busy")
		return
	}
	defer func() { <-s.tunnels }()
	dctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	dev, err := s.Dialer.Dial(dctx, SocketDevice)
	cancel()
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, "device_unavailable")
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
	conn, err := s.Dialer.Dial(r.Context(), SocketPackages)
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, "device_unavailable")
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
	OK     bool `json:"ok"`
	Device bool `json:"device"`
}
