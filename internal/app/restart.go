package app

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/popcan-app/popcan/internal/admin"
	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/reach"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	stoppedFile = "stopped.json"
	stoppedMax  = 50
	partServer  = "popcan"
	partPhone   = "phone"
	ownTimeout  = 5 * time.Second
)

// stopped are the runs and chats that were at work when the server ended.
type stopped struct {
	Runs  []string `json:"runs"`
	Chats []string `json:"chats"`
}

func (a *App) unfinished(ctx context.Context) (stopped, error) {
	r, err := a.Store.Q.UnfinishedRuns(ctx, stoppedMax)
	if err != nil {
		return stopped{}, err
	}
	c, err := a.Store.Q.UnfinishedChats(ctx, stoppedMax)
	return stopped{Runs: r, Chats: c}, err
}

// noteStopped writes down what is at work before the ending server settles it.
func (a *App) noteStopped() {
	a.noteOnce.Do(func() {
		s, err := a.unfinished(context.Background())
		if err == nil && len(s.Runs)+len(s.Chats) > 0 {
			var b []byte
			if b, err = json.Marshal(s); err == nil {
				err = os.WriteFile(filepath.Join(a.Config.DataDir, stoppedFile), b, 0o600)
			}
		}
		if err != nil {
			a.Log.Warn("what the end of the server stops was not written down", "err", err)
		}
	})
}

// readStopped joins what the last server wrote down with what a server that ended at once left as running.
func (a *App) readStopped(ctx context.Context) stopped {
	s, err := a.unfinished(ctx)
	if err != nil {
		a.Log.Warn("what the last end of the server stopped is not known", "err", err)
	}
	name := filepath.Join(a.Config.DataDir, stoppedFile)
	b, err := os.ReadFile(name)
	if err != nil {
		return s
	}
	_ = os.Remove(name)
	var noted stopped
	if json.Unmarshal(b, &noted) == nil {
		s.Runs, s.Chats = merged(noted.Runs, s.Runs), merged(noted.Chats, s.Chats)
	}
	return s
}

func merged(a, b []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, id := range append(append([]string{}, a...), b...) {
		if !seen[id] && len(out) < stoppedMax {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

func (a *App) stoppedHalfway(ctx context.Context) []admin.AdminStopped {
	out := []admin.AdminStopped{}
	for _, id := range a.halfway.Chats {
		if c, err := a.Store.Q.GetAgentChat(ctx, id); err == nil && c.Status != agent.StatusRunning {
			out = append(out, admin.AdminStopped{Kind: "chat", ID: id, Title: textcap.Line(c.Title, 200), Task: c.TaskID})
		}
	}
	for _, id := range a.halfway.Runs {
		if r, err := a.Store.Q.GetRun(ctx, id); err == nil && r.Status != runs.StatusDone {
			out = append(out, admin.AdminStopped{Kind: "run", ID: id, Title: textcap.Line(r.Ref, 200), Skill: r.Skill, Task: r.TaskID})
		}
	}
	return out
}

func (a *App) ownContainer(ctx context.Context) (devices.Own, error) {
	if a.own == nil {
		return devices.Own{}, devices.ErrNotFound
	}
	ctx, cancel := context.WithTimeout(ctx, ownTimeout)
	defer cancel()
	return a.own.Own(ctx)
}

func (a *App) restartable(ctx context.Context) bool {
	if a.stop == nil {
		return false
	}
	own, err := a.ownContainer(ctx)
	return err == nil && own.Restarts
}

func (a *App) restartBusy(ctx context.Context) string {
	if a.Surfaces.Backups != nil && a.Surfaces.Backups.Running() {
		return admin.BusyBackup
	}
	if a.Fleet != nil {
		if d, err := a.Fleet.Get(ctx); err == nil && d.Work != nil {
			return admin.BusyPhone
		}
	}
	return ""
}

func (a *App) restart() {
	a.Log.Info("the owner restarts popcan")
	a.noteStopped()
	a.stop()
}

func noteVersion(ctx context.Context, q *db.Queries, now time.Time, part, version string) {
	if v, err := q.VersionGet(ctx, part); version == "" || err == nil && v.Version == version {
		return
	}
	_ = q.VersionPut(ctx, db.VersionPutParams{Part: part, Version: version, Since: now.Unix()})
}

func (a *App) notePhoneVersion(ctx context.Context) {
	if d, err := a.Fleet.Get(ctx); err == nil {
		noteVersion(ctx, a.Store.Q, time.Now(), partPhone, d.ImageID)
	}
}

// place tells where the server listens as the host sees it.
func (a *App) place(ctx context.Context) reach.Place { return a.placeOf(ctx, a.Config.Listen) }

func (a *App) placeOf(ctx context.Context, listen string) reach.Place {
	host, port, err := net.SplitHostPort(listen)
	n, perr := strconv.Atoi(port)
	if err != nil || perr != nil {
		return reach.Place{Listens: reach.ListensUnknown}
	}
	own, err := a.ownContainer(ctx)
	switch {
	case errors.Is(err, devices.ErrNotFound) && !inContainer(os.Stat), err == nil && own.HostNetwork:
		ip, err := netip.ParseAddr(host)
		if err != nil && host != "" && host != "localhost" {
			return reach.Place{Listens: reach.ListensUnknown, Port: n}
		}
		if host == "localhost" {
			ip = netip.AddrFrom4([4]byte{127, 0, 0, 1})
		}
		return placeOf([]netip.AddrPort{netip.AddrPortFrom(ip, uint16(n))}) //nolint:gosec // a port the listener took
	case err != nil:
		return reach.Place{Listens: reach.ListensUnknown}
	}
	return placeOf(own.Ports[n])
}

func placeOf(at []netip.AddrPort) reach.Place {
	if len(at) == 0 {
		return reach.Place{Listens: reach.ListensUnknown}
	}
	for _, p := range at {
		if p.Addr().IsLoopback() {
			continue
		}
		out := reach.Place{Listens: reach.ListensNetwork, Port: int(p.Port())}
		if p.Addr().IsValid() && !p.Addr().IsUnspecified() {
			out.Host = p.Addr().String()
		}
		return out
	}
	return reach.Place{Listens: reach.ListensServer, Host: at[0].Addr().String(), Port: int(at[0].Port())}
}
