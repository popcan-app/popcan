package stash

import (
	"context"
	"errors"

	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/vault"
)

type Store struct {
	v    *vault.Service
	each bool
}

func New(v *vault.Service) *Store { return &Store{v: v} }

// NewShown is New for values that are shown to a person: the history notes every read.
func NewShown(v *vault.Service) *Store { return &Store{v: v, each: true} }

func actor(a secrets.Actor) vault.StashActor {
	if a.Kind == "" {
		return vault.StashActor{Kind: "you"}
	}
	return vault.StashActor{Kind: a.Kind, Name: a.Name}
}

func mapErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, vault.ErrNotFound):
		return secrets.ErrNotFound
	case errors.Is(err, vault.ErrInvalid):
		return secrets.ErrInvalid
	}
	return secrets.ErrUnavailable
}

func (s *Store) Put(ctx context.Context, id string, sec secrets.Secret) (string, error) {
	if sec.Name == "" || !secrets.ValidActor(sec.By) {
		return "", secrets.ErrInvalid
	}
	by := actor(sec.By)
	kind := vault.KindKey
	if sec.Kind == secrets.KindPassword {
		kind = vault.KindPassword
	}
	if id == "" {
		if sec.Value == "" {
			return "", secrets.ErrInvalid
		}
		v := sec.Value
		in := vault.StashInput{Kind: kind, Name: sec.Name, Username: sec.Username, Value: &v, Note: sec.Note, Literal: true}
		if sec.Private {
			m := &vault.StashMeta{}
			m.Readers.Skills, m.Readers.Agents, m.Readers.MCP = "never", "never", "never"
			in.Meta = m
		}
		e, err := s.v.Create(ctx, in, by)
		if err != nil {
			return "", mapErr(err)
		}
		return e.ID, nil
	}
	cur, err := s.v.Get(ctx, id)
	if err != nil {
		return "", mapErr(err)
	}
	in := vault.StashInput{Kind: cur.Kind, Name: sec.Name, Username: sec.Username, Note: sec.Note, Sites: cur.Sites, Apps: cur.Apps, Literal: true}
	if sec.Value != "" {
		v := sec.Value
		in.Value = &v
	}
	if _, err := s.v.Update(ctx, id, in, by); err != nil {
		return "", mapErr(err)
	}
	return id, nil
}

func (s *Store) Value(ctx context.Context, id, reader string) (string, error) {
	read := s.v.ReadFor
	if s.each {
		read = s.readEach
	}
	v, err := read(ctx, id, reader)
	if err != nil {
		return "", mapErr(err)
	}
	return v, nil
}

func (s *Store) readEach(ctx context.Context, id, reader string) (string, error) {
	e, err := s.v.Get(ctx, id)
	if err != nil {
		return "", err
	}
	return s.v.Resolve(ctx, e.Slug, vault.StashActor{Kind: "task", Name: reader})
}

func (s *Store) Delete(ctx context.Context, id string) error {
	if err := s.v.Delete(ctx, id); err != nil && !errors.Is(err, vault.ErrNotFound) {
		return mapErr(err)
	}
	return nil
}
