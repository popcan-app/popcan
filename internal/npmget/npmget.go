// Package npmget gives widget modules the packages they pin, always: resolved from exact pins, vetted, fetched
// with their integrity checked and bundled by Bun without a network in popcan-app/agents (DECISIONS 216, 219).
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

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	// MaxBundle is the largest bundle a module may import.
	MaxBundle = 4 << 20
	// MaxCache is how much bundles may keep on disk; the least recently used go first.
	MaxCache = 512 << 20
	// MaxPrepare is how long resolving and downloading a module's packages may take.
	MaxPrepare = 5 * time.Minute
	// Registry is the setting that names the registry or mirror packages come from.
	Registry = "npm.registry"
	// MaxMemory is how many bytes of checked bundles stay in memory, so drawing a view reads no file.
	MaxMemory = 32 << 20
	// touchEvery is how stale the last use of a lock may get before it is written again.
	touchEvery = time.Hour

	lockVersion = 1
)

var (
	ErrRefused = errors.New("npmget: refused")
	// ErrNotReady is a bundle that is not made yet where none may be made, as when a view is drawn.
	ErrNotReady  = fmt.Errorf("%w: the packages of this module are not bundled yet", scripthost.ErrUnavailable)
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

type Options struct {
	// Dir keeps the bundles, $POPCAN_DATA/npm.
	Dir string
	Q   *db.Queries
	// Registry names the registry the owner set, DefaultRegistry when empty.
	Registry func(context.Context) string
	Bundler  Bundler
	// Client is for tests; without it the registry is reached on public addresses only.
	Client *http.Client
	Now    func() time.Time
	// Closes says that a version closes a known hole of one installed here, so it may be younger than MinAge.
	Closes func(ctx context.Context, name, version string) bool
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

// Versions are the packages of the lock as name@version, in order.
func (l Lock) Versions() []string {
	out := make([]string, 0, len(l.Packages))
	for _, e := range l.Packages {
		out = append(out, e.Name+"@"+e.Version)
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

type held struct {
	mu sync.Mutex
	n  int
}

type Service struct {
	o     Options
	mu    sync.Mutex
	keys  map[string]*held
	build chan struct{}
	mem   memory
}

func New(o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Cache <= 0 {
		o.Cache = MaxCache
	}
	return &Service{o: o, keys: map[string]*held{}, build: make(chan struct{}, 1), mem: memory{most: MaxMemory, code: map[string]string{}}}
}

func (s *Service) registry(ctx context.Context) string {
	if s.o.Registry == nil {
		return ""
	}
	return s.o.Registry(ctx)
}

// hold lets one caller at a time work on the pins of key; the entry goes when nobody holds or waits for it.
func (s *Service) hold(key string) func() {
	s.mu.Lock()
	h := s.keys[key]
	if h == nil {
		h = &held{}
		s.keys[key] = h
	}
	h.n++
	s.mu.Unlock()
	h.mu.Lock()
	return func() {
		h.mu.Unlock()
		s.mu.Lock()
		if h.n--; h.n == 0 {
			delete(s.keys, key)
		}
		s.mu.Unlock()
	}
}

// Get gives the bundle of pins: from the cache, else made again from its lock, else resolved, vetted, fetched and
// bundled for the first time. Only one bundle is made at a time.
func (s *Service) Get(ctx context.Context, pins Pins) (Bundle, error) {
	return s.get(ctx, pins.Key(), pins, s.bundle)
}

// get gives what pack makes of the packages of pins, kept under key.
func (s *Service) get(ctx context.Context, key string, pins Pins, pack packer) (Bundle, error) {
	if len(pins) == 0 {
		return Bundle{}, fmt.Errorf("%w: no packages", ErrRefused)
	}
	defer s.hold(key)()
	lock, row, found, err := s.kept(ctx, key)
	if err != nil {
		return Bundle{}, err
	}
	if found {
		if b, ok := s.cached(ctx, key, lock, row); ok {
			return b, nil
		}
		return s.make(ctx, key, lock, row.CreatedAt, pack)
	}
	if err := s.wait(ctx); err != nil {
		return Bundle{}, err
	}
	lock, err = s.lock(ctx, pins)
	<-s.build
	if err != nil {
		return Bundle{}, err
	}
	return s.make(ctx, key, lock, s.o.Now().UnixMilli(), pack)
}

// Cached gives the bundle of pins only when it is made and kept: it never reaches the registry or the bundler and
// never waits for a bundle being made. Anything else is ErrNotReady, an outage of the caller.
func (s *Service) Cached(ctx context.Context, pins Pins) (Bundle, error) {
	if len(pins) == 0 {
		return Bundle{}, fmt.Errorf("%w: no packages", ErrRefused)
	}
	key := pins.Key()
	lock, row, found, err := s.kept(ctx, key)
	if err != nil {
		return Bundle{}, err
	}
	if !found {
		return Bundle{}, ErrNotReady
	}
	if b, ok := s.cached(ctx, key, lock, row); ok {
		return b, nil
	}
	return Bundle{}, ErrNotReady
}

// Locked is the lock kept for pins, as Get made it. It never reaches the registry.
func (s *Service) Locked(ctx context.Context, pins Pins) (Lock, bool, error) {
	lock, _, found, err := s.kept(ctx, pins.Key())
	return lock, found, err
}

func (s *Service) kept(ctx context.Context, key string) (Lock, db.NpmLock, bool, error) {
	row, err := s.o.Q.GetNpmLock(ctx, key)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return Lock{}, row, false, nil
	case err != nil:
		return Lock{}, row, false, err
	}
	var lock Lock
	if err := json.Unmarshal([]byte(row.Lock), &lock); err != nil || lock.Version != lockVersion {
		return Lock{}, row, false, fmt.Errorf("%w: the kept lock cannot be read", ErrRefused)
	}
	return lock, row, true, nil
}

func (s *Service) cached(ctx context.Context, key string, lock Lock, row db.NpmLock) (Bundle, bool) {
	code, ok := s.read(row.Bundle)
	if !ok {
		return Bundle{}, false
	}
	if now := s.o.Now(); now.Sub(time.UnixMilli(row.UsedAt)) >= touchEvery {
		_ = s.o.Q.TouchNpmLock(ctx, db.TouchNpmLockParams{UsedAt: now.UnixMilli(), Pins: key})
	}
	return Bundle{Lock: lock, Code: code, SHA256: row.Bundle}, true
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
func (s *Service) lock(ctx context.Context, pins Pins) (Lock, error) {
	ctx, cancel := context.WithTimeout(ctx, MaxPrepare)
	defer cancel()
	reg, err := newRegistry(s.registry(ctx), s.o.Client)
	if err != nil {
		return Lock{}, err
	}
	r := &resolver{reg: reg, now: s.o.Now(), closes: s.o.Closes}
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

// packer makes the one file that is kept of a lock's packages.
type packer func(ctx context.Context, lock Lock) (string, error)

func (s *Service) bundle(ctx context.Context, lock Lock) (string, error) {
	if s.o.Bundler == nil {
		return "", fmt.Errorf("%w: nothing here can bundle packages", ErrRefused)
	}
	files := map[string][]byte{}
	if err := s.fetch(ctx, lock, func(name string, u Unpacked) error {
		forBundle(name, u, files)
		return nil
	}); err != nil {
		return "", err
	}
	code, err := s.o.Bundler.Bundle(ctx, lock.Imports, files)
	if err == nil && len(code) > MaxBundle {
		return "", fmt.Errorf("%w: the bundle is larger than 4 MiB", ErrTooLarge)
	}
	return code, err
}

// make downloads the packages of a lock, checks every file, and packs and keeps them.
func (s *Service) make(ctx context.Context, key string, lock Lock, created int64, pack packer) (Bundle, error) {
	if err := s.wait(ctx); err != nil {
		return Bundle{}, err
	}
	defer func() { <-s.build }()
	code, err := pack(ctx, lock)
	if err != nil {
		return Bundle{}, err
	}
	sum := sha256.Sum256([]byte(code))
	hash := hex.EncodeToString(sum[:])
	if err := s.write(hash, code); err != nil {
		return Bundle{}, err
	}
	s.mem.put(hash, code)
	lb, _ := json.Marshal(lock)
	now := s.o.Now().UnixMilli()
	if err := s.o.Q.PutNpmLock(ctx, db.PutNpmLockParams{Pins: key, Lock: string(lb), Bundle: hash, Size: int64(len(code)), CreatedAt: created, UsedAt: now}); err != nil {
		return Bundle{}, err
	}
	s.evict(ctx)
	return Bundle{Lock: lock, Code: code, SHA256: hash}, nil
}

func (s *Service) fetch(ctx context.Context, lock Lock, each func(name string, u Unpacked) error) error {
	ctx, cancel := context.WithTimeout(ctx, MaxPrepare)
	defer cancel()
	reg, err := newRegistry(s.registry(ctx), s.o.Client)
	if err != nil {
		return err
	}
	var size int64
	for _, e := range lock.Packages {
		tgz, err := reg.tarball(ctx, e)
		if err != nil {
			return err
		}
		u, err := Unpack(tgz, MaxTree-size)
		if err != nil {
			return fmt.Errorf("%w (%s@%s)", err, e.Name, e.Version)
		}
		size += u.Size
		if err := each(e.Name, u); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) path(hash string) string { return filepath.Join(s.o.Dir, hash+".js") }

func (s *Service) read(hash string) (string, bool) {
	if len(hash) != 64 {
		return "", false
	}
	if code, ok := s.mem.get(hash); ok {
		if st, err := os.Stat(s.path(hash)); err == nil && st.Size() == int64(len(code)) {
			return code, true
		}
		s.mem.drop(hash)
	}
	b, err := os.ReadFile(s.path(hash))
	if err != nil {
		return "", false
	}
	sum := sha256.Sum256(b)
	if hex.EncodeToString(sum[:]) != hash {
		return "", false
	}
	s.mem.put(hash, string(b))
	return string(b), true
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
			s.mem.drop(r.Bundle)
			_ = os.Remove(s.path(r.Bundle))
		}
	}
}

// memory keeps checked bundles by hash, the least recently used going first past most bytes.
type memory struct {
	mu    sync.Mutex
	most  int
	size  int
	code  map[string]string
	order []string
}

func (m *memory) get(hash string) (string, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	code, ok := m.code[hash]
	if ok {
		m.order = append(slices.DeleteFunc(m.order, func(h string) bool { return h == hash }), hash)
	}
	return code, ok
}

func (m *memory) put(hash, code string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.code[hash]; ok || len(code) > min(m.most, MaxBundle) {
		return
	}
	m.code[hash], m.size = code, m.size+len(code)
	m.order = append(m.order, hash)
	for m.size > m.most && len(m.order) > 0 {
		old := m.order[0]
		m.order = m.order[1:]
		m.size -= len(m.code[old])
		delete(m.code, old)
	}
}

func (m *memory) drop(hash string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if code, ok := m.code[hash]; ok {
		m.size -= len(code)
		delete(m.code, hash)
		m.order = slices.DeleteFunc(m.order, func(h string) bool { return h == hash })
	}
}
