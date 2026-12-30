package sources

import (
	"context"
	"errors"

	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/store"
)

type Access string

const (
	Public Access = "public"
	Key    Access = "key"
)

type Source struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Address   string `json:"address"`
	Access    Access `json:"access" enum:"public,key"`
	PublicKey string `json:"publicKey,omitempty"`
	Community bool   `json:"community,omitempty"`
	Off       bool   `json:"off,omitempty"`
	Commit    string `json:"commit,omitempty"`
	ReadAt    int64  `json:"readAt,omitempty"`
	Error     string `json:"error,omitempty" enum:",denied,missing,unavailable,host-key,empty,too-big"`
	Packs     int    `json:"packs"`
}

type Add struct {
	Name    string `json:"name"`
	Address string `json:"address"`
	Access  Access `json:"access"`
}

type Listed struct {
	Source   string             `json:"source"`
	Header   packfile.Header    `json:"header"`
	Digest   string             `json:"digest"`
	SeenAt   int64              `json:"seenAt"`
	Problems []packfile.Problem `json:"problems,omitempty"`
}

var (
	ErrNoPacks  = errors.New("sources: there are no packs at this address")
	ErrNotFound = errors.New("sources: no such source or pack")
	ErrInvalid  = errors.New("sources: this name or address cannot be used")
	ErrLimit    = errors.New("sources: there are as many sources as fit")
)

type Options struct {
	Store   *store.Store
	Secrets secrets.Store
	// Folder keeps the copies. Nothing in it has to survive.
	Folder string
}

type Service struct{}

func New(o Options) *Service {
	return &Service{}
}

func (s *Service) List(ctx context.Context) ([]Source, error) {
	return nil, errors.ErrUnsupported
}

func (s *Service) Add(ctx context.Context, in Add) (Source, error) {
	return Source{}, errors.ErrUnsupported
}

func (s *Service) SetOff(ctx context.Context, id string, off bool) error {
	return errors.ErrUnsupported
}

func (s *Service) AcceptHost(ctx context.Context, id string) error {
	return errors.ErrUnsupported
}

func (s *Service) Delete(ctx context.Context, id string) error {
	return errors.ErrUnsupported
}

func (s *Service) Look(ctx context.Context, id string) (Source, error) {
	return Source{}, errors.ErrUnsupported
}

func (s *Service) Packs(ctx context.Context) ([]Listed, error) {
	return nil, errors.ErrUnsupported
}

func (s *Service) Pack(ctx context.Context, source, id string) (packfile.Pack, error) {
	return packfile.Pack{}, errors.ErrUnsupported
}

func (s *Service) Withdrawn(ctx context.Context, source string) ([]packfile.Withdrawal, error) {
	return nil, errors.ErrUnsupported
}

func (s *Service) Send(ctx context.Context, fork Fork, p packfile.Pack, extra map[string][]byte) (compare string, err error) {
	return "", errors.ErrUnsupported
}

// SetFork makes a key for the owner's copy of a source, or keeps the one it has for the same address.
func (s *Service) SetFork(ctx context.Context, source, address, login string) (Fork, error) {
	return Fork{}, errors.ErrUnsupported
}

func (s *Service) Fork(ctx context.Context, source string) (Fork, error) {
	return Fork{}, errors.ErrUnsupported
}

// OnNew runs f after new packs of a source were read.
func (s *Service) OnNew(f func(ctx context.Context, source string)) {}

type Fork struct {
	Source    string `json:"source"`
	Address   string `json:"address"`
	Login     string `json:"login"`
	PublicKey string `json:"publicKey"`
}
