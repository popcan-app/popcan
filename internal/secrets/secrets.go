package secrets

import (
	"context"
	"errors"
	"slices"
)

var (
	ErrNotFound    = errors.New("secrets: not found")
	ErrInvalid     = errors.New("secrets: invalid secret")
	ErrUnavailable = errors.New("secrets: store unavailable")
)

type Kind string

const (
	KindPassword Kind = "password"
	KindKey      Kind = "key"
)

type Secret struct {
	Kind     Kind
	Name     string
	Username string
	Value    string
	Note     string
	Private  bool
	By       Actor
}

type Actor struct {
	Kind string
	Name string
}

var actorKinds = []string{"", "you", "agent", "skill", "task", "mcp"}

func ValidActor(a Actor) bool {
	return slices.Contains(actorKinds, a.Kind) && len(a.Name) <= 120
}

type Store interface {
	Put(ctx context.Context, id string, s Secret) (string, error)
	Value(ctx context.Context, id string, reader string) (string, error)
	Delete(ctx context.Context, id string) error
}
