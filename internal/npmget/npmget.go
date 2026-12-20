// Package npmget gives widget modules npm packages the owner allowed: resolved from exact pins, vetted, fetched
// with their integrity checked and bundled without a network by the supervisor of popcan-app/agents (DECISIONS 216).
package npmget

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	// MaxBundle is the largest bundle a module may import.
	MaxBundle = 4 << 20
	// MaxCache is how much bundles may keep on disk; the least recently used go first.
	MaxCache = 512 << 20
	// MaxPrepare is how long resolving and downloading a module's packages may take.
	MaxPrepare = 5 * time.Minute
	// Enabled and Registry are the settings: npm packages are off until the owner turns them on.
	Enabled  = "npm.enabled"
	Registry = "npm.registry"

	lockVersion = 1
)

var (
	ErrOff       = errors.New("npmget: npm packages are off; the owner turns them on in Settings, Agent")
	ErrRefused   = errors.New("npmget: refused")
	ErrNotFound  = fmt.Errorf("%w", ErrRefused)
	ErrYoung     = fmt.Errorf("%w", ErrRefused)
	ErrConflict  = fmt.Errorf("%w", ErrRefused)
	ErrScripts   = fmt.Errorf("%w", ErrRefused)
	ErrNative    = fmt.Errorf("%w", ErrRefused)
	ErrLicence   = fmt.Errorf("%w", ErrRefused)
	ErrIntegrity = fmt.Errorf("%w", ErrRefused)
	ErrTooLarge  = fmt.Errorf("%w", ErrRefused)
)

// Bundler bundles the files of packages into one ES module without running them (runner.Host).
type Bundler interface {
	Bundle(ctx context.Context, imports []string, files map[string][]byte) (string, error)
}

type Settings struct {
	Enabled  bool
	Registry string
}

type Options struct {
	// Dir keeps the bundles, $POPCAN_DATA/npm.
	Dir      string
	Q        *db.Queries
	Settings func(context.Context) Settings
	Bundler  Bundler
	Client   *http.Client
	Now      func() time.Time
	// Cache is how many bytes of bundles are kept, MaxCache when 0.
	Cache int64
}

// Entry is one package of a lock.
type Entry struct {
	Name         string            `json:"name"`
	Version      string            `json:"version"`
	Integrity    string            `json:"integrity"`
	Licence      string            `json:"licence"`
	Resolved     string            `json:"resolved"`
	Dependencies map[string]string `json:"dependencies,omitempty"`
}

// Lock is every package a module's pins need, at one version each. It is made once per pins and kept.
type Lock struct {
	Version  int      `json:"lockfileVersion"`
	Imports  []string `json:"imports"`
	Packages []Entry  `json:"packages"`
}

// Needs are what every function of the module needs for the lock: npm:<name>@<version> of each package, so a
// new package or version waits for the owner like any new need.
func (l Lock) Needs() []string {
	out := make([]string, 0, len(l.Packages))
	for _, e := range l.Packages {
		out = append(out, Need(e.Name, e.Version))
	}
	slices.Sort(out)
	return out
}

// Bundle is a module's lock and the code made of it.
type Bundle struct {
	Lock   Lock
	Code   string
	SHA256 string
}

type Service struct {
	o     Options
	mu    sync.Mutex
	keys  map[string]*sync.Mutex
	build chan struct{}
}

func New(o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Cache <= 0 {
		o.Cache = MaxCache
	}
	return &Service{o: o, keys: map[string]*sync.Mutex{}, build: make(chan struct{}, 1)}
}

func (s *Service) Settings(ctx context.Context) Settings {
	if s == nil || s.o.Settings == nil {
		return Settings{}
	}
	return s.o.Settings(ctx)
}

func (s *Service) hold(key string) func() {
	s.mu.Lock()
	m := s.keys[key]
	if m == nil {
		m = &sync.Mutex{}
		s.keys[key] = m
	}
	s.mu.Unlock()
	m.Lock()
	return m.Unlock
}

// Get gives the bundle of pins: from the cache, else made again from its lock, else resolved, vetted, fetched and
// bundled for the first time. Only one bundle is made at a time.
func (s *Service) Get(ctx context.Context, pins Pins) (Bundle, error) {
	set := s.Settings(ctx)
	if !set.Enabled {
		return Bundle{}, ErrOff
	}
	if len(pins) == 0 {
		return Bundle{}, fmt.Errorf("%w: no packages", ErrRefused)
	}
	key := pins.Key()
	defer s.hold(key)()
	row, err := s.o.Q.GetNpmLock(ctx, key)
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return Bundle{}, err
	default:
		var lock Lock
		if err := json.Unmarshal([]byte(row.Lock), &lock); err != nil || lock.Version != lockVersion {
			return Bundle{}, fmt.Errorf("%w: the kept lock cannot be read", ErrRefused)
		}
		if code, ok := s.read(row.Bundle); ok {
			_ = s.o.Q.TouchNpmLock(ctx, db.TouchNpmLockParams{UsedAt: s.o.Now().UnixMilli(), Pins: key})
			return Bundle{Lock: lock, Code: code, SHA256: row.Bundle}, nil
		}
		return s.make(ctx, set, key, lock, row.CreatedAt)
	}
	if err := s.wait(ctx); err != nil {
		return Bundle{}, err
	}
	lock, err := s.lock(ctx, set, pins)
	<-s.build
	if err != nil {
		return Bundle{}, err
	}
	return s.make(ctx, set, key, lock, s.o.Now().UnixMilli())
}

func (s *Service) wait(ctx context.Context) error {
	select {
	case s.build <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// lock resolves and vets pins without downloading anything.
func (s *Service) lock(ctx context.Context, set Settings, pins Pins) (Lock, error) {
	ctx, cancel := context.WithTimeout(ctx, MaxPrepare)
	defer cancel()
	reg, err := newRegistry(set.Registry, s.o.Client)
	if err != nil {
		return Lock{}, err
	}
	r := &resolver{reg: reg, now: s.o.Now()}
	picks, err := r.resolve(ctx, pins)
	if err != nil {
		return Lock{}, err
	}
	lock := Lock{Version: lockVersion, Imports: pins.Names()}
	for _, name := range slices.Sorted(maps.Keys(picks)) {
		e, err := vet(reg, name, picks[name])
		if err != nil {
			return Lock{}, err
		}
		for dep := range dependencies(picks[name].m) {
			e.Dependencies[dep] = picks[dep].v.String()
		}
		lock.Packages = append(lock.Packages, e)
	}
	return lock, nil
}

// make downloads the packages of a lock, checks every file and has them bundled, then keeps the bundle.
func (s *Service) make(ctx context.Context, set Settings, key string, lock Lock, created int64) (Bundle, error) {
	if s.o.Bundler == nil {
		return Bundle{}, fmt.Errorf("%w: nothing here can bundle packages", ErrRefused)
	}
	if err := s.wait(ctx); err != nil {
		return Bundle{}, err
	}
	defer func() { <-s.build }()
	files, err := s.fetch(ctx, set, lock)
	if err != nil {
		return Bundle{}, err
	}
	code, err := s.o.Bundler.Bundle(ctx, lock.Imports, files)
	if err != nil {
		return Bundle{}, err
	}
	if len(code) > MaxBundle {
		return Bundle{}, fmt.Errorf("%w: the bundle is larger than 4 MiB", ErrTooLarge)
	}
	sum := sha256.Sum256([]byte(code))
	hash := hex.EncodeToString(sum[:])
	if err := s.write(hash, code); err != nil {
		return Bundle{}, err
	}
	lb, _ := json.Marshal(lock)
	now := s.o.Now().UnixMilli()
	if err := s.o.Q.PutNpmLock(ctx, db.PutNpmLockParams{Pins: key, Lock: string(lb), Bundle: hash, Size: int64(len(code)), CreatedAt: created, UsedAt: now}); err != nil {
		return Bundle{}, err
	}
	s.evict(ctx)
	return Bundle{Lock: lock, Code: code, SHA256: hash}, nil
}

func (s *Service) fetch(ctx context.Context, set Settings, lock Lock) (map[string][]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, MaxPrepare)
	defer cancel()
	reg, err := newRegistry(set.Registry, s.o.Client)
	if err != nil {
		return nil, err
	}
	files := map[string][]byte{}
	var size int64
	for _, e := range lock.Packages {
		tgz, err := reg.tarball(ctx, e)
		if err != nil {
			return nil, err
		}
		u, err := Unpack(tgz, MaxTree-size)
		if err != nil {
			return nil, fmt.Errorf("%w (%s@%s)", err, e.Name, e.Version)
		}
		size += u.Size
		forBundle(e.Name, u, files)
	}
	return files, nil
}

func (s *Service) path(hash string) string { return filepath.Join(s.o.Dir, hash+".js") }

func (s *Service) read(hash string) (string, bool) {
	if len(hash) != 64 {
		return "", false
	}
	b, err := os.ReadFile(s.path(hash))
	if err != nil {
		return "", false
	}
	sum := sha256.Sum256(b)
	return string(b), hex.EncodeToString(sum[:]) == hash
}

func (s *Service) write(hash, code string) error {
	if err := os.MkdirAll(s.o.Dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.o.Dir, ".bundle-*")
	if err != nil {
		return err
	}
	_, werr := tmp.WriteString(code)
	cerr := tmp.Close()
	if err := errors.Join(werr, cerr); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), s.path(hash))
}

// evict removes the least recently used bundles above MaxCache. Their locks stay, so they are made again when used.
func (s *Service) evict(ctx context.Context) {
	rows, err := s.o.Q.ListNpmBundles(ctx)
	if err != nil {
		return
	}
	var total int64
	keep := map[string]bool{}
	for _, r := range rows {
		total += r.Size
		if total <= s.o.Cache {
			keep[r.Bundle] = true
			continue
		}
		_ = s.o.Q.DropNpmBundle(ctx, r.Pins)
		if !keep[r.Bundle] {
			_ = os.Remove(s.path(r.Bundle))
		}
	}
}
