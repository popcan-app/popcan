package remote

import (
	"context"
	"errors"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/serverapps/pipe"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	maxApps     = 512
	maxServices = 64
	maxLogLine  = 4000
	// settles is how long an order about an app is still sent after its caller left, so that it does not arrive behind the next one.
	settles = 3 * time.Second
)

// Apps is run.Runtime on another machine. What does not answer is run.ErrUnavailable, whatever the reason.
type Apps struct{ p *Provider }

var _ run.Runtime = Apps{}

func (p *Provider) Apps() Apps { return Apps{p} }

func (a Apps) Address() netip.Addr { return a.p.o.Address }

func sending(ctx context.Context, kind wire.Kind) (context.Context, context.CancelFunc) {
	if !kind.App() {
		return ctx, func() {}
	}
	late, cancel := context.WithCancel(context.WithoutCancel(ctx))
	stop := context.AfterFunc(ctx, func() {
		select {
		case <-late.Done():
		case <-time.After(settles):
			cancel()
		}
	})
	return late, func() { stop(); cancel() }
}

// runs turns what the line says into the words of run.
func runs(ctx context.Context, err error) error {
	switch {
	case err == nil:
		return nil
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(err, devices.ErrInvalid):
		return run.ErrInvalid
	case errors.Is(err, devices.ErrDownload), errors.Is(err, errors.ErrUnsupported):
		return err
	}
	for _, known := range []error{run.ErrInvalid, run.ErrNotFound, run.ErrState, run.ErrPlacement, run.ErrMissing, run.ErrFiles, run.ErrThere, run.ErrPart, run.ErrMemory, run.ErrDisk, run.ErrFolder, run.ErrNeeds, run.ErrDatabase, run.ErrBefore, run.ErrEngine, run.ErrHost, run.ErrRefused, run.ErrRegistry, run.ErrRegistryLimit, run.ErrLate, run.ErrAway, run.ErrGone, run.ErrLeft} {
		if errors.Is(err, known) {
			return err
		}
	}
	return run.ErrUnavailable
}

// do gives an order again when it was cut off: every one of them ends in the same state however often it is given.
func (a Apps) do(ctx context.Context, kind wire.Kind, placement int64, body wire.App, said func(devices.Fetched)) error {
	err := ctx.Err()
	if err != nil {
		return err
	}
	for range repeats {
		if _, err = give(ctx, a.p, kind, placement, body, said, nothing); !errors.Is(err, wire.ErrUnknown) || ctx.Err() != nil {
			break
		}
	}
	return runs(ctx, err)
}

func (a Apps) one(ctx context.Context, kind wire.Kind, app string, placement int64, body wire.App) error {
	if placement <= 0 || !spec.ValidCopied(app) {
		return run.ErrInvalid
	}
	body.App = app
	return a.do(ctx, kind, placement, body, nil)
}

func (a Apps) Pull(ctx context.Context, images []spec.Image, said func(devices.Fetched)) error {
	if said == nil {
		said = func(devices.Fetched) {}
	}
	return a.do(ctx, wire.AppPull, 0, wire.App{Images: images}, said)
}

func (a Apps) MissingFiles(ctx context.Context, app string, sums []string) ([]string, error) {
	return askedOf(ctx, a.p, wire.Question{Kind: wire.AskAppFiles, App: app, Sums: sums}, func(missing []string) bool {
		return !slices.ContainsFunc(missing, func(s string) bool { return !slices.Contains(sums, s) })
	})
}

func (a Apps) PutFile(ctx context.Context, app, sum string, data []byte) error {
	return a.do(ctx, wire.AppFile, 0, wire.App{App: app, Sum: sum, Content: data}, nil)
}

func (a Apps) Prepare(ctx context.Context, s run.Slot) error {
	return a.do(ctx, wire.AppPrepare, s.Placement, wire.App{Slot: &s}, nil)
}

func (a Apps) Start(ctx context.Context, app string, placement int64, trial time.Duration) error {
	return a.one(ctx, wire.AppStart, app, placement, wire.App{Trial: trial})
}

func (a Apps) Confirm(ctx context.Context, app string, placement int64) error {
	return a.one(ctx, wire.AppConfirm, app, placement, wire.App{})
}

func (a Apps) Stop(ctx context.Context, app string, placement int64) error {
	return a.one(ctx, wire.AppStop, app, placement, wire.App{})
}

func (a Apps) Remove(ctx context.Context, app string, placement int64, data bool) error {
	return a.one(ctx, wire.AppRemove, app, placement, wire.App{Data: data})
}

func (a Apps) Dump(ctx context.Context, app string, placement int64, d spec.Database) error {
	return a.one(ctx, wire.AppDump, app, placement, wire.App{Database: &d})
}

// Do gives its order once. Without an answer the program may have run or not, which is run.ErrUnavailable.
func (a Apps) Do(ctx context.Context, app string, placement int64, c run.Command) (run.Result, error) {
	if placement <= 0 || !spec.ValidApp(app) || c.Check() != nil {
		return run.Result{}, run.ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return run.Result{}, err
	}
	out, err := give(ctx, a.p, wire.AppDo, placement, wire.App{App: app, Command: &c}, nil, func(r run.Result) bool { return r.Check() == nil })
	return out, runs(ctx, err)
}

func (a Apps) Sweep(ctx context.Context, keep []spec.Image) error {
	keep = slices.DeleteFunc(slices.Clone(keep), func(i spec.Image) bool { return !i.Fixed() })
	return a.do(ctx, wire.AppSweep, 0, wire.App{Images: keep}, nil)
}

func (a Apps) Erase(ctx context.Context) error {
	return a.do(ctx, wire.AppErase, 0, wire.App{}, nil)
}

func (a Apps) State(ctx context.Context) ([]run.AppState, error) {
	list, err := asked(ctx, a.p, wire.AskApps, nil, validApps)
	if list == nil && err == nil {
		list = []run.AppState{}
	}
	return list, err
}

// Plan is the plan of an app there, which has no value of a secret.
func (a Apps) Plan(ctx context.Context, app string) (spec.Plan, error) {
	return askedOf(ctx, a.p, wire.Question{Kind: wire.AskAppPlan, App: app}, func(p spec.Plan) bool { return p.App == app && spec.Check(p) == nil })
}

func (a Apps) Logs(ctx context.Context, app, service string, since time.Time, most int) ([]run.Line, error) {
	most = max(0, min(most, run.MaxLines))
	lines, err := asked(ctx, a.p, wire.AskAppLogs, &wire.AppLogs{App: app, Service: service, Since: since, Most: most}, func(l []run.Line) bool {
		return len(l) <= most && !slices.ContainsFunc(l, func(x run.Line) bool {
			return !spec.ValidService(x.Service) || service != "" && x.Service != service
		})
	})
	if lines == nil && err == nil {
		lines = []run.Line{}
	}
	for i := range lines {
		lines[i].Text = textcap.Line(lines[i].Text, maxLogLine)
	}
	return lines, err
}

func asked[T any](ctx context.Context, p *Provider, kind wire.Kind, logs *wire.AppLogs, valid func(T) bool) (T, error) {
	return askedOf(ctx, p, wire.Question{Kind: kind, Logs: logs}, valid)
}

func askedOf[T any](ctx context.Context, p *Provider, q wire.Question, valid func(T) bool) (T, error) {
	var none T
	q.Protocol = wire.Protocol
	if q.Check() != nil {
		return none, run.ErrInvalid
	}
	var a wire.Answer
	var err error
	for range 2 {
		if err = p.call(ctx, askWait, http.MethodPost, wire.AskPath, q, http.StatusOK, &a); !errors.Is(err, wire.ErrAway) || p.givenUp(p.patience) {
			break
		}
	}
	if err != nil {
		return none, runs(ctx, err)
	}
	v, err := hear(p, q.Kind, a, valid)
	return v, runs(ctx, err)
}

func validApps(list []run.AppState) bool {
	seen := map[string]bool{}
	for _, a := range list {
		if seen[a.App] || !validApp(a) {
			return false
		}
		seen[a.App] = true
	}
	return len(list) <= maxApps
}

var innerHost = regexp.MustCompile(`^(localhost(:[0-9]{1,5})?)?$`)

func validApp(a run.AppState) bool {
	if !spec.ValidApp(a.App) || a.Placement < 0 || a.Disk < 0 || a.Shared < 0 || a.Images < 0 || a.AllShared < 0 || a.Memory < 0 || !validHash(a.Plan) || !validHash(a.Next) || !validState(a.State) || len(a.Services) > maxServices ||
		!slices.Contains(run.Whys, a.Why) || !run.ValidSeat(a.Seat) || !innerHost.MatchString(a.Host) {
		return false
	}
	seen := map[string]bool{}
	for _, s := range a.Services {
		if seen[s.Service] || !spec.ValidService(s.Service) || !validState(s.State) {
			return false
		}
		seen[s.Service] = true
	}
	return true
}

func validHash(h string) bool {
	return h == "" || len(h) == 64 && strings.Trim(h, "0123456789abcdef") == ""
}

func validState(s run.State) bool {
	switch s {
	case run.Prepared, run.Starting, run.Healthy, run.Failing, run.Stopped:
		return true
	}
	return false
}

// Dial opens a port of an app that its page uses. A machine that is away is wire.ErrAway, and an app that takes no
// connection run.ErrUnavailable.
func (a Apps) Dial(ctx context.Context, to wire.AppPort) (net.Conn, error) {
	if err := to.Check(); err != nil {
		return nil, run.ErrNotFound
	}
	if a.p.quiet() {
		return nil, wire.ErrAway
	}
	began := time.Now()
	dialing, stop := context.WithTimeout(ctx, connectWait)
	defer stop()
	c, err := a.p.o.Net.Dial(dialing, netip.AddrPortFrom(a.p.o.Address, wire.PortApps))
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		a.p.unheard(began)
		return nil, wire.ErrAway
	}
	if err := pipe.Ask(ctx, c, to.Line()); err != nil {
		_ = c.Close()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, run.ErrUnavailable
	}
	d := &doorConn{Conn: c, p: a.p}
	a.p.mu.Lock()
	a.p.doors[d] = struct{}{}
	a.p.mu.Unlock()
	return d, nil
}

// HangUp ends what is open to the apps there, so that nobody waits at a page of a machine that is away.
func (p *Provider) HangUp() {
	p.mu.Lock()
	open := slices.Collect(maps.Keys(p.doors))
	p.mu.Unlock()
	for _, c := range open {
		_ = c.Close()
	}
}

type doorConn struct {
	net.Conn
	p *Provider
}

func (c *doorConn) Close() error {
	c.p.mu.Lock()
	delete(c.p.doors, c)
	c.p.mu.Unlock()
	return c.Conn.Close()
}
