package gitssh

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"strconv"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

const (
	KeyEnabled = "git.ssh"
	KeyPort    = "git.port"
)

type Settings interface {
	Bool(ctx context.Context, key string) bool
	Int(ctx context.Context, key string) int
	Subscribe(f func(key, value string))
}

// Access is git over SSH as the owner sets it up: the switch, the port, the keys.
type Access struct {
	*Keys
	server   *Server
	settings Settings
	log      *slog.Logger
	poke     chan struct{}

	mu  sync.Mutex
	err string
}

func NewAccess(keys *Keys, repo Repository, st Settings, limits Limits, log *slog.Logger) *Access {
	a := &Access{Keys: keys, settings: st, log: log, poke: make(chan struct{}, 1)}
	a.server = NewServer(Options{Repo: repo, Limits: limits, HostKey: keys.Signer, Allowed: keys.Allowed, Used: keys.Used, Now: keys.now, Log: log})
	st.Subscribe(func(key, _ string) {
		if key == KeyEnabled || key == KeyPort {
			a.wake()
		}
	})
	return a
}

func (a *Access) wake() {
	select {
	case a.poke <- struct{}{}:
	default:
	}
}

// Follow opens and closes the port as the settings say.
func (a *Access) Follow(ctx context.Context) {
	addr := ""
	if a.settings.Bool(ctx, KeyEnabled) {
		addr = ":" + strconv.Itoa(a.settings.Int(ctx, KeyPort))
	}
	err, text := a.server.Listen(ctx, addr), ""
	if err != nil {
		text = "the port could not be opened"
		if _, isNet := errors.AsType[net.Error](err); !isNet {
			text = "the key of the server could not be read"
		}
	}
	a.mu.Lock()
	was := a.err
	a.err = text
	a.mu.Unlock()
	if text != "" && text != was {
		a.log.Warn("git over ssh: " + text)
	}
}

// Run follows the settings until ctx is done.
func (a *Access) Run(ctx context.Context, every time.Duration) {
	defer a.server.Close()
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		a.Follow(ctx)
		select {
		case <-ctx.Done():
			return
		case <-a.poke:
		case <-t.C:
		}
	}
}

func (a *Access) Addr() net.Addr { return a.server.Addr() }

// Delete takes a key away and ends what is connected with it.
func (a *Access) Delete(ctx context.Context, id string) error {
	err := a.Keys.Delete(ctx, id)
	if err == nil {
		a.server.Drop(id)
	}
	return err
}

type GitState struct {
	Enabled     bool     `json:"enabled"`
	Port        int      `json:"port"`
	Listening   bool     `json:"listening"`
	Error       string   `json:"error,omitempty" doc:"Why the port is not open though it should be"`
	User        string   `json:"user"`
	Path        string   `json:"path" doc:"Path of the only repository"`
	Branch      string   `json:"branch"`
	HostKey     string   `json:"hostKey,omitempty" doc:"Public key of the server; empty until it is turned on for the first time"`
	Fingerprint string   `json:"fingerprint,omitempty" doc:"What git shows at the first connection"`
	Keys        []GitKey `json:"keys"`
}

func (a *Access) State(ctx context.Context) (GitState, error) {
	keys, err := a.List(ctx)
	if err != nil {
		return GitState{}, err
	}
	host, err := a.HostKey(ctx)
	if err != nil {
		return GitState{}, err
	}
	a.mu.Lock()
	text := a.err
	a.mu.Unlock()
	st := GitState{
		Enabled: a.settings.Bool(ctx, KeyEnabled), Port: a.settings.Int(ctx, KeyPort), Listening: a.server.Addr() != nil,
		Error: text, User: User, Path: RepoPath, Branch: Branch.Short(), Keys: keys,
	}
	if host != nil {
		st.HostKey, st.Fingerprint = string(ssh.MarshalAuthorizedKey(host)), ssh.FingerprintSHA256(host)
	}
	return st, nil
}
