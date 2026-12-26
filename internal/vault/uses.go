package vault

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	usedField   = "field"
	usedValue   = "value"
	usedPersona = "persona"
)

// Place is the app or the site something of an entry went to.
type Place struct {
	App  string
	Site string
}

// StashUse is what the history says of one use of an entry. It holds no value.
type StashUse struct {
	At   int64      `json:"at"`
	By   StashActor `json:"by"`
	Used []string   `json:"used,omitempty" enum:"login,password,code,passkey,value,field,persona" doc:"What of it was used"`
	App  string     `json:"app,omitempty" doc:"The app it went to, as com.pkg or com.pkg@<user>"`
	Site string     `json:"site,omitempty" doc:"The site it went to"`
}

// StashService is one of the owner's own services.
type StashService struct {
	Name  string `json:"name"`
	Title string `json:"title"`
}

// StashAlias says that the login name or the email of an entry is an alias Popcan made.
type StashAlias struct {
	Address string `json:"address"`
	Site    string `json:"site"`
	Service string `json:"service" enum:"simplelogin,addy"`
}

type mark struct {
	change, summary, used string
	place                 Place
}

func usedOf(part string) string {
	switch part {
	case PartLogin, PartPassword, PartCode:
		return part
	}
	return usedField
}

func wholeOf(r db.StashEntry) string {
	switch Kind(r.Kind) {
	case KindLogin:
		return PartPassword
	case KindPersona:
		return usedPersona
	}
	return usedValue
}

// noted adds one line to the history of an entry and lets go of what is older than its last keepHistory.
func (s *Service) noted(ctx context.Context, q *db.Queries, id string, by StashActor, m mark) error {
	_, err := s.line(ctx, q, id, by, m)
	return err
}

func (s *Service) line(ctx context.Context, q *db.Queries, id string, by StashActor, m mark) (int64, error) {
	at, err := q.StashAddHistory(ctx, db.StashAddHistoryParams{
		EntryID: id, At: s.now().Unix(), ActorKind: by.Kind, Actor: by.Name, Change: m.change, Summary: m.summary,
		Used: m.used, App: textcap.Line(m.place.App, 255), Site: textcap.Line(m.place.Site, 253),
	})
	if err != nil {
		return 0, err
	}
	rows, err := q.StashHistory(ctx, db.StashHistoryParams{EntryID: id, Limit: keepHistory})
	if err == nil && len(rows) == keepHistory {
		return at, q.StashPruneHistory(ctx, db.StashPruneHistoryParams{EntryID: id, ID: rows[len(rows)-1].ID})
	}
	return at, nil
}

func (s *Service) lastUse(ctx context.Context, id string) (*StashUse, error) {
	h, err := s.st.Q.StashLastUse(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil //nolint:nilnil // not used yet
	}
	if err != nil {
		return nil, err
	}
	return &StashUse{At: h.At, By: StashActor{Kind: h.ActorKind, Name: h.Actor}, Used: strings.Fields(h.Used), App: h.App, Site: h.Site}, nil
}

// users are the skills whose slots the entry fills or that may use its code, and the owner's services made of them.
func (s *Service) users(ctx context.Context, r db.StashEntry) (skills []string, services []StashService, err error) {
	rows, err := s.st.Q.StashSlots(ctx)
	if err != nil {
		return nil, nil, err
	}
	for _, sl := range rows {
		if sl.EntryID.Valid && sl.EntryID.String == r.ID {
			skills = append(skills, slotOf(sl).Skills...)
		}
	}
	if r.HasCode == 1 {
		slugs := []string{r.Slug}
		parts, err := s.st.Q.StashParts(ctx, r.ID)
		if err != nil {
			return nil, nil, err
		}
		for _, p := range parts {
			var g gave
			if json.Unmarshal([]byte(p.Gave), &g) == nil && g.Code {
				slugs = append(slugs, p.Slug)
			}
		}
		for _, slug := range slugs {
			more, err := s.st.Q.StashCodeSkills(ctx, "stash.otp:"+slug)
			if err != nil {
				return nil, nil, err
			}
			skills = append(skills, more...)
		}
	}
	skills, services = merge(nil, skills), []StashService{}
	if len(skills) == 0 {
		return skills, services, nil
	}
	all, err := s.st.Q.ListMCPServices(ctx)
	if err != nil {
		return nil, nil, err
	}
	for _, sv := range all {
		var tools []struct {
			Function string `json:"function"`
		}
		_ = json.Unmarshal([]byte(sv.Tools), &tools)
		uses := slices.ContainsFunc(tools, func(t struct {
			Function string `json:"function"`
		},
		) bool {
			slug, _, ok := strings.Cut(t.Function, "#")
			return ok && slices.Contains(skills, slug)
		})
		if uses || sv.Module != "" && slices.Contains(skills, sv.Module) {
			services = append(services, StashService{Name: sv.Name, Title: sv.Title})
		}
	}
	return skills, services, nil
}

func (s *Service) aliasOf(ctx context.Context, r db.StashEntry) (*StashAlias, error) {
	rows, err := s.st.Q.AliasSitesByAddress(ctx, []string{strings.ToLower(r.Email), strings.ToLower(r.Username)})
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return &StashAlias{Address: rows[0].Address, Site: rows[0].Site, Service: rows[0].Service}, nil
}

// Clear deletes for good every entry of the owner's list, what is in "Recently deleted" and what was joined into another.
// Entries of Popcan itself stay.
func (s *Service) Clear(ctx context.Context) (int, error) {
	n, err := s.st.Q.StashClear(ctx)
	if err == nil && n > 0 {
		s.notifyPasskey()
	}
	return int(n), err
}
