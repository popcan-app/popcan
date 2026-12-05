package secrets

import (
	"context"
	"errors"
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
}

type Store interface {
	Put(ctx context.Context, id string, s Secret) (string, error)
	Value(ctx context.Context, id string, reader string) (string, error)
	Delete(ctx context.Context, id string) error
}
