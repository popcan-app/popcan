// Package agreements holds what the owner agreed to for the services in the phone's image, and keeps the phone to it.
package agreements

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

type ServiceID string

const (
	MicroG ServiceID = "microg"
	Store  ServiceID = "store"
)

// Agreement is the text in force. A change of its meaning raises Version and names a new Text.
type Agreement struct {
	Service  ServiceID
	Version  int
	Text     string
	Packages []string
}

var current = []Agreement{
	{Service: MicroG, Version: 1, Text: "microgV1", Packages: []string{deviceapi.PackageGoogleServices, deviceapi.PackagePlayStandIn}},
	{Service: Store, Version: 1, Text: "storeV1", Packages: []string{deviceapi.PackageStore}},
}

// ConsentID names a text the owner agrees to that turns nothing on: the rules of other people's apps, and what Stash is not safe for.
type ConsentID string

const (
	Apps  ConsentID = "apps"
	Stash ConsentID = "stash"
)

// ConsentText follows the rule of Agreement: another meaning is a new Version and a new Text.
type ConsentText struct {
	ID      ConsentID
	Version int
	Text    string
}

var consents = []ConsentText{
	{ID: Apps, Version: 1, Text: "appsV1"},
	{ID: Stash, Version: 1, Text: "stashV1"},
}

func Current() []Agreement { return slices.Clone(current) }

var (
	ErrOff     = errors.New("agreements: the owner has not turned this service on")
	ErrPending = errors.New("agreements: the owner has to accept the agreement of this service first")
	ErrVersion = errors.New("agreements: another version of the agreement is in force now")
	ErrInvalid = errors.New("agreements: invalid choice")
	ErrPhone   = errors.New("agreements: the service does not run on the phone now")
)

type Choice struct {
	Service ServiceID `json:"service" enum:"microg,store"`
	On      bool      `json:"on"`
	Version int       `json:"version,omitempty" minimum:"0" maximum:"1000000" doc:"The version the owner has read; needed to turn a service on"`
}

type Consent struct {
	ID      ConsentID `json:"id" enum:"apps,stash"`
	Version int       `json:"version" minimum:"1" maximum:"1000000" doc:"The version the owner has read"`
}

// Agreed is what the owner said about one consent.
type Agreed struct {
	ConsentText
	AcceptedV  int
	AcceptedAt int64
}

// Pending: never accepted, or only another version than the one in force.
func (a Agreed) Pending() bool { return a.AcceptedV != a.Version }

// Standing is what the owner said about one service.
type Standing struct {
	Agreement
	Decided    bool
	Wanted     bool
	AcceptedV  int
	AcceptedAt int64
	inForce    bool
}

// Pending asks the owner again: nothing was said yet, or a wanted service has a newer agreement.
func (s Standing) Pending() bool { return !s.Decided || s.Wanted && !s.inForce }

// Allowed is the only thing that turns a service on.
func (s Standing) Allowed() bool { return s.Wanted && s.inForce }

type Options struct {
	Store      *store.Store
	Now        func() time.Time
	Agreements []Agreement
	Consents   []ConsentText
}

type Service struct {
	o     Options
	mu    sync.Mutex
	after []func()
}

func New(o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Agreements == nil {
		o.Agreements = Current()
	}
	if o.Consents == nil {
		o.Consents = slices.Clone(consents)
	}
	return &Service{o: o}
}

// OnChange hears of every decision after it is stored.
func (s *Service) OnChange(f func()) {
	s.mu.Lock()
	s.after = append(s.after, f)
	s.mu.Unlock()
}

func (s *Service) Standings(ctx context.Context) ([]Standing, error) {
	return s.standings(ctx, s.o.Store.Q)
}

func (s *Service) standings(ctx context.Context, q *db.Queries) ([]Standing, error) {
	accepted, err := q.AgreementAcceptances(ctx)
	if err != nil {
		return nil, err
	}
	choices, err := q.AgreementChoices(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Standing, 0, len(s.o.Agreements))
	for _, a := range s.o.Agreements {
		st := Standing{Agreement: a}
		st.AcceptedV, st.AcceptedAt = lastAccepted(accepted, string(a.Service), a.Version)
		st.inForce = st.AcceptedV == a.Version
		if i := slices.IndexFunc(choices, func(c db.AgreementChoice) bool { return c.Service == string(a.Service) }); i >= 0 {
			st.Decided, st.Wanted = true, choices[i].Wanted == 1
		}
		out = append(out, st)
	}
	return out, nil
}

// lastAccepted is the version in force when the owner accepted it, else the newest accepted one.
func lastAccepted(rows []db.AgreementAcceptance, id string, version int) (v int, at int64) {
	for _, r := range rows {
		if r.Service == id && (v == 0 || r.Version == int64(version)) {
			v, at = int(r.Version), r.AcceptedAt
		}
	}
	return v, at
}

func (s *Service) Agreed(ctx context.Context) ([]Agreed, error) { return s.agreed(ctx, s.o.Store.Q) }

func (s *Service) agreed(ctx context.Context, q *db.Queries) ([]Agreed, error) {
	rows, err := q.AgreementAcceptances(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Agreed, 0, len(s.o.Consents))
	for _, c := range s.o.Consents {
		a := Agreed{ConsentText: c}
		a.AcceptedV, a.AcceptedAt = lastAccepted(rows, string(c.ID), c.Version)
		out = append(out, a)
	}
	return out, nil
}

// Allowed is nil only while the owner wants the service and accepted the agreement in force.
func (s *Service) Allowed(ctx context.Context, id ServiceID) error {
	list, err := s.Standings(ctx)
	if err != nil {
		return err
	}
	for _, st := range list {
		switch {
		case st.Service != id:
		case st.Allowed():
			return nil
		case st.Pending():
			return ErrPending
		}
	}
	return ErrOff
}

// Owns says which service an app of the image belongs to.
func (s *Service) Owns(pkg string) (ServiceID, bool) {
	for _, a := range s.o.Agreements {
		if slices.Contains(a.Packages, pkg) {
			return a.Service, true
		}
	}
	return "", false
}

// Decide stores the owner's word, all of it or nothing. Only the API calls it, after it saw the owner's own session.
func (s *Service) Decide(ctx context.Context, actor string, choices []Choice, accept ...Consent) error {
	if len(choices)+len(accept) == 0 || len(choices) > len(s.o.Agreements) || len(accept) > len(s.o.Consents) {
		return ErrInvalid
	}
	seen := map[ServiceID]bool{}
	for _, c := range choices {
		if seen[c.Service] {
			return ErrInvalid
		}
		seen[c.Service] = true
	}
	now := s.o.Now().Unix()
	err := s.o.Store.Tx(ctx, func(q *db.Queries) error {
		list, err := s.standings(ctx, q)
		if err != nil {
			return err
		}
		for _, c := range choices {
			i := slices.IndexFunc(list, func(st Standing) bool { return st.Service == c.Service })
			if i < 0 {
				return ErrInvalid
			}
			st := list[i]
			if c.On && c.Version != st.Version {
				return ErrVersion
			}
			if err := s.decide(ctx, q, actor, st, c.On, now); err != nil {
				return err
			}
		}
		return s.accept(ctx, q, actor, accept, now)
	})
	if err != nil || len(choices) == 0 {
		return err
	}
	s.mu.Lock()
	after := slices.Clone(s.after)
	s.mu.Unlock()
	for _, f := range after {
		f()
	}
	return nil
}

func (s *Service) accept(ctx context.Context, q *db.Queries, actor string, accept []Consent, now int64) error {
	list, err := s.agreed(ctx, q)
	if err != nil {
		return err
	}
	for _, c := range accept {
		i := slices.IndexFunc(list, func(a Agreed) bool { return a.ID == c.ID })
		if i < 0 {
			return ErrInvalid
		}
		a := &list[i]
		if c.Version != a.Version {
			return ErrVersion
		}
		if !a.Pending() {
			continue
		}
		id, err := q.AddAuditID(ctx, db.AddAuditIDParams{At: now, Actor: actor, Action: "consent-accepted.v" + strconv.Itoa(a.Version), Target: string(a.ID), Detail: "200"})
		if err != nil {
			return err
		}
		if err := q.AgreementAccept(ctx, db.AgreementAcceptParams{Service: string(a.ID), Version: int64(a.Version), Text: a.Text, AcceptedAt: now, AuditID: id}); err != nil {
			return err
		}
		a.AcceptedV = a.Version
	}
	return nil
}

func (s *Service) decide(ctx context.Context, q *db.Queries, actor string, st Standing, on bool, now int64) error {
	note := func(action string) (int64, error) {
		return q.AddAuditID(ctx, db.AddAuditIDParams{At: now, Actor: actor, Action: action, Target: string(st.Service), Detail: "200"})
	}
	version := ".v" + strconv.Itoa(st.Version)
	wanted := int64(0)
	switch {
	case on:
		wanted = 1
		if !st.inForce {
			id, err := note("agreement-accepted" + version)
			if err != nil {
				return err
			}
			if err := q.AgreementAccept(ctx, db.AgreementAcceptParams{Service: string(st.Service), Version: int64(st.Version), Text: st.Text, AcceptedAt: now, AuditID: id}); err != nil {
				return err
			}
		}
		if !st.Wanted {
			if _, err := note("service-on"); err != nil {
				return err
			}
		}
	case st.Pending():
		if _, err := note("agreement-declined" + version); err != nil {
			return err
		}
	case st.Wanted:
		if _, err := note("service-off"); err != nil {
			return err
		}
	}
	return q.AgreementChoose(ctx, db.AgreementChooseParams{Service: string(st.Service), Wanted: wanted, ChosenAt: now})
}
