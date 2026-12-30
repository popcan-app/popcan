package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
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
	// asksAgain is how long one round of asking takes while the owner is asked too, askedFile that it is.
	asksAgain = 2 * time.Second
	askedFile = "asked.json"
)

// meets comes before anything of a main server that has others: no phone, no app, no agent and no call begins while another
// server may have taken over. It ends once one of the others still obeys this one.
func meets(ctx context.Context, cfg config.Config, log *slog.Logger, most time.Duration, with ...func(*service.Options)) error {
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
	joined, err := a.joinedMachines(ctx)
	if err != nil || !a.machinesOn(ctx) {
		return err
	}
	book, door, err := a.openPlaces(inContainer(os.Stat))
	defer door.Close()
	if err != nil {
		log.Error("the backup places are not asked whether another server took over", "error", err)
	}
	notes := notesIn(book)
	if !joined && len(notes()) == 0 {
		return nil
	}
	a.Surfaces.Stash = vault.New(st, vault.NewKeyring(vault.KeyPath(cfg.DataDir)), time.Now, os.Getenv)
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	o := service.Options{
		Store: st, Secrets: stash.New(a.Surfaces.Stash), Dir: machineDir(cfg), Phone: fleet.PhoneID, Here: remote.Place{Phone: helperPhone(cfg, log)},
		On: a.machinesOn, Name: a.machineName, Addresses: func(context.Context) wire.Addresses { return wire.Addresses{} },
		Version: Version, From: api.AddressOf, Log: log, Notes: notes, Home: func(context.Context) string {
			at, _ := writtenAddress(config.AddressFile)
			return at
		},
	}
	for _, f := range with {
		f(&o)
	}
	s, err := service.New(ctx, o)
	if s != nil {
		defer func() { _ = s.Close() }()
	}
	if err != nil {
		return err
	}
	page := meetsPage{service: s, names: a.othersNames(ctx), until: time.Now().Add(most)}
	if o.Home != nil {
		page.home = strings.TrimRight(o.Home(ctx), "/")
	}
	l, err := (&net.ListenConfig{}).Listen(ctx, "tcp", cfg.Listen)
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: &page, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: time.Minute, MaxHeaderBytes: 16 << 10}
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
	if err == nil && !replaced && joined {
		replaced, err = asksOwner(ctx, s, &page, machineDir(cfg), log)
	}
	if replaced {
		log.Warn("another server took over, so nothing begins here")
	}
	return err
}

// asksOwner holds everything back while another server may have taken over and nobody could tell. It ends with the owner's
// word at this server, or once a helper or a backup place answers.
func asksOwner(ctx context.Context, s *service.Service, page *meetsPage, dir string, log *slog.Logger) (bool, error) {
	mark := filepath.Join(dir, askedFile)
	doubts, err := s.Doubts(ctx)
	if err != nil || !doubts {
		return false, errors.Join(err, gone(mark))
	}
	if err := errors.Join(os.MkdirAll(dir, 0o700), os.WriteFile(mark, nil, 0o600)); err != nil {
		return false, err
	}
	page.asks.Store(true)
	log.Warn("this server has a new address and none of its others answers, so nothing begins until the owner says that no other one took over")
	for ctx.Err() == nil {
		replaced, err := s.Meet(ctx, asksAgain)
		if err != nil || replaced {
			return replaced, errors.Join(err, gone(mark))
		}
		if _, err := os.Stat(mark); errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		if doubts, err := s.Doubts(ctx); err != nil || !doubts {
			return false, errors.Join(err, gone(mark))
		}
	}
	return false, nil
}

func gone(name string) error {
	if err := os.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// othersNames are the other servers as the owner calls them.
func (a *App) othersNames(ctx context.Context) []string {
	list, err := a.Store.Q.MachineList(ctx)
	self, serr := a.Store.Q.MachineSelf(ctx)
	if err != nil || serr != nil {
		return nil
	}
	out := []string{}
	for _, m := range list {
		if m.ID != self.Machine {
			out = append(out, m.Name)
		}
	}
	return out
}

type meetsPage struct {
	service *service.Service
	names   []string
	until   time.Time
	asks    atomic.Bool
	// home is where this server is found at home now.
	home string
}

func (p *meetsPage) said(now time.Time) asideSaid {
	who, one, does := "its backup places", "that server", "do not answer"
	switch n := len(p.names); {
	case n == 1:
		who, does = p.names[0], "does not answer"
	case n > 1:
		who, one = strings.Join(p.names[:n-1], ", ")+" and "+p.names[n-1], "one of them"
	}
	if p.asks.Load() {
		said := asideSaid{
			Title: "Did another server take over?", Again: true,
			Text: "This server has a new address, and " + who + " " + does + ". If you made a new server from a backup meanwhile, turn this one off: else both run your phone and your apps, and messages, calls and new data end up in two places. So nothing starts here yet.",
			Join: "If no other server took over, turn on " + who + ", or your NAS if your backups go there. They look for this server in your network by themselves, and Popcan goes on within a few minutes.",
			Back: "Or, only if you are sure that no other server took over, run this here: " + takeBackCommand,
		}
		if p.home != "" {
			said.Join += " If it does not, run this on " + one + ": popcan-address " + p.home
		}
		return said
	}
	left := max(1, int((p.until.Sub(now)+time.Second-1)/time.Second))
	return asideSaid{Title: "Popcan is starting", Again: true, Text: fmt.Sprintf("It asks %s first whether another server took over. It goes on as soon as it has an answer, in %d seconds at most.", who, left)}
}

func (p *meetsPage) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case wire.LinkPath:
		p.service.ServeLink(w, r)
		return
	case wire.RemovedPath:
		p.service.ServeRemoved(w, r)
		return
	case wire.NewerPath:
		p.service.ServeNewer(w, r)
		return
	}
	neverStored(w)
	if r.URL.Path == machines.AsidePath && r.Method == http.MethodGet {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(machines.MainAside{State: "main"})
		return
	}
	showAside(w, r, p.said(time.Now()))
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
