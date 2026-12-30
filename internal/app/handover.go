package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/admin"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/engine"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/gitssh"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/handover"
	"github.com/popcan-app/popcan/internal/machines/helper"
	"github.com/popcan-app/popcan/internal/machines/role"
	"github.com/popcan-app/popcan/internal/machines/service"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/run/podman"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/vault"
)

const reachWait = 10 * time.Second

func (a *App) wireMain() {
	o := handover.Options{
		Store: a.Store, Ground: a.machines.service, Data: a.Config.DataDir, Dir: machineDir(a.Config), Phone: fleet.PhoneID,
		Quiet: a.mainQuiet, Same: func(ctx context.Context) bool { return a.tunnel.On(ctx) }, Origin: a.origin, Changes: a.mainChanges, Reach: reachesPanel(a.machineHTTP()),
		Restart: a.restart, On: a.machinesOn, Now: time.Now, Log: a.Log, Digest: a.machines.digest,
		Saved: func(ctx context.Context) (time.Time, error) {
			st, err := a.Surfaces.Own.Status(ctx)
			return time.Unix(st.LastGood, 0), err
		},
	}
	m := handover.New(o)
	a.machines.main = m
	machines.RegisterMain(a.API, m, a.machines.service, a.machinesOn, a.recentOwner)
}

// mainQuiet is machines.ErrCopying while a backup runs, and machines.ErrState while something runs that a stop of the server would break.
func (a *App) mainQuiet(ctx context.Context) error {
	_, err := os.Lstat(a.Config.Path("restore", "PENDING"))
	return quiet(a.restartBusy(ctx), a.stop != nil && errors.Is(err, os.ErrNotExist))
}

func quiet(busy string, may bool) error {
	switch {
	case busy == admin.BusyBackup:
		return machines.ErrCopying
	case busy != "" || !may:
		return machines.ErrState
	}
	return nil
}

// mainChanges says what hangs on the address. A name that leads elsewhere brings all but itself along.
func (a *App) mainChanges(ctx context.Context) []machines.MainChange {
	fate := "again"
	if hasName(a.origin(ctx)) {
		fate = "goes"
	}
	address := "again"
	if a.tunnel.On(ctx) {
		address = "goes"
	}
	out := []machines.MainChange{{Thing: machines.ThingAddress, Fate: address}}
	for _, x := range []struct {
		thing machines.MainThing
		table string
	}{
		{machines.ThingPasskeys, "passkeys"}, {machines.ThingClients, "api_tokens"}, {machines.ThingHooks, "webhooks"}, {machines.ThingCalls, "call_trunks"},
	} {
		var there bool
		if err := a.Store.DB.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM "+x.table+")").Scan(&there); err == nil && there {
			out = append(out, machines.MainChange{Thing: x.thing, Fate: fate})
		}
	}
	out = append(out, machines.MainChange{Thing: machines.ThingSignIns, Fate: fate})
	if a.Settings.Bool(ctx, gitssh.KeyEnabled) {
		out = append(out, machines.MainChange{Thing: machines.ThingGit, Fate: address})
	}
	if len(a.Agents.Agent.ExternalEnabled(ctx)) > 0 {
		out = append(out, machines.MainChange{Thing: machines.ThingAgents, Fate: "again"})
	}
	return append(out, machines.MainChange{Thing: machines.ThingBackups, Fate: "stays"})
}

// hasName says whether an address has a name and not only numbers.
func hasName(origin string) bool {
	u, err := url.Parse(origin)
	if err != nil || u.Hostname() == "" {
		return false
	}
	_, err = netip.ParseAddr(u.Hostname())
	return err != nil
}

// reachesPanel asks a server for its role at an address, as the owner's browser will.
func reachesPanel(client *http.Client) func(context.Context, string) error {
	return func(ctx context.Context, panel string) error {
		ctx, stop := context.WithTimeout(ctx, reachWait)
		defer stop()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(panel, "/")+machines.AsidePath, nil)
		if err != nil {
			return err
		}
		res, err := client.Do(req)
		if err != nil {
			return err
		}
		defer func() { _ = res.Body.Close() }()
		var said machines.MainAside
		if err := json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&said); err != nil || said.State != string(role.Waits) {
			return errors.Join(err, machines.ErrState)
		}
		return nil
	}
}

// standsAt are the addresses popcan-server wrote down for this machine.
func standsAt() wire.Addresses {
	panel, ok := writtenAddress(config.AddressFile)
	if !ok {
		return wire.Addresses{UDP: []string{}}
	}
	u, err := url.Parse(panel)
	if err != nil {
		return wire.Addresses{UDP: []string{}}
	}
	return wire.Addresses{Panel: panel, UDP: []string{net.JoinHostPort(u.Hostname(), strconv.Itoa(service.Port))}}
}

// portOf is the port of an address, 0 when it names none.
func portOf(at string) int {
	u, err := url.Parse(at)
	if err != nil {
		return 0
	}
	port, _ := strconv.Atoi(u.Port())
	return port
}

// looks opens the copy of a database and its Stash without a trace beside them.
func looks(ctx context.Context, dir string) error {
	name := (&url.URL{Scheme: "file", Opaque: filepath.Join(dir, "popcan.db"), RawQuery: "mode=ro&immutable=1"}).String()
	conn, err := sql.Open("sqlite", name)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	if err := store.Readable(ctx, conn); err != nil {
		return err
	}
	return vault.Opens(ctx, conn, vault.KeyPath(dir))
}

// Aside runs a server that is not the main one and opens no database. It answers false once this one is, at once on a
// server that never moved. A role that cannot be read ends the server: it might be another one's.
func Aside(ctx context.Context, cfg config.Config, log *slog.Logger) (bool, error) {
	old := &handover.Old{Data: cfg.DataDir, Dir: machineDir(cfg), Now: time.Now, Log: log, Off: serverOff(engine.New(engine.DefaultSocket))}
	old.Link.Port = service.Port
	s := &aside{
		cfg: cfg, log: log, old: old, look: asideLook, rest: 5 * time.Second,
		meet: func(ctx context.Context) error { return meets(ctx, cfg, log, meetsFor) },
		help: func(ctx context.Context) error { return runHelper(ctx, cfg, log, true) },
		still: func(ctx context.Context) error {
			return errors.Join(old.Off(ctx), phoneOff(ctx, helperPhone(cfg, log)), appsOff(ctx, cfg, log))
		},
	}
	return s.run(ctx)
}

const (
	asideLook = time.Second
	// begunLong is how old an order to begin is that a cut kept this server from: the other one may be the main one again.
	begunLong = 2 * time.Minute
)

type aside struct {
	cfg        config.Config
	log        *slog.Logger
	old        *handover.Old
	look, rest time.Duration
	// meet comes before this server begins as the main one it was before.
	meet  func(ctx context.Context) error
	help  func(ctx context.Context) error
	still func(ctx context.Context) error
}

// part joins the roles between which nothing has to begin anew.
func part(s role.State) role.State {
	if s == role.Given || s == role.Helps {
		return role.Waits
	}
	return s
}

func (s *aside) run(ctx context.Context) (bool, error) {
	dir := machineDir(s.cfg)
	r, err := role.Read(dir)
	if err != nil {
		return true, err
	}
	if r.Orders() {
		if s.meet == nil {
			return false, nil
		}
		if err := s.meet(ctx); err != nil {
			s.log.Error("the other servers were not asked whether another one took over", "error", err)
		}
		if ctx.Err() != nil {
			return true, nil
		}
		if r, err = role.Read(dir); err != nil || r.Orders() {
			return err != nil, err
		}
	}
	l, err := (&net.ListenConfig{}).Listen(ctx, "tcp", s.cfg.Listen)
	if err != nil {
		return true, err
	}
	srv := &http.Server{Handler: s, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: time.Minute, MaxHeaderBytes: 16 << 10}
	served := make(chan struct{})
	go func() {
		defer close(served)
		_ = srv.Serve(l)
	}()
	defer func() {
		_ = srv.Close()
		<-served
	}()
	s.log.Info("listening", "addr", l.Addr().String(), "role", r.State)
	asks := r.State == role.Begun && time.Since(time.Unix(r.Since, 0)) > begunLong
	for ctx.Err() == nil {
		// What was read may still be only in the memory of this machine.
		if err := role.Settle(dir); err != nil {
			return true, err
		}
		if r, err = role.Read(dir); err != nil {
			return true, err
		}
		if r.Orders() && asks {
			_ = srv.Close()
			<-served
			return s.run(ctx)
		}
		if r.Orders() {
			s.log.Info("this server is the main one now")
			return false, nil
		}
		if err := s.while(ctx, r); err != nil && ctx.Err() == nil {
			s.log.Error("a server that is not the main one tries again", "role", r.State, "error", err)
			select {
			case <-ctx.Done():
			case <-time.After(s.rest):
			}
		}
	}
	return true, nil
}

// while does the work of one role until that is another one.
func (s *aside) while(ctx context.Context, r role.Role) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	watched := make(chan struct{})
	defer func() {
		stop()
		<-watched
	}()
	go func() {
		defer close(watched)
		t := time.NewTicker(s.look)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
			if now, err := role.Read(machineDir(s.cfg)); err != nil || part(now.State) != part(r.State) {
				stop()
				return
			}
		}
	}()
	switch r.State {
	case role.Frozen:
		return s.old.Freeze(ctx)
	case role.Begun:
		return handover.Place(context.WithoutCancel(ctx), s.cfg.DataDir, machineDir(s.cfg), wishesDir(s.cfg), time.Now())
	case role.Replaced:
		if err := s.still(ctx); err != nil {
			return err
		}
		<-ctx.Done()
		return nil
	case role.Helps:
		if err := s.off(ctx); err != nil {
			return err
		}
	case role.Given:
		if err := errors.Join(s.off(ctx), s.given()); err != nil {
			return err
		}
		gave := make(chan struct{})
		defer func() {
			stop()
			<-gave
		}()
		go func() {
			defer close(gave)
			s.gives(ctx)
		}()
	}
	return s.help(ctx)
}

func (s *aside) off(ctx context.Context) error {
	if s.old.Off == nil {
		return nil
	}
	return s.old.Off(ctx)
}

// given lets the apps here go on: the Popcan they belong to calls this machine by a name now.
func (s *aside) given() error {
	self := handover.Self(machineDir(s.cfg))
	if self == "" {
		return machines.ErrNotFound
	}
	return podman.Adopt(machineDir(s.cfg), self)
}

func (s *aside) gives(ctx context.Context) {
	for ctx.Err() == nil {
		err := s.old.Give(ctx)
		if err == nil || ctx.Err() != nil {
			return
		}
		s.log.Error("the other server was not told yet that it is the main one", "error", err)
		select {
		case <-ctx.Done():
		case <-time.After(s.rest):
		}
	}
}

var asideSteps = map[role.State]machines.MainStep{role.Frozen: machines.MainLast, role.Given: machines.MainBegins, role.Begun: machines.MainBegins}

func (s *aside) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == wire.LinkPath {
		s.old.ServeHTTP(w, r)
		return
	}
	h := w.Header()
	neverStored(w)
	at, err := role.Read(machineDir(s.cfg))
	if err != nil {
		http.Error(w, "this server cannot say what it is", http.StatusServiceUnavailable)
		return
	}
	if r.URL.Path == machines.AsidePath && r.Method == http.MethodGet {
		state := string(at.State)
		if at.Orders() {
			state = "main"
		}
		h.Set("Content-Type", "application/json")
		said := machines.MainAside{State: state, Step: string(asideSteps[at.State]), Since: at.Since, Panel: at.Panel, Code: at.Code}
		if w := silent(at, s.old.Waits(), time.Now()); w != nil {
			if said.Code = "asked"; !w.Asked {
				said.Code, said.Until = "silent", w.Back.Unix()
			}
		}
		_ = json.NewEncoder(w).Encode(said)
		return
	}
	if r.URL.Path == wire.NewerPath {
		var n wire.Newer
		if r.Method != http.MethodPost || wire.Decode(r.Body, 4096, &n) != nil {
			http.NotFound(w, r)
			return
		}
		heard, err := handover.HearNewer(machineDir(s.cfg), n)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		h.Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(heard)
		return
	}
	now := time.Now()
	showAside(w, r, standing(at, silent(at, s.old.Waits(), now), now))
}

// silent is what is known of a server that has to begin and has said nothing for a while.
func silent(r role.Role, w *handover.Waiting, now time.Time) *handover.Waiting {
	if r.State != role.Given || w == nil || now.Sub(w.Heard) < asideSilent {
		return nil
	}
	return w
}

type asideSaid struct {
	Title, Text, Panel, Join, Back string
	Again                          bool
}

const (
	takeBackCommand = "podman exec popcan popcan take-back --the-other-is-off"
	// asideLate is when a server that gave the role away says that nobody took it, as the panel does.
	asideLate = 10 * time.Minute
	// asideSilent is when it says that the other one does not answer.
	asideSilent = 30 * time.Second
)

func standing(r role.Role, silent *handover.Waiting, now time.Time) asideSaid {
	name := r.Name
	if name == "" {
		name = "another server"
	}
	switch r.State {
	case role.Frozen, role.Begun:
		return asideSaid{Title: "Popcan is moving", Text: "The last part of your data goes over now. This takes a few minutes.", Again: true}
	case role.Given, role.Helps:
		switch {
		case silent != nil && !silent.Asked:
			return asideSaid{Title: "The other server does not answer", Again: true, Text: "Popcan was to go on on " + name + ", which was not asked to begin yet, so nothing runs twice. If it says nothing, Popcan is back here " + inAbout(silent.Back.Sub(now)) + ", with everything."}
		case silent != nil:
			return asideSaid{
				Title: "The other server does not answer", Again: true, Panel: panelLink(r.Panel),
				Text: "Popcan was to go on on " + name + ". It was asked to begin and may have done so, so this server waits for it and does not take over by itself. Look whether that server runs. A restart takes a few minutes.",
				Back: "Only if it stays off for good, run this here: " + takeBackCommand,
			}
		}
		if r.State == role.Given && now.Sub(time.Unix(r.Since, 0)) > asideLate {
			return asideSaid{
				Title: "Nobody took over yet", Text: "This server gave Popcan to " + name + " and has not heard of it since. Look whether that server runs.", Panel: panelLink(r.Panel), Again: true,
				Back: "Only if it stays off for good, run this here: " + takeBackCommand,
			}
		}
		if r.State == role.Given {
			return asideSaid{Title: "Popcan is moving", Text: "It starts on " + name + " now.", Panel: panelLink(r.Panel), Again: true}
		}
		p := asideSaid{Title: "Popcan moved to " + name, Text: "This server helps it now. Your phone and apps stay where they are.", Panel: panelLink(r.Panel)}
		p.Back = "If the other server is lost, a new server made from your newest backup keeps more. To go on here with the data from before the move, turn the other one off and run: " + takeBackCommand
		return p
	case role.Replaced:
		return asideSaid{
			Join:  "To let this server help the new one, make a code for a machine in the panel there and run here: popcan-join <address of the panel> <code>. It asks before it changes anything, and the data here is kept.",
			Title: "Another server took over", Text: "This Popcan runs on " + name + " now, so this server stopped its phone and apps. Its data is still here. If that was not you, do not sign in there.", Panel: panelLink(r.Panel),
			Back: "To use this server again, turn the other one off and run: " + takeBackCommand,
		}
	}
	return asideSaid{Title: "This server helps your Popcan", Text: "The panel is on another server.", Panel: panelLink(r.Panel)}
}

func inAbout(d time.Duration) string {
	if d <= time.Minute {
		return "in a minute"
	}
	return fmt.Sprintf("in about %d minutes", int((d+time.Minute-1)/time.Minute))
}

func panelLink(at string) string {
	if u, err := url.Parse(at); err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Host == "" {
		return ""
	}
	return at
}

var asidePage = template.Must(template.New("aside").Parse(`<!doctype html>
<html lang="en">
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
{{if .Again}}<meta http-equiv="refresh" content="5">{{end}}
<title>{{.Title}}</title>
<style>body{font:16px/1.5 system-ui,sans-serif;max-width:32rem;margin:15vh auto 0;padding:0 1.5rem;color:#1a1a1a;background:#fff}h1{font-size:1.5rem}a{color:inherit}small{color:#666}@media (prefers-color-scheme:dark){body{color:#eee;background:#161616}small{color:#999}}</style>
<h1>{{.Title}}</h1>
<p>{{.Text}}</p>
{{if .Panel}}<p><a href="{{.Panel}}">Open {{.Panel}}</a></p>{{end}}
{{if .Join}}<p>{{.Join}}</p>{{end}}
{{if .Back}}<p><small>{{.Back}}</small></p>{{end}}
</html>
`))

// ofServer are the labels of what only the main server runs, a container before the one whose network it shares.
var ofServer = []string{"app.popcan.tunnel.role=helper", "app.popcan.tunnel", "app.popcan.voice", "app.popcan.agent", "app.popcan.runner", "app.popcan.backup"}

// serverOff stops the containers a server leaves when it does not end by itself.
func serverOff(e *engine.Engine) func(context.Context) error {
	return func(ctx context.Context) error {
		for _, label := range ofServer {
			var list []struct {
				ID string `json:"Id"`
			}
			if err := e.Do(ctx, http.MethodGet, "/containers/json", engine.Filters(map[string][]string{"label": {label}}), nil, &list); err != nil {
				return err
			}
			for _, c := range list {
				if err := e.Do(ctx, http.MethodPost, "/containers/"+url.PathEscape(c.ID)+"/stop", url.Values{"t": {"10"}}, nil, nil); err != nil && !errors.Is(err, engine.ErrMissing) && !errors.Is(err, engine.ErrNotModified) {
					return err
				}
			}
		}
		return nil
	}
}

func phoneOff(ctx context.Context, p devices.Provider) error {
	list, err := p.List(ctx)
	if err != nil {
		return err
	}
	for _, d := range list {
		if d.State != devices.Stopped {
			if err := p.Stop(ctx, d.ID); err != nil && !errors.Is(err, devices.ErrNotFound) {
				return err
			}
		}
	}
	return nil
}

func appsOff(ctx context.Context, cfg config.Config, log *slog.Logger) error {
	rt, err := helperApps(cfg, log)
	if err != nil {
		return err
	}
	list, err := rt.State(ctx)
	if err != nil {
		return err
	}
	for _, x := range list {
		if x.State != run.Stopped && !x.Before {
			err = errors.Join(err, rt.Stop(ctx, x.App, x.Placement))
		}
	}
	return err
}

// TakeBack makes this server the main one again on the owner's word. One that runs hears of it by itself.
func TakeBack(cfg config.Config, out io.Writer) error {
	was, err := role.Read(machineDir(cfg))
	if err != nil {
		return err
	}
	if was.Orders() {
		// The server waits for this word before it begins.
		if err := os.Remove(filepath.Join(machineDir(cfg), askedFile)); err == nil {
			_, err = fmt.Fprintln(out, "Popcan starts here now, with its phone and its apps")
			return err
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if err := handover.TakeBack(machineDir(cfg), cfg.DataDir, time.Now()); err != nil {
		return err
	}
	anewStatistics(cfg)
	// After a way back that failed root may have given this machine the container of a helper.
	if err := helper.WishRole(wishesDir(cfg), true); err != nil {
		return err
	}
	data := "from before the move"
	if was.State == role.Replaced {
		data = "as it was when the other server took over"
	}
	_, err = fmt.Fprintf(out, "this server is the main one again, with its data %s; the other one stops when it comes on again and this one reaches it, so leave it off until you need it\n", data)
	return err
}

// mainOnly refuses what only the main server may do, since another one writes a database that nobody reads any more.
func mainOnly(cfg config.Config) error {
	r, err := role.Read(machineDir(cfg))
	if err != nil {
		return err
	}
	if !r.Orders() {
		return fmt.Errorf("this server is not the main one now; run this on %q: %w", r.Name, machines.ErrState)
	}
	return nil
}
