package contacts

import (
	"context"
	"math"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/page"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	LevelNone = "none"
	LevelSome = "some"
	LevelAll  = "all"

	KindOwner = "owner"
	KindToken = "token"
	KindAgent = "agent"
	KindTask  = "task"
	// KindService is a program with the key of one service: it sees the contacts API clients see.
	KindService = "service"

	SettingConflict = "contacts.conflictRule"
	SettingLabels   = "contacts.access.labels"

	MaxAudit = 5000
)

var Levels = []string{LevelNone, LevelSome, LevelAll}

var accessKeys = map[string]string{
	KindToken:   "contacts.access.token",
	KindService: "contacts.access.token",
}

type Scope struct {
	Level  string
	Shared []string
}

var Everything = Scope{Level: LevelAll}

func (sc Scope) shared() string {
	if len(sc.Shared) == 0 {
		return ""
	}
	return "\n" + strings.Join(sc.Shared, "\n") + "\n"
}

func (sc Scope) Allows(it ContactItem) bool {
	switch sc.Level {
	case LevelAll:
		return true
	case LevelSome:
		if it.Favorite {
			return true
		}
		for _, l := range it.Labels {
			if slices.Contains(sc.Shared, l) {
				return true
			}
		}
	}
	return false
}

func SharedLabels(raw string) []string {
	return cleanLabels(strings.Split(raw, ","))
}

func (s *Service) ScopeFor(ctx context.Context, kind string) Scope {
	if kind == KindOwner {
		return Everything
	}
	key, ok := accessKeys[kind]
	if !ok {
		return Scope{Level: LevelNone}
	}
	level := s.setting(ctx, key)
	if !slices.Contains(Levels, level) {
		level = LevelNone
	}
	return Scope{Level: level, Shared: SharedLabels(s.setting(ctx, SettingLabels))}
}

func (s *Service) GetIn(ctx context.Context, sc Scope, id string) (ContactItem, error) {
	if sc.Level == LevelNone {
		return ContactItem{}, ErrForbidden
	}
	it, err := s.Get(ctx, id)
	if err != nil {
		return ContactItem{}, err
	}
	if !sc.Allows(it) {
		return ContactItem{}, ErrNotFound
	}
	return it, nil
}

type ContactAuditEntry struct {
	ID     int64  `json:"id"`
	At     int64  `json:"at"`
	Kind   string `json:"kind" enum:"owner,token,agent,task,service"`
	Actor  string `json:"actor,omitempty"`
	Action string `json:"action"`
	Target string `json:"target,omitempty"`
	Count  int    `json:"count"`
}

type ContactAuditPage struct {
	Items []ContactAuditEntry `json:"items"`
	Next  int64               `json:"next,omitempty"`
}

func (s *Service) Audit(ctx context.Context, kind, actor, action, target string, count int) {
	_ = s.st.Q.ContactAuditAdd(ctx, db.ContactAuditAddParams{
		At: s.now().Unix(), ActorKind: textcap.Line(kind, 20), ActorID: textcap.Line(actor, 100),
		Action: textcap.Line(action, 40), Target: textcap.Line(target, 300), Count: int64(max(count, 0)),
	})
	_ = s.st.Q.ContactAuditTrim(ctx, MaxAudit)
}

func (s *Service) AuditLog(ctx context.Context, before int64, limit int) (ContactAuditPage, error) {
	if before <= 0 {
		before = math.MaxInt64
	}
	lim := page.Limit(limit)
	rows, err := s.st.Q.ContactAuditList(ctx, db.ContactAuditListParams{Before: before, Lim: int64(lim) + 1})
	if err != nil {
		return ContactAuditPage{}, err
	}
	out := ContactAuditPage{Items: make([]ContactAuditEntry, 0, min(len(rows), lim))}
	if len(rows) > lim {
		rows = rows[:lim]
		out.Next = rows[lim-1].ID
	}
	for _, r := range rows {
		out.Items = append(out.Items, ContactAuditEntry{ID: r.ID, At: r.At, Kind: r.ActorKind, Actor: r.ActorID, Action: r.Action, Target: r.Target, Count: int(r.Count)})
	}
	return out, nil
}
