package sources

import (
	"context"
	"crypto/x509"
	"errors"
	"io/fs"
	"log/slog"
	"net/netip"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/packs/first"
	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/store"
)

type Access string

const (
	Public Access = "public"
	Key    Access = "key"
)

const (
	// Community is the id of the source every Popcan has.
	Community        = "community"
	CommunityAddress = "https://github.com/popcan-app/community"

	MaxSources = 32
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
	// ListBroken says that what the source took back cannot be read; what was read before holds.
	ListBroken bool `json:"listBroken,omitempty"`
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

type Fork struct {
	Source    string `json:"source"`
	Address   string `json:"address"`
	Login     string `json:"login"`
	PublicKey string `json:"publicKey"`
	// OtherHostKey says that the host shows another key than before. Nothing is sent until AcceptForkHost.
	OtherHostKey bool `json:"otherHostKey,omitempty"`
}

var (
	ErrNoPacks  = errors.New("sources: there are no packs at this address")
	ErrNotFound = errors.New("sources: no such source or pack")
	ErrInvalid  = errors.New("sources: this name or address cannot be used")
	ErrLimit    = errors.New("sources: there are as many sources as fit")

	ErrDenied      = errors.New("sources: the repository lets this key or address not in")
	ErrMissing     = errors.New("sources: there is no repository at this address")
	ErrUnavailable = errors.New("sources: the host does not answer")
	ErrHostKey     = errors.New("sources: the host shows another key than before")
	ErrTooBig      = errors.New("sources: the repository is too big")
	ErrKey         = errors.New("sources: the key is not in the Stash")

	// ErrRefused is a pack that is there and has problems; Packs names them.
	ErrRefused = errors.New("sources: this pack is not offered")
	// ErrBehind means that the owner's copy has another state of the pack than the source.
	ErrBehind = errors.New("sources: the copy of the repository is behind")
)

// Reason is the word of Source.Error for an error, empty for one that says nothing about the source.
func Reason(err error) string {
	for _, r := range []struct {
		err  error
		word string
	}{
		{ErrHostKey, "host-key"},
		{ErrDenied, "denied"},
		{ErrKey, "denied"},
		{ErrMissing, "missing"},
		{ErrTooBig, "too-big"},
		{ErrUnavailable, "unavailable"},
		{ErrNoPacks, "empty"},
	} {
		if errors.Is(err, r.err) {
			return r.word
		}
	}
	return ""
}

type Options struct {
	Store   *store.Store
	Secrets secrets.Store
	// Folder keeps the copies. Nothing in it has to survive.
	Folder string
	// Version is that of Popcan: another one reads the copies again, since it may know more or refuse more.
	Version string
	Log     *slog.Logger
	Now     func() time.Time
	// Loopback, for tests, lets a source be on this machine and trusts these certificates alone.
	Loopback *x509.CertPool

	community string
	first     fs.FS
	net       network
	limits    limits
	read      func(id string, files map[string][]byte, community bool) (packfile.Pack, []packfile.Problem)
	withdrawn func(text []byte) ([]packfile.Withdrawal, []packfile.Problem)
}

type Service struct {
	o Options
	// tmp begins the names of folders this process is filling.
	tmp string

	adding sync.Mutex
	// room keeps the memory to one repository at a time. Nobody waits for a host while in it.
	room chan struct{}

	mu     sync.Mutex
	places map[string]*place
	onNew  []func(ctx context.Context, source string)
}

func New(o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.community == "" {
		o.community = CommunityAddress
	}
	if o.first == nil {
		o.first = first.Packs()
	}
	if o.Loopback != nil {
		o.net.roots = o.Loopback
		o.net.allow = func(typed bool, a netip.Addr) bool { return typed && a.IsLoopback() }
	}
	if o.net.allow == nil {
		o.net.allow = allowed
	}
	if o.net.idle == 0 {
		o.net.idle = idleWait
	}
	if o.limits == (limits{}) {
		o.limits = packLimits
	}
	if o.read == nil {
		o.read = packfile.Read
	}
	if o.withdrawn == nil {
		o.withdrawn = packfile.ReadWithdrawn
	}
	return &Service{o: o, tmp: ids.New("tmp_"), room: make(chan struct{}, 1), places: map[string]*place{}}
}

// OnNew runs f after new packs of a source were read, or a new list of what it withdrew.
func (s *Service) OnNew(f func(ctx context.Context, source string)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onNew = append(s.onNew, f)
}

func (s *Service) tell(ctx context.Context, source string) {
	s.mu.Lock()
	fs := append([]func(context.Context, string){}, s.onNew...)
	s.mu.Unlock()
	for _, f := range fs {
		f(ctx, source)
	}
}
