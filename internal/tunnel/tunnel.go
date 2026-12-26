// Package tunnel opens Popcan to the internet under a domain the owner has at Cloudflare, through a tunnel in the
// owner's own account.
package tunnel

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/tunnel/fence"
)

// Image is cloudflared 2026.12.2 for amd64 and arm64.
const Image = "docker.io/cloudflare/cloudflared@sha256:1984c699f48667554b8249e4f4953bf3d217ec20a9f6974a3770fb79712087e4"

// TokenURL opens Cloudflare's form for a new token with the three rights Popcan needs filled in.
const TokenURL = "https://dash.cloudflare.com/profile/api-tokens?permissionGroupKeys=%5B%7B%22key%22%3A%22argotunnel%22%2C%22type%22%3A%22edit%22%7D%2C%7B%22key%22%3A%22dns%22%2C%22type%22%3A%22edit%22%7D%2C%7B%22key%22%3A%22zone%22%2C%22type%22%3A%22read%22%7D%5D&accountId=%2A&zoneId=all&name=Popcan"

const (
	secretName = "Cloudflare"
	reader     = "Tunnel"
	workWait   = 3 * time.Minute
	retryFirst = 5 * time.Second
	retryMost  = 5 * time.Minute
	steady     = time.Minute
)

var (
	ErrNames    = errors.New("names")
	ErrTaken    = errors.New("taken")
	ErrZone     = errors.New("zone")
	ErrExists   = errors.New("exists")
	ErrNone     = errors.New("none")
	ErrWorking  = errors.New("working")
	ErrNoHost   = errors.New("unavailable")
	ErrHelper   = errors.New("helper")
	ErrSettings = errors.New("settings")
)

const (
	StateOff         = "off"
	StateUnavailable = "unavailable"
	StateWorking     = "working"
	StateConnecting  = "connecting"
	StateConnected   = "connected"
	StateUnfinished  = "unfinished"
)

type Status struct {
	State   string `json:"state" enum:"off,unavailable,working,connecting,connected,unfinished" doc:"unavailable: this server cannot run containers. unfinished: setting up or taking back did not end; what Popcan made is still at Cloudflare"`
	Problem string `json:"problem,omitempty" enum:"helper" doc:"The helper does not start; Popcan goes on trying"`
	Zone    string `json:"zone,omitempty"`
	Panel   string `json:"panel,omitempty" doc:"The host name of the panel"`
	Pages   string `json:"pages,omitempty" doc:"The host name of published pages"`
	Doing   string `json:"doing,omitempty" enum:"connect,disconnect" doc:"What is going on while the state is working"`
	Since   int64  `json:"since,omitempty" doc:"Since when Popcan is connecting"`

	EarlierPanel string     `json:"earlierPanel,omitempty" doc:"The address of the panel that comes back when the tunnel goes"`
	EarlierPages string     `json:"earlierPages,omitempty" doc:"The address of published pages that comes back when the tunnel goes"`
	Failed       *FailedTry `json:"failed,omitempty" doc:"The last try, when it did not work; gone after one that did"`
}

const (
	DoingConnect    = "connect"
	DoingDisconnect = "disconnect"
	codeOther       = "failed"
)

type FailedTry struct {
	Doing string `json:"doing" enum:"connect,disconnect"`
	Code  string `json:"code" doc:"The code the request answered with, or failed"`
	At    int64  `json:"at"`
}

// TakenError names the host that has a record already.
type TakenError struct{ Pages bool }

func (e *TakenError) Error() string { return ErrTaken.Error() }
func (e *TakenError) Unwrap() error { return ErrTaken }

// Runtime runs the tunnel's helper behind its fence.
type Runtime interface {
	Prepare(ctx context.Context) error
	Run(ctx context.Context, key string, carry func(context.Context, io.ReadWriteCloser) error) error
	Sweep(ctx context.Context) error
}

type Settings interface {
	Get(ctx context.Context, key string) string
	Set(ctx context.Context, key, value string) error
}

type Deps struct {
	Q        *db.Queries
	Secrets  secrets.Store
	Settings Settings
	// Runtime is nil where the server cannot run containers.
	Runtime Runtime
	// Panel, Pages and Apps are where the server's own three ports are.
	Panel, Pages, Apps string
	// Names answers the label of every app that has a page and may be opened, with the app behind it.
	Names func(ctx context.Context) (map[string]string, error)
	// AppsOn says whether apps on the server are on. Without it they are.
	AppsOn func(ctx context.Context) bool
	Now    func() time.Time
	Log    *slog.Logger
}

type Service struct {
	d    Deps
	base string
	hc   *http.Client

	work sync.Mutex
	kick chan struct{}

	mu      sync.Mutex
	doing   string
	since   time.Time
	ready   int
	problem string
	stop    context.CancelFunc
	stopped chan struct{}
	names   names
}

// names is how the work on names of apps goes.
type names struct {
	kick    chan struct{}
	stop    context.CancelFunc
	problem string
	wait    time.Duration
	after   time.Time
	// again has every name compared with Cloudflare at the next turn.
	again bool
}

func New(d Deps) *Service {
	return &Service{d: d, base: apiBase, hc: newHTTP(), kick: make(chan struct{}, 1), names: names{kick: make(chan struct{}, 1)}}
}

func (s *Service) client(token string) (client, error) {
	token = strings.TrimSpace(token)
	if len(token) > maxToken || !tokenText.MatchString(token) {
		return client{}, ErrToken
	}
	return client{base: s.base, hc: s.hc, token: token}, nil
}

func (s *Service) row(ctx context.Context) (db.Tunnel, bool, error) {
	t, err := s.d.Q.TunnelGet(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return t, false, nil
	}
	return t, err == nil, err
}

func (s *Service) Status(ctx context.Context) (Status, error) {
	t, on, err := s.row(ctx)
	if err != nil {
		return Status{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st := Status{State: StateOff, Zone: t.ZoneName, Panel: t.Panel, Pages: t.Pages, Doing: s.doing, EarlierPanel: t.OldOrigin, EarlierPages: t.OldPagesOrigin}
	if f, err := s.d.Q.TunnelTryGet(ctx); err == nil && s.doing == "" {
		st.Failed = &FailedTry{Doing: f.Doing, Code: f.Code, At: f.At}
	}
	switch {
	case s.doing != "":
		st.State = StateWorking
	case s.d.Runtime == nil:
		st.State = StateUnavailable
	case on && t.Ready == 0:
		st.State = StateUnfinished
	case on && s.ready > 0:
		st.State = StateConnected
	case on:
		st.State, st.Problem = StateConnecting, s.problem
		if !s.since.IsZero() {
			st.Since = s.since.Unix()
		}
	}
	return st, nil
}

// On says whether the tunnel is set up, for whoever keeps its image.
func (s *Service) On(ctx context.Context) bool {
	_, on, err := s.row(ctx)
	return err == nil && on
}

// Zones lists the domains a token reaches. Nothing is kept.
func (s *Service) Zones(ctx context.Context, token string) ([]Zone, error) {
	c, err := s.client(token)
	if err != nil {
		return nil, err
	}
	return c.zones(ctx)
}

type Choice struct {
	Token string
	Zone  string
	// Panel and Pages are single labels below the zone; no pages name leaves the pages address as it is.
	Panel, Pages string
}

var label = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

func (c Choice) hosts(zone string) (panel, pages string, err error) {
	if !label.MatchString(c.Panel) || c.Pages != "" && !label.MatchString(c.Pages) || c.Panel == c.Pages || len(c.Panel)+len(c.Pages)+len(zone) > 200 {
		return "", "", ErrNames
	}
	if c.Pages != "" {
		pages = c.Pages + "." + zone
	}
	return c.Panel + "." + zone, pages, nil
}

func (s *Service) begin(ctx context.Context, doing string) (func(error), error) {
	free, err := s.hold()
	if err != nil {
		return nil, err
	}
	s.set(func() { s.doing = doing })
	return func(err error) {
		s.keep(context.WithoutCancel(ctx), doing, err)
		s.set(func() { s.doing = "" })
		free()
	}, nil
}

// keep stores why a try did not work, for whoever opens the page later. The answer that there is a tunnel already, or
// none, is no failed try.
func (s *Service) keep(ctx context.Context, doing string, err error) {
	switch {
	case errors.Is(err, ErrExists), errors.Is(err, ErrNone):
		return
	case err == nil:
		err = s.d.Q.TunnelTryDrop(ctx)
	default:
		err = s.d.Q.TunnelTryPut(ctx, db.TunnelTryPutParams{Doing: doing, Code: codeOf(err), At: s.d.Now().Unix()})
	}
	if err != nil {
		s.d.Log.Warn("tunnel: how the last try ended is not stored", "err", err)
	}
}

func (s *Service) set(f func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f()
}

// Connect makes the tunnel and the records at Cloudflare and gives Popcan the two addresses. It never touches a record
// that is there already, and takes back what it made when a step fails.
func (s *Service) Connect(ctx context.Context, c Choice) (err error) {
	if s.d.Runtime == nil {
		return ErrNoHost
	}
	cf, err := s.client(c.Token)
	if err != nil {
		return err
	}
	end, err := s.begin(ctx, DoingConnect)
	if err != nil {
		return err
	}
	defer func() { end(err) }()
	if _, on, err := s.row(ctx); err != nil {
		return err
	} else if on {
		return ErrExists
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), workWait)
	defer cancel()
	zones, err := cf.zones(ctx)
	if err != nil {
		return err
	}
	var zone Zone
	for _, z := range zones {
		if z.ID == c.Zone {
			zone = z
		}
	}
	if zone.ID == "" {
		return ErrZone
	}
	panel, pages, err := c.hosts(zone.Name)
	if err != nil {
		return err
	}
	for _, host := range []string{panel, pages} {
		if host == "" {
			continue
		}
		if there, err := cf.records(ctx, zone.ID, host); err != nil {
			return named(err)
		} else if len(there) > 0 {
			return &TakenError{Pages: host == pages}
		}
	}
	if err := s.d.Runtime.Prepare(ctx); err != nil {
		s.d.Log.Warn("tunnel: the helper's image is not here", "err", err)
		return ErrHelper
	}
	token, err := s.d.Secrets.Put(ctx, "", secrets.Secret{Kind: secrets.KindKey, Name: secretName, Username: zone.Name, Value: cf.token, Private: true})
	if err != nil {
		return err
	}
	name := "popcan-" + strings.TrimPrefix(ids.New("x_"), "x_")
	if err := s.d.Q.TunnelAdd(ctx, db.TunnelAddParams{
		Account: zone.account, Zone: zone.ID, ZoneName: zone.Name, Name: name, Panel: panel, Pages: pages, TokenSecret: token,
		OldOrigin: s.d.Settings.Get(ctx, "server.origin"), OldPagesOrigin: s.d.Settings.Get(ctx, "server.pagesOrigin"), CreatedAt: s.d.Now().Unix(),
	}); err != nil {
		return errors.Join(err, s.d.Secrets.Delete(ctx, token))
	}
	if err := s.make(ctx, cf); err != nil {
		if terr := s.takeBack(ctx, cf); terr != nil {
			s.d.Log.Warn("tunnel: what was made at Cloudflare is still there", "err", terr)
		}
		return err
	}
	s.wake()
	return nil
}

func (s *Service) make(ctx context.Context, cf client) error {
	t, _, err := s.row(ctx)
	if err != nil {
		return err
	}
	save := func() error {
		return s.d.Q.TunnelMade(ctx, db.TunnelMadeParams{Tunnel: t.Tunnel, PanelRecord: t.PanelRecord, PagesRecord: t.PagesRecord, KeySecret: t.KeySecret, Ready: t.Ready})
	}
	if t.Tunnel, err = cf.addTunnel(ctx, t.Account, t.Name); err != nil {
		return err
	}
	if err := save(); err != nil {
		return err
	}
	if err := routes(ctx, cf, t, false); err != nil {
		return err
	}
	key, err := cf.key(ctx, t.Account, t.Tunnel)
	if err != nil {
		return err
	}
	if t.KeySecret, err = s.d.Secrets.Put(ctx, "", secrets.Secret{Kind: secrets.KindKey, Name: secretName + " tunnel", Username: t.Panel, Value: key, Private: true}); err != nil {
		return err
	}
	if err := save(); err != nil {
		return err
	}
	if t.PanelRecord, err = cf.addRecord(ctx, t.Zone, t.Panel, t.Tunnel, t.Name); err != nil {
		return err
	}
	if err := save(); err != nil {
		return err
	}
	if t.Pages != "" {
		if t.PagesRecord, err = cf.addRecord(ctx, t.Zone, t.Pages, t.Tunnel, t.Name); err != nil {
			return err
		}
	}
	if err := s.address(ctx, "https://"+t.Panel, t.Pages); err != nil {
		return ErrSettings
	}
	t.Ready = 1
	return save()
}

func (s *Service) address(ctx context.Context, origin, pages string) error {
	if pages != "" {
		if err := s.d.Settings.Set(ctx, "server.pagesOrigin", ""); err != nil {
			return err
		}
	}
	if err := s.d.Settings.Set(ctx, "server.origin", origin); err != nil {
		return err
	}
	if pages == "" {
		return nil
	}
	return s.d.Settings.Set(ctx, "server.pagesOrigin", "https://"+pages)
}

// Disconnect stops the helper and takes away what Popcan made at Cloudflare, with the kept token or a new one. leave
// forgets it here and leaves Cloudflare as it is.
func (s *Service) Disconnect(ctx context.Context, token string, leave bool) (err error) {
	end, err := s.begin(ctx, DoingDisconnect)
	if err != nil {
		return err
	}
	defer func() { end(err) }()
	t, on, err := s.row(ctx)
	if err != nil {
		return err
	}
	if !on {
		return ErrNone
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), workWait)
	defer cancel()
	var cf client
	if !leave {
		if token == "" {
			if token, err = s.d.Secrets.Value(ctx, t.TokenSecret, reader); err != nil {
				return ErrToken
			}
		}
		if cf, err = s.client(token); err != nil {
			return err
		}
	}
	if !leave {
		if err := cf.reaches(ctx, t.Account); err != nil {
			return err
		}
		if _, err := cf.records(ctx, t.Zone, t.Panel); err != nil && !errors.Is(err, errGone) {
			return err
		}
	}
	if err := s.d.Q.TunnelMade(ctx, db.TunnelMadeParams{Tunnel: t.Tunnel, PanelRecord: t.PanelRecord, PagesRecord: t.PagesRecord, KeySecret: t.KeySecret}); err != nil {
		return err
	}
	s.halt()
	if leave {
		return s.forget(ctx, t)
	}
	return s.takeBack(ctx, cf)
}

func (s *Service) takeBack(ctx context.Context, cf client) error {
	t, on, err := s.row(ctx)
	if err != nil || !on {
		return err
	}
	if t.Tunnel == "" {
		if t.Tunnel, err = cf.findTunnel(ctx, t.Account, t.Name); err != nil && !errors.Is(err, errGone) {
			return err
		}
	}
	records := map[string]string{t.Panel: t.PanelRecord, t.Pages: t.PagesRecord}
	apps, err := s.d.Q.TunnelNames(ctx)
	if err != nil {
		return err
	}
	for _, n := range apps {
		if n.Taken == 0 {
			records[n.Host] = n.Record
		}
	}
	for host, id := range records {
		if host == "" || t.Tunnel == "" {
			continue
		}
		if err := cf.dropOurs(ctx, t, host, id); err != nil {
			return err
		}
	}
	if t.Tunnel != "" {
		if err := cf.dropTunnel(ctx, t.Account, t.Tunnel); err != nil && !errors.Is(err, errGone) {
			return err
		}
	}
	return s.forget(ctx, t)
}

func ours(r record, t db.Tunnel, id string) bool {
	return (r.ID == id || r.Comment == t.Name) && r.Type == "CNAME" && strings.EqualFold(r.Content, t.Tunnel+target)
}

// dropOurs takes away the record Popcan made under a name, and no other.
func (c client) dropOurs(ctx context.Context, t db.Tunnel, host, id string) error {
	there, err := c.records(ctx, t.Zone, host)
	if errors.Is(err, errGone) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, r := range there {
		if !ours(r, t, id) {
			continue
		}
		if err := c.dropRecord(ctx, t.Zone, r.ID); err != nil && !errors.Is(err, errGone) {
			return err
		}
	}
	return nil
}

func (s *Service) forget(ctx context.Context, t db.Tunnel) error {
	s.backApps(ctx, t)
	if t.Pages != "" && s.d.Settings.Get(ctx, "server.pagesOrigin") == "https://"+t.Pages {
		s.back(ctx, "server.pagesOrigin", "")
	}
	if s.d.Settings.Get(ctx, "server.origin") == "https://"+t.Panel {
		s.back(ctx, "server.origin", t.OldOrigin)
	}
	if t.Pages != "" && t.OldPagesOrigin != "" && s.d.Settings.Get(ctx, "server.pagesOrigin") == "" {
		s.back(ctx, "server.pagesOrigin", t.OldPagesOrigin)
	}
	for _, id := range []string{t.TokenSecret, t.KeySecret} {
		if id != "" {
			if err := s.d.Secrets.Delete(ctx, id); err != nil {
				return err
			}
		}
	}
	return s.d.Q.TunnelDrop(ctx)
}

func (s *Service) back(ctx context.Context, key, value string) {
	if err := s.d.Settings.Set(ctx, key, value); err != nil {
		s.d.Log.Warn("tunnel: the address from before does not fit any more", "key", key)
	}
}

func (s *Service) wake() {
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

// Forget ends the helper after a reset of Popcan. What is at Cloudflare stays there.
func (s *Service) Forget() { s.halt() }

// halt ends the helper and waits until it is gone.
func (s *Service) halt() {
	s.mu.Lock()
	stop, stopped := s.stop, s.stopped
	s.mu.Unlock()
	if stop != nil {
		stop()
		<-stopped
	}
	s.set(func() { s.since = time.Time{} })
}

// Run keeps the helper up while the tunnel is set up.
func (s *Service) Run(ctx context.Context) {
	if s.d.Runtime == nil {
		return
	}
	swept := false
	wait := retryFirst
	for {
		if !swept {
			swept = s.d.Runtime.Sweep(ctx) == nil
		}
		var again time.Duration
		if key, ok := s.key(ctx); ok {
			from := time.Now()
			s.once(ctx, key)
			if time.Since(from) > steady {
				wait = retryFirst
			}
			again, wait = wait, min(2*wait, retryMost)
		} else {
			again, wait = retryMost, retryFirst
		}
		var later <-chan time.Time
		if s.up(ctx) {
			later = time.After(again)
		}
		select {
		case <-ctx.Done():
			return
		case <-later:
		case <-s.kick:
			wait = retryFirst
		}
	}
}

func (s *Service) up(ctx context.Context) bool {
	t, on, err := s.row(ctx)
	return err != nil || on && t.Ready == 1
}

func (s *Service) key(ctx context.Context) (string, bool) {
	t, on, err := s.row(ctx)
	if err != nil || !on || t.Ready == 0 {
		return "", false
	}
	key, err := s.d.Secrets.Value(ctx, t.KeySecret, reader)
	if err != nil {
		s.d.Log.Warn("tunnel: its key cannot be read", "err", err)
		s.set(func() { s.problem = ErrHelper.Error() })
		return "", false
	}
	return key, true
}

func (s *Service) once(ctx context.Context, key string) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stopped := make(chan struct{})
	over := false
	s.set(func() {
		s.stop, s.stopped = cancel, stopped
		if s.since.IsZero() {
			s.since = s.d.Now()
		}
	})
	defer func() {
		s.set(func() { s.stop, s.stopped, s.ready, over = nil, nil, 0, true })
		close(stopped)
	}()
	// Disconnect may have come between reading the key and this.
	if !s.up(ctx) {
		return
	}
	err := s.d.Runtime.Run(ctx, key, func(ctx context.Context, rw io.ReadWriteCloser) error {
		return fence.Outside(ctx, rw, fence.Ends{Panel: s.d.Panel, Pages: s.d.Pages, Apps: s.d.Apps, Ready: func(n int) {
			s.set(func() {
				if over {
					return
				}
				if s.ready = n; n > 0 {
					s.problem, s.since = "", time.Time{}
				} else if s.since.IsZero() {
					s.since = s.d.Now()
				}
			})
		}})
	})
	if ctx.Err() == nil {
		s.d.Log.Warn("tunnel: the helper ended", "err", err)
		s.set(func() { s.problem = ErrHelper.Error() })
	}
}

// HTTPS sends a visitor who came to one of the tunnel's names over plain http to https: Cloudflare passes both on.
func (s *Service) HTTPS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil && r.Header.Get("X-Forwarded-Proto") == "http" && r.Header.Get("Cf-Ray") != "" && loopback(r.RemoteAddr) && s.named(r) {
			to := url.URL{Scheme: "https", Host: r.Host, Path: r.URL.Path, RawPath: r.URL.RawPath, RawQuery: r.URL.RawQuery}
			http.Redirect(w, r, to.String(), http.StatusPermanentRedirect)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func loopback(remote string) bool {
	a, err := netip.ParseAddrPort(remote)
	return err == nil && a.Addr().Unmap().IsLoopback()
}

func (s *Service) named(r *http.Request) bool {
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	t, on, err := s.row(r.Context())
	return err == nil && on && host != "" && (strings.EqualFold(host, t.Panel) || strings.EqualFold(host, t.Pages) || s.carries(r.Context(), t, host))
}
