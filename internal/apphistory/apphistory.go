package apphistory

import (
	"cmp"
	"context"
	"encoding/base64"
	"errors"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	Keep      = 180 * 24 * time.Hour
	MaxEvents = 100_000
	MaxPage   = 100
	pageSize  = 30

	touchEvery = 30 * time.Second
	ownerGap   = 10 * time.Minute
	maxOpen    = 1000
)

const (
	KindOwner  = "owner"
	KindAgent  = "agent"
	KindSkill  = "skill"
	KindClient = "client"
	KindPopcan = "popcan"

	Used         = "used"
	Opened       = "opened"
	Stopped      = "stopped"
	DataCleared  = "data-cleared"
	CacheCleared = "cache-cleared"
	Removed      = "removed"
	Installed    = "installed"
	Updated      = "updated"
	Failed       = "install-failed"
	Copied       = "copied"
	Switched     = "switched"
	Permissions  = "permissions"
	Rules        = "rules"
	Closed       = "closed"
)

var actions = []string{Used, Opened, Stopped, DataCleared, CacheCleared, Removed, Installed, Updated, Failed, Copied, Switched, Permissions, Rules, Closed}

// What began a run or a chat.
const (
	StartedOwner  = "owner"
	StartedAgent  = "agent"
	StartedClient = "client"
	StartedTask   = "task"
	StartedHook   = "hook"
	StartedWidget = "widget"
	StartedPage   = "page"
	StartedWallet = "wallet"
)

var starts = []string{StartedOwner, StartedAgent, StartedClient, StartedTask, StartedHook, StartedWidget, StartedPage, StartedWallet}

var kinds = []string{KindOwner, KindAgent, KindSkill, KindClient, KindPopcan}

// audited are the operations of the panel and of tokens the audit log already keeps, by their app.
var audited = map[string]string{
	"devices-apps-launch":          Opened,
	"devices-apps-stop":            Stopped,
	"devices-apps-clear-data":      DataCleared,
	"devices-apps-clear-cache":     CacheCleared,
	"devices-packages-uninstall":   Removed,
	"devices-apps-enabled-set":     Switched,
	"devices-apps-permissions-set": Permissions,
	"devices-apps-access-set":      Permissions,
	"devices-apps-policy-set":      Rules,
	"devices-apps-update":          Updated,
}

var (
	ErrInvalid = errors.New("apphistory: not an app or an event")
	ErrCursor  = errors.New("apphistory: bad cursor")
)

type Who struct {
	Kind string
	// Actor is an id, Label the name of the agent, skill or client. Neither holds what was done.
	Actor string
	Label string
	Work  string
	Task  string
	Chat  string
	Run   string
	// StartedBy is one of the Started names, empty for what the owner began in a chat or in an app.
	StartedBy string
}

type AppEvent struct {
	ID     string `json:"id"`
	At     int64  `json:"at"`
	Until  int64  `json:"until" doc:"When the use was last seen; the same as at for other events"`
	App    string `json:"app" doc:"The package, with @user for a copy in an Android profile"`
	Action string `json:"action" enum:"used,opened,stopped,data-cleared,cache-cleared,removed,installed,updated,install-failed,copied,switched,permissions,rules,closed"`
	Kind   string `json:"kind" enum:"owner,agent,skill,client,popcan"`
	Label  string `json:"label,omitempty" doc:"The name of the agent, skill or client"`
	Task   string `json:"task,omitempty" doc:"The scheduled task it was part of, as an id"`
	Chat   string `json:"chat,omitempty" doc:"The chat it was part of, as an id"`
	Run    string `json:"run,omitempty" doc:"The skill run it was part of, as an id"`
	// StartedBy tells a run of a hook from one of a page or an agent.
	StartedBy string `json:"startedBy,omitempty" enum:"owner,agent,client,task,hook,widget,page,wallet" doc:"What began the run or the chat, when it is known"`
	Code      string `json:"code,omitempty" doc:"Why an install failed, the version that was installed, or how the app ended"`
}

type LastUse struct {
	At    int64
	Kind  string
	Label string
}

type open struct {
	id    int64
	until time.Time
}

type Service struct {
	q   *db.Queries
	now func() time.Time
	// Token names an API token of the audit log.
	Token func(ctx context.Context, id string) string
	// Changed is called after the history of an app grew.
	Changed func()

	mu   sync.Mutex
	open map[string]open
}

func New(q *db.Queries, now func() time.Time) *Service {
	return &Service{q: q, now: now, open: map[string]open{}}
}

func clean(app string, w Who) (string, Who, bool) {
	pkg, user, ok := deviceapi.ParseAppTarget(app)
	if !ok || !slices.Contains(kinds, w.Kind) {
		return "", w, false
	}
	w.Label = textcap.Line(w.Label, 80)
	if !slices.Contains(starts, w.StartedBy) {
		w.StartedBy = ""
	}
	for _, f := range []*string{&w.Actor, &w.Work, &w.Task, &w.Chat, &w.Run} {
		*f = word(*f, 100)
	}
	return deviceapi.FormatAppTarget(pkg, user), w, true
}

func word(s string, most int) string {
	if len(s) > most {
		return ""
	}
	for _, r := range s {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && !strings.ContainsRune("-_.:", r) {
			return ""
		}
	}
	return s
}

func (s *Service) Record(ctx context.Context, app, action string, w Who, code string) error {
	app, w, ok := clean(app, w)
	if !ok || !slices.Contains(actions, action) {
		return ErrInvalid
	}
	now := s.now().Unix()
	_, err := s.add(ctx, app, action, w, word(code, 64), now)
	return err
}

func (s *Service) add(ctx context.Context, app, action string, w Who, code string, now int64) (int64, error) {
	id, err := s.q.AppEventAdd(ctx, db.AppEventAddParams{
		At: now, Until: now, App: app, Action: action, Kind: w.Kind, Actor: w.Actor, Label: w.Label, Work: w.Work, Task: w.Task, Chat: w.Chat, Run: w.Run, Code: code, StartedBy: w.StartedBy,
	})
	if err == nil && s.Changed != nil {
		s.Changed()
	}
	return id, err
}

// Use keeps one line per app and work, or per sitting of the owner, however often it is called.
func (s *Service) Use(ctx context.Context, app string, w Who) error {
	app, w, ok := clean(app, w)
	if !ok {
		return ErrInvalid
	}
	key := app + "\x00" + w.Kind + "\x00" + w.Actor + "\x00" + w.Work + "\x00" + w.Run
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	o, known := s.open[key]
	if known && w.Work == "" && now.Sub(o.until) > ownerGap {
		known = false
	}
	if known && now.Sub(o.until) < touchEvery {
		return nil
	}
	if known {
		n, err := s.q.AppEventTouch(ctx, db.AppEventTouchParams{Until: now.Unix(), ID: o.id})
		if err != nil {
			return err
		}
		if n == 1 {
			s.open[key] = open{o.id, now}
			return nil
		}
	}
	id, err := s.add(ctx, app, Used, w, "", now.Unix())
	if err != nil {
		return err
	}
	if len(s.open) >= maxOpen {
		s.forget()
	}
	s.open[key] = open{id, now}
	return nil
}

func (s *Service) forget() {
	keys := slices.SortedFunc(maps.Keys(s.open), func(a, b string) int {
		return cmp.Or(s.open[a].until.Compare(s.open[b].until), strings.Compare(a, b))
	})
	for _, k := range keys[:len(keys)/2] {
		delete(s.open, k)
	}
}

type cursor struct {
	at           int64
	event, entry int64
}

func (c cursor) String() string {
	return base64.RawURLEncoding.EncodeToString([]byte(strconv.FormatInt(c.at, 36) + "." + strconv.FormatInt(c.event, 36) + "." + strconv.FormatInt(c.entry, 36)))
}

func parseCursor(s string) (cursor, error) {
	top := cursor{math.MaxInt64, math.MaxInt64, math.MaxInt64}
	if s == "" {
		return top, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(s)
	parts := strings.Split(string(raw), ".")
	if err != nil || len(s) > 80 || len(parts) != 3 {
		return top, ErrCursor
	}
	var n [3]int64
	for i, p := range parts {
		v, err := strconv.ParseInt(p, 36, 64)
		if err != nil || v < 0 {
			return top, ErrCursor
		}
		n[i] = v
	}
	return cursor{n[0], n[1], n[2]}, nil
}

// List is the history of one app, newest first: what Popcan recorded, and what the audit log keeps about the package.
// The audit log does not say which profile an operation was for, so a copy shows only its own events.
func (s *Service) List(ctx context.Context, app, page string, limit int) ([]AppEvent, string, error) {
	pkg, user, ok := deviceapi.ParseAppTarget(app)
	if !ok {
		return nil, "", ErrInvalid
	}
	c, err := parseCursor(page)
	if err != nil {
		return nil, "", err
	}
	if limit <= 0 {
		limit = pageSize
	}
	limit = min(limit, MaxPage)
	target := deviceapi.FormatAppTarget(pkg, user)
	events, err := s.q.AppEventList(ctx, db.AppEventListParams{App: target, At: c.at, ID: c.event, Lim: int64(limit + 1)})
	if err != nil {
		return nil, "", err
	}
	entries, err := s.q.AuditOfApp(ctx, db.AuditOfAppParams{Target: target, At: c.at, ID: c.entry, Lim: int64(limit + 1)})
	if err != nil {
		return nil, "", err
	}
	out := make([]AppEvent, 0, limit)
	i, j := 0, 0
	for len(out) < limit && (i < len(events) || j < len(entries)) {
		if j == len(entries) || i < len(events) && events[i].At >= entries[j].At {
			e := events[i]
			i++
			c = cursor{e.At, e.ID, math.MaxInt64}
			out = append(out, AppEvent{
				ID: "e" + strconv.FormatInt(e.ID, 10), At: e.At, Until: e.Until, App: e.App, Action: e.Action, Kind: e.Kind, Label: e.Label, Task: e.Task, Chat: e.Chat, Run: e.Run, Code: e.Code, StartedBy: e.StartedBy,
			})
			continue
		}
		e := entries[j]
		j++
		c = cursor{e.At, 0, e.ID}
		ev := AppEvent{ID: "a" + strconv.FormatInt(e.ID, 10), At: e.At, Until: e.At, App: target, Action: audited[e.Action], Kind: KindOwner}
		if e.Actor != KindOwner {
			ev.Kind = KindClient
			if id, ok := strings.CutPrefix(e.Actor, "token:"); ok && s.Token != nil {
				ev.Label = textcap.Line(s.Token(ctx, id), 80)
			}
		}
		out = append(out, ev)
	}
	if i == len(events) && j == len(entries) {
		return out, "", nil
	}
	return out, c.String(), nil
}

func (s *Service) LastUses(ctx context.Context) (map[string]LastUse, error) {
	rows, err := s.q.AppEventLastUses(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]LastUse, len(rows))
	for _, r := range rows {
		out[r.App] = LastUse{At: r.Until, Kind: r.Kind, Label: r.Label}
	}
	return out, nil
}

func (s *Service) Prune(ctx context.Context) error {
	if _, err := s.q.AppEventPrune(ctx, s.now().Add(-Keep).Unix()); err != nil {
		return err
	}
	_, err := s.q.AppEventCap(ctx, MaxEvents)
	return err
}
