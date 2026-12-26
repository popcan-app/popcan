package app

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/remote"
	"github.com/popcan-app/popcan/internal/machines/service"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/secrets/stash"
	"github.com/popcan-app/popcan/internal/settings"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/vault"
)

// meetsFor is how long a server that nobody answers waits before it begins. The new server of a lost one asks at its old
// address several times meanwhile.
const (
	meetsFor = time.Minute
	// meetsTunnelAfter spares an ordinary restart the start of the tunnel.
	meetsTunnelAfter = 10 * time.Second
)

// meets comes before anything of a main server that has others: no phone, no app, no agent and no call begins while another
// server may have taken over. It ends once one of the others still obeys this one.
func meets(ctx context.Context, cfg config.Config, log *slog.Logger, most time.Duration) error {
	if !service.Ordered(machineDir(cfg)) {
		return nil
	}
	if _, err := os.Stat(cfg.DatabasePath()); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	st, err := store.Open(ctx, cfg.DatabasePath())
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()
	a := &App{Config: cfg, Store: st, Settings: settings.New(st.Q, time.Now, settings.Builtin), Log: log}
	if joined, err := a.joinedMachines(ctx); err != nil || !joined || !a.machinesOn(ctx) {
		return err
	}
	a.Surfaces.Stash = vault.New(st, vault.NewKeyring(vault.KeyPath(cfg.DataDir)), time.Now, os.Getenv)
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	s, err := service.New(ctx, service.Options{
		Store: st, Secrets: stash.New(a.Surfaces.Stash), Dir: machineDir(cfg), Phone: fleet.PhoneID, Here: remote.Place{Phone: helperPhone(cfg, log)},
		On: a.machinesOn, Name: a.machineName, Addresses: func(context.Context) wire.Addresses { return wire.Addresses{} },
		Version: Version, From: api.AddressOf, Log: log,
	})
	if s != nil {
		defer func() { _ = s.Close() }()
	}
	if err != nil {
		return err
	}
	l, err := (&net.ListenConfig{}).Listen(ctx, "tcp", cfg.Listen)
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: meetsPage(s), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: time.Minute, MaxHeaderBytes: 16 << 10}
	served := make(chan struct{})
	go func() {
		defer close(served)
		_ = srv.Serve(l)
	}()
	defer func() {
		// A new main server waits for the answer that this one heard of it.
		end, stop := context.WithTimeout(context.WithoutCancel(ctx), requestsFinish)
		defer stop()
		_, _ = srv.Shutdown(end), srv.Close()
		<-served
	}()
	if err := a.newTunnel(ctx); err != nil {
		return err
	}
	if a.tunnel.On(ctx) {
		// Some of the others may find this server only through it.
		up := make(chan struct{})
		go func() {
			defer close(up)
			select {
			case <-ctx.Done():
			case <-time.After(meetsTunnelAfter):
				a.tunnel.Run(ctx)
			}
		}()
		defer func() {
			stop()
			<-up
		}()
	}
	log.Info("asking the other servers whether another one took over", "most", most)
	replaced, err := s.Meet(ctx, most)
	if replaced {
		log.Warn("another server took over, so nothing begins here")
	}
	return err
}

func meetsPage(s *service.Service) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case wire.LinkPath:
			s.ServeLink(w, r)
			return
		case wire.RemovedPath:
			s.ServeRemoved(w, r)
			return
		case wire.NewerPath:
			s.ServeNewer(w, r)
			return
		}
		neverStored(w)
		if r.URL.Path == machines.AsidePath && r.Method == http.MethodGet {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(machines.MainAside{State: "main"})
			return
		}
		showAside(w, r, asideSaid{Title: "Popcan is starting", Text: "It asks your other servers first whether another one took over. This takes a minute at most.", Again: true})
	})
}

func neverStored(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
}

func showAside(w http.ResponseWriter, r *http.Request, said asideSaid) {
	h := w.Header()
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'")
	h.Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusServiceUnavailable)
	if r.Method != http.MethodHead {
		_ = asidePage.Execute(w, said)
	}
}
