package signals

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/chatref"
	"github.com/popcan-app/popcan/internal/msgscan"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

var (
	ErrNoLink = errors.New("signals: no such link of yours; claim it with codes_wait first")
	ErrOpened = errors.New("signals: this link was opened already, and a link opens once")
)

const (
	maxKnown = 256
	maxSites = 32
	maxGiven = 16
)

type learned struct {
	value string
	at    time.Time
}

func before(l []learned, at time.Time) []string {
	var out []string
	for _, x := range l {
		if !x.at.After(at) {
			out = append(out, x.value)
		}
	}
	return out
}

// add keeps the first time something was learned.
func add(l []learned, value string, at time.Time, most int) []learned {
	if slices.ContainsFunc(l, func(x learned) bool { return x.value == value }) {
		return l
	}
	l = append(l, learned{value: value, at: at})
	return l[max(0, len(l)-most):]
}

// known is what a task did before a message came. A chat goes on over several works, so it is kept for the chat.
type known struct {
	sites   []learned
	given   []learned
	typed   []typed
	touched time.Time
}

// ClaimedLink is a link as who opens it needs it. The address must not reach an agent, a log or a trace.
type ClaimedLink struct {
	ID      string
	URL     string
	Site    string
	Risk    string
	From    string
	Excerpt string
	Channel string
	Lure    bool
	// Sites are those the task worked with before the message came.
	Sites []string
	// Exact says that the message came to an address of this task alone.
	Exact  bool
	Opened bool
	// Strayed is the other site it ended on, and Ask what the owner was asked about it.
	Strayed string
	Ask     string

	openedAt int64
}

func taskKey(ctx context.Context, wk string) string {
	if chat := chatref.Chat(ctx); chat != "" {
		return "chat:" + chat
	}
	return wk
}

func (s *Service) learn(ctx context.Context, wk string, f func(k *known)) {
	if !validWork(wk) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	key := taskKey(ctx, wk)
	k, ok := s.known[key]
	if !ok {
		if len(s.known) >= maxKnown {
			oldest := ""
			for id, v := range s.known {
				if oldest == "" || v.touched.Before(s.known[oldest].touched) || v.touched.Equal(s.known[oldest].touched) && id < oldest {
					oldest = id
				}
			}
			delete(s.known, oldest)
		}
		k = &known{}
		s.known[key] = k
	}
	k.touched = s.o.Now()
	f(k)
}

// Visits notes a site the task works with. It counts only for messages that come later.
func (s *Service) Visits(ctx context.Context, wk, host string) {
	site := msgscan.Site(textcap.Line(host, 253))
	if site == "" {
		return
	}
	s.learn(ctx, wk, func(k *known) { k.sites = add(k.sites, site, s.o.Now(), maxSites) })
}

// Given notes an address made for a site, which this task alone uses now.
func (s *Service) Given(ctx context.Context, wk, addr string) {
	addr = address(addr)
	if !strings.Contains(addr, "@") {
		return
	}
	s.learn(ctx, wk, func(k *known) { k.given = add(k.given, addr, s.o.Now(), maxGiven) })
	s.adopt(ctx, wk)
}

func (s *Service) recall(ctx context.Context, wk string) known {
	s.mu.Lock()
	defer s.mu.Unlock()
	if k, ok := s.known[taskKey(ctx, wk)]; ok {
		return known{sites: slices.Clone(k.sites), given: slices.Clone(k.given), typed: slices.Clone(k.typed)}
	}
	return known{}
}

// adopt gives a work what its chat knew before.
func (s *Service) adopt(ctx context.Context, wk string) {
	if k := s.recall(ctx, wk); len(k.given) > 0 || len(k.typed) > 0 {
		s.touch(wk, func(i *interest) { i.given, i.typed = k.given, k.typed })
	}
}

// Link is a link the work, or its chat, claimed.
func (s *Service) Link(ctx context.Context, wk string, acc Access, id string) (ClaimedLink, error) {
	r, err := s.q.SignalGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return ClaimedLink{}, ErrNoLink
	}
	if err != nil {
		return ClaimedLink{}, err
	}
	chat := chatref.Chat(ctx)
	mine := validWork(wk) && r.ConsumedBy == wk || chat != "" && r.ConsumedBy != "" && r.Chat == chat
	rc, now := recOf(r), s.o.Now()
	rc.told = s.told()
	if !mine || r.LinkUrl == "" || now.Sub(rc.at) > Keep {
		return ClaimedLink{}, ErrNoLink
	}
	if !eligible(candidate{work: wk, access: acc, apps: s.appsOf(wk)}, rc) {
		return ClaimedLink{}, ErrDenied
	}
	out := ClaimedLink{
		ID: r.ID, URL: r.LinkUrl, Site: msgscan.Site(r.LinkHost), Risk: r.LinkRisk, From: r.Sender, Excerpt: r.Excerpt, Channel: r.Channel, Lure: r.Lure == 1,
		Opened: r.OpenedAt != 0, Strayed: r.Strayed, Ask: r.Ask, openedAt: r.OpenedAt,
	}
	k := s.recall(ctx, wk)
	out.Sites = before(k.sites, rc.at)
	if s.o.Flows != nil {
		for _, f := range s.o.Flows(wk) {
			if signsIn(f) && !f.At.After(rc.at) {
				out.Sites = append(out.Sites, msgscan.Site(f.Host))
			}
		}
	}
	slices.Sort(out.Sites)
	out.Sites = slices.Compact(out.Sites)
	out.Exact = r.Channel == ChannelMail && meant(rc.addresses, before(k.given, rc.at))
	return out, nil
}

// AskedAboutLink ties a request to the owner to a link; it fails when the link moved on meanwhile.
func (s *Service) AskedAboutLink(ctx context.Context, l ClaimedLink, ask string) error {
	n, err := s.q.SignalLinkAsk(ctx, db.SignalLinkAskParams{Ask: ask, ID: l.ID, Was: l.Ask, OpenedAt: l.openedAt})
	return changed(n, err)
}

// OpenLink uses a link up, right before it is opened. Of two calls one gets it.
func (s *Service) OpenLink(ctx context.Context, wk string, l ClaimedLink) error {
	if l.Opened && l.Strayed == "" {
		return ErrOpened
	}
	at := s.o.Now().Unix()
	if at == l.openedAt {
		at++
	}
	n, err := s.q.SignalLinkOpen(ctx, db.SignalLinkOpenParams{At: at, ID: l.ID, Was: l.Ask, OpenedAt: l.openedAt})
	if err := changed(n, err); err != nil {
		return err
	}
	s.record(ctx, wk, map[string]any{"event": "opened", "id": l.ID, "site": l.Site})
	s.o.Log.Info("signal link opened", "id", l.ID, "work", wk)
	return nil
}

func changed(n int64, err error) error {
	if err == nil && n == 0 {
		return ErrOpened
	}
	return err
}

// LinkStrayed notes that a link ended on another site, whose page was closed.
func (s *Service) LinkStrayed(ctx context.Context, wk string, l ClaimedLink, site string) error {
	s.record(ctx, wk, map[string]any{"event": "strayed", "id": l.ID, "site": site})
	return s.q.SignalLinkStrayed(ctx, db.SignalLinkStrayedParams{Strayed: textcap.Line(site, 253), ID: l.ID})
}
