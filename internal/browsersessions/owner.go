package browsersessions

import (
	"context"
	"errors"
	"slices"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	// SharedID is the shared session where the owner names one by its id.
	SharedID = "shared"

	StateReady = "ready"
	StateOff   = "off"
	StateOld   = "old"
	StateError = "error"

	KeepDays = "days"

	maxSites  = 500
	maxPages  = 50
	maxURL    = 2048
	maxTitle  = 300
	maxPageID = 256
)

type MadeBy struct {
	Kind string `json:"kind" enum:"skill,chat,task,client"`
	ID   string `json:"id" doc:"The slug of the skill, or the id of the chat, the task or the client"`
	Name string `json:"name"`
}

type SessionPage struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	URL     string `json:"url"`
	Display *int   `json:"display,omitempty"`
	Shown   bool   `json:"shown" doc:"The owner's screen shows it now"`
}

type BrowserSession struct {
	ID       string        `json:"id" doc:"shared for the one session of the whole phone"`
	Name     string        `json:"name" doc:"Empty for the shared one"`
	Shared   bool          `json:"shared"`
	MadeBy   *MadeBy       `json:"madeBy,omitempty"`
	MadeAt   int64         `json:"madeAt,omitempty"`
	UsedAt   int64         `json:"usedAt,omitempty"`
	Keep     string        `json:"keep" enum:"run,days,always"`
	Days     int           `json:"days,omitempty" doc:"Days without use after which it is removed"`
	ByOwner  bool          `json:"byOwner" doc:"The owner chose how long it is kept, so no agent changes it"`
	InUse    bool          `json:"inUse" doc:"A run or a chat uses it now, so it cannot be removed"`
	Removing bool          `json:"removing" doc:"It is removed as soon as the phone answers"`
	Known    bool          `json:"known" doc:"The phone told the size, the sites and the pages"`
	Bytes    int64         `json:"bytes"`
	Sites    []string      `json:"sites" doc:"Hosts with cookies, never the cookies"`
	Pages    []SessionPage `json:"pages"`
}

type BrowserSessions struct {
	State    string           `json:"state" enum:"ready,off,old,error" doc:"old: this phone has no separate sessions yet"`
	Max      int              `json:"max"`
	Sessions []BrowserSession `json:"sessions" doc:"The shared one first, then those used last"`
}

func (s *Service) List(ctx context.Context) (BrowserSessions, error) {
	out := BrowserSessions{State: StateReady, Max: Max}
	var there []deviceapi.BrowserSession
	shown := func(string) bool { return false }
	if !s.o.Phone.Ready() {
		out.State = StateOff
	} else {
		ctx, cancel := context.WithTimeout(ctx, phoneWait)
		defer cancel()
		err := s.phone(ctx, func(c *deviceapi.Client) error {
			var err error
			if there, err = c.BrowserSessions(ctx); err == nil {
				shown = onScreen(ctx, c, there)
			}
			return err
		})
		switch {
		case errors.Is(err, ErrOld):
			out.State = StateOld
		case err != nil:
			out.State = StateError
			s.o.Log.Warn("browser sessions of the phone not read", "err", err)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.o.Store.BrowserSessions(ctx)
	if err != nil {
		return BrowserSessions{}, err
	}
	out.Sessions = append(out.Sessions, seen(BrowserSession{ID: SharedID, Shared: true, Keep: agenttools.KeepAlways.String()}, "", there, shown))
	for _, r := range rows {
		out.Sessions = append(out.Sessions, seen(s.view(r), r.Profile, there, shown))
	}
	return out, nil
}

func (s *Service) view(r db.BrowserSession) BrowserSession {
	v := BrowserSession{
		ID: r.Profile, Name: r.Name, MadeBy: &MadeBy{Kind: r.MakerKind, ID: r.MakerID, Name: r.MakerName}, MadeAt: r.CreatedAt, UsedAt: r.UsedAt,
		Keep: agenttools.Keep(r.Keep).String(), ByOwner: r.ByOwner != 0, InUse: len(s.held[r.Profile]) > 0, Removing: r.Removing != 0,
	}
	if r.Keep > 0 {
		v.Keep, v.Days = KeepDays, int(r.Keep)
	}
	return v
}

// onScreen tells the pages the owner looks at from those behind them. When the phone does not say, all of them count.
func onScreen(ctx context.Context, c *deviceapi.Client, there []deviceapi.BrowserSession) func(string) bool {
	main := 0
	if !slices.ContainsFunc(there, func(x deviceapi.BrowserSession) bool {
		return x.Name != "" && slices.ContainsFunc(x.Pages, func(p deviceapi.SessionPage) bool { return p.Display != nil && *p.Display == main })
	}) {
		return func(string) bool { return true }
	}
	ps, err := c.WebPages(ctx, &main)
	return func(id string) bool {
		return err != nil || slices.ContainsFunc(ps.Pages, func(p deviceapi.WebPage) bool { return p.Page == id && (p.Visible == nil || *p.Visible) })
	}
}

func seen(v BrowserSession, profile string, there []deviceapi.BrowserSession, shown func(id string) bool) BrowserSession {
	v.Sites, v.Pages = []string{}, []SessionPage{}
	i := slices.IndexFunc(there, func(x deviceapi.BrowserSession) bool { return x.Name == profile })
	if i < 0 {
		return v
	}
	x := there[i]
	v.Known, v.Bytes = true, x.Bytes
	for _, h := range x.Sites {
		v.Sites = append(v.Sites, textcap.Line(h, 253))
	}
	slices.Sort(v.Sites)
	v.Sites = slices.Compact(v.Sites)
	v.Sites = v.Sites[:min(len(v.Sites), maxSites)]
	for _, p := range x.Pages[:min(len(x.Pages), maxPages)] {
		v.Pages = append(v.Pages, SessionPage{ID: textcap.Line(p.ID, maxPageID), Title: textcap.Line(p.Title, maxTitle), URL: textcap.Line(p.URL, maxURL), Display: p.Display, Shown: p.Display != nil && *p.Display == 0 && shown(p.ID)})
	}
	return v
}

// find is a session that is not on its way out. The caller holds the lock.
func (s *Service) find(ctx context.Context, id string) (db.BrowserSession, []db.BrowserSession, error) {
	rows, err := s.rows(ctx)
	if err != nil {
		return db.BrowserSession{}, nil, err
	}
	i := slices.IndexFunc(rows, func(r db.BrowserSession) bool { return r.Profile == id })
	if i < 0 {
		return db.BrowserSession{}, nil, ErrUnknown
	}
	return rows[i], rows, nil
}

// Keep is the owner's word on how long a session stays. No call of an agent changes it afterwards.
func (s *Service) Keep(ctx context.Context, id string, keep agenttools.Keep) error {
	if keep != agenttools.KeepAlways && (keep < 1 || keep > agenttools.MaxKeepDays) {
		return agenttools.ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r, rows, err := s.find(ctx, id)
	if err != nil {
		return err
	}
	if r.Run != "" && slices.ContainsFunc(rows, func(x db.BrowserSession) bool { return x.Run == "" && x.Name == r.Name }) {
		return ErrName
	}
	return s.o.Store.KeepBrowserSession(ctx, db.KeepBrowserSessionParams{Keep: int64(keep), Profile: id})
}

// Remove takes a session off the list. The phone deletes it now, or once it is on again.
func (s *Service) Remove(ctx context.Context, id string) error {
	s.mu.Lock()
	r, _, err := s.find(ctx, id)
	if err == nil {
		err = s.drop(ctx, r)
	}
	s.mu.Unlock()
	if err == nil {
		s.now(ctx)
	}
	return err
}

func (s *Service) drop(ctx context.Context, r db.BrowserSession) error {
	if len(s.held[r.Profile]) > 0 {
		return ErrInUse
	}
	return s.o.Store.EndBrowserSession(ctx, r.Profile)
}

// now does it before the owner has his answer when the phone is quick; what fails stays marked and goes later.
func (s *Service) now(ctx context.Context) {
	if err := s.Tidy(context.WithoutCancel(ctx), false); err != nil {
		s.o.Log.Warn("browser session waits for the phone", "err", err)
	}
}

// RemoveUnused removes the sessions no run or chat holds, with their pages. Those kept for good stay, and the one the owner
// looks at.
func (s *Service) RemoveUnused(ctx context.Context) (int, error) {
	l, err := s.List(ctx)
	if err != nil {
		return 0, err
	}
	if l.State == StateError {
		return 0, ErrPhone
	}
	n := 0
	s.mu.Lock()
	for _, v := range l.Sessions {
		if !Unused(v) {
			continue
		}
		r, _, ferr := s.find(ctx, v.ID)
		if ferr == nil && r.UsedAt == v.UsedAt && r.Keep != int64(agenttools.KeepAlways) {
			ferr = s.drop(ctx, r)
		} else if ferr == nil {
			ferr = ErrInUse
		}
		switch {
		case ferr == nil:
			n++
		case !errors.Is(ferr, ErrInUse) && !errors.Is(ferr, ErrUnknown):
			err = errors.Join(err, ferr)
		}
	}
	s.mu.Unlock()
	if n > 0 {
		s.now(ctx)
	}
	return n, err
}

func Unused(v BrowserSession) bool {
	return !v.Shared && !v.Removing && !v.InUse && v.Keep != agenttools.KeepAlways.String() && !slices.ContainsFunc(v.Pages, func(p SessionPage) bool { return p.Shown })
}

// Clear signs a session out of everything, or of one site. A separate one that is in use is not emptied under its run.
func (s *Service) Clear(ctx context.Context, id, site string) error {
	if site != "" && !deviceapi.ValidSiteName(site) {
		return agenttools.ErrInvalid
	}
	return s.onPhone(ctx, id, site == "", false, func(ctx context.Context, c *deviceapi.Client, profile string) error {
		return c.ClearBrowserSession(ctx, profile, site)
	})
}

// Show opens an empty page of the session on the owner's screen.
func (s *Service) Show(ctx context.Context, id string) error {
	return s.onPhone(ctx, id, false, true, func(ctx context.Context, c *deviceapi.Client, profile string) error {
		_, err := c.OpenBrowser(ctx, 0, "about:blank", true, profile)
		return err
	})
}

func (s *Service) onPhone(ctx context.Context, id string, alone, opens bool, f func(ctx context.Context, c *deviceapi.Client, profile string) error) error {
	if !s.o.Phone.Ready() {
		return ErrPhone
	}
	profile := ""
	if id != SharedID {
		const owner = "owner"
		s.mu.Lock()
		r, _, err := s.find(ctx, id)
		if err == nil && alone && len(s.held[id]) > 0 {
			err = ErrInUse
		}
		if err == nil && opens {
			err = s.o.Store.UseBrowserSession(ctx, db.UseBrowserSessionParams{UsedAt: s.o.Now().Unix(), Keep: r.Keep, Run: r.Run, Profile: id})
		}
		if err != nil {
			s.mu.Unlock()
			return err
		}
		profile = id
		s.hold(id, owner)
		s.mu.Unlock()
		defer func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.held[id][owner]--; s.held[id][owner] <= 0 {
				s.let(id, owner)
			}
		}()
	}
	ctx, cancel := context.WithTimeout(ctx, phoneWait)
	defer cancel()
	err := s.phone(ctx, func(c *deviceapi.Client) error { return f(ctx, c, profile) })
	if deviceapi.Code(err) == "not_found" {
		return ErrUnknown
	}
	if err != nil && !errors.Is(err, ErrOld) {
		s.o.Log.Warn("browser session not changed", "err", err)
		return ErrPhone
	}
	return err
}
