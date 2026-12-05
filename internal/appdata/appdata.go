package appdata

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
)

var (
	ErrInvalid    = errors.New("appdata: invalid request")
	ErrNotFound   = errors.New("appdata: no copy")
	ErrTooLarge   = errors.New("appdata: limit exceeded")
	ErrIncomplete = errors.New("appdata: incomplete archive")
	ErrBusy       = errors.New("appdata: busy")
	ErrFailed     = errors.New("appdata: copy failed")
)

const (
	DefaultMaxEntries      = 20000
	DefaultMaxDatabases    = 200
	DefaultMaxFileBytes    = 256 << 20
	DefaultMaxPackageBytes = 256 << 20
	DefaultMaxStreamBytes  = 2 << 30
	DefaultMaxStoreBytes   = 4 << 30
	DefaultMaxCopies       = 2000
	DefaultMaxOpen         = 8
	manifestName           = "manifest.json"
	maxManifestBytes       = 1 << 20
)

type Options struct {
	Dir             string
	Now             func() time.Time
	Log             *slog.Logger
	Audit           func(ctx context.Context, action, target, detail string)
	MaxEntries      int
	MaxDatabases    int
	MaxFileBytes    int64
	MaxPackageBytes int64
	MaxStreamBytes  int64
	MaxStoreBytes   int64
	MaxCopies       int
	MaxOpen         int
}

type Database struct {
	Path        string `json:"path"`
	Size        int64  `json:"size"`
	WAL         bool   `json:"wal"`
	UserVersion int64  `json:"userVersion"`
	File        string `json:"file"`
}

type Manifest struct {
	Device    string     `json:"device"`
	Package   string     `json:"package"`
	CopiedAt  int64      `json:"copiedAt"`
	Bytes     int64      `json:"bytes"`
	Entries   int        `json:"entries"`
	Skipped   int        `json:"skipped"`
	Databases []Database `json:"databases"`
}

type Store struct {
	o     Options
	mu    sync.Mutex
	busy  map[string]bool
	open  chan struct{}
	store sync.Mutex
}

func New(o Options) *Store {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.Audit == nil {
		o.Audit = func(context.Context, string, string, string) {}
	}
	def := func(v *int64, d int64) {
		if *v <= 0 {
			*v = d
		}
	}
	defInt := func(v *int, d int) {
		if *v <= 0 {
			*v = d
		}
	}
	defInt(&o.MaxEntries, DefaultMaxEntries)
	defInt(&o.MaxDatabases, DefaultMaxDatabases)
	defInt(&o.MaxCopies, DefaultMaxCopies)
	defInt(&o.MaxOpen, DefaultMaxOpen)
	def(&o.MaxFileBytes, DefaultMaxFileBytes)
	def(&o.MaxPackageBytes, DefaultMaxPackageBytes)
	def(&o.MaxStreamBytes, DefaultMaxStreamBytes)
	def(&o.MaxStoreBytes, DefaultMaxStoreBytes)
	return &Store{o: o, busy: map[string]bool{}, open: make(chan struct{}, o.MaxOpen)}
}

func ValidDevice(id string) bool {
	if len(id) < 2 || len(id) > 32 || id[0] < 'a' || id[0] > 'z' {
		return false
	}
	for i := range len(id) {
		c := id[i]
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') {
			return false
		}
	}
	return true
}

func check(device, pkg string) error {
	if !ValidDevice(device) || !deviceapi.ValidPackage(pkg) {
		return ErrInvalid
	}
	return nil
}

func (s *Store) dir(device, pkg string) string { return filepath.Join(s.o.Dir, device, pkg) }

func (s *Store) Manifest(device, pkg string) (Manifest, error) {
	if err := check(device, pkg); err != nil {
		return Manifest{}, err
	}
	return s.readManifest(s.dir(device, pkg))
}

func (s *Store) readManifest(dir string) (Manifest, error) {
	f, err := os.Open(filepath.Join(dir, manifestName))
	if errors.Is(err, fs.ErrNotExist) {
		return Manifest{}, ErrNotFound
	}
	if err != nil {
		return Manifest{}, ErrFailed
	}
	defer f.Close()
	var m Manifest
	if json.NewDecoder(io.LimitReader(f, maxManifestBytes)).Decode(&m) != nil || check(m.Device, m.Package) != nil {
		return Manifest{}, ErrFailed
	}
	if m.Databases == nil {
		m.Databases = []Database{}
	}
	return m, nil
}

func (s *Store) Copies(device string) ([]Manifest, error) {
	if !ValidDevice(device) {
		return nil, ErrInvalid
	}
	entries, err := os.ReadDir(filepath.Join(s.o.Dir, device))
	if errors.Is(err, fs.ErrNotExist) {
		return []Manifest{}, nil
	}
	if err != nil {
		return nil, ErrFailed
	}
	out := []Manifest{}
	for _, e := range entries {
		if !e.IsDir() || !deviceapi.ValidPackage(e.Name()) {
			continue
		}
		m, err := s.readManifest(filepath.Join(s.o.Dir, device, e.Name()))
		if err != nil || m.Device != device || m.Package != e.Name() {
			continue
		}
		out = append(out, m)
		if len(out) >= s.o.MaxCopies {
			break
		}
	}
	slices.SortFunc(out, func(a, b Manifest) int { return strings.Compare(a.Package, b.Package) })
	return out, nil
}

func (s *Store) usage(skip string) int64 {
	var total int64
	devs, _ := os.ReadDir(s.o.Dir)
	for _, d := range devs {
		if !d.IsDir() || !ValidDevice(d.Name()) {
			continue
		}
		pkgs, _ := os.ReadDir(filepath.Join(s.o.Dir, d.Name()))
		for _, p := range pkgs {
			dir := filepath.Join(s.o.Dir, d.Name(), p.Name())
			if dir == skip || !p.IsDir() {
				continue
			}
			if m, err := s.readManifest(dir); err == nil {
				total += m.Bytes
			}
		}
	}
	return total
}

func (s *Store) Forget(device string) error {
	if !ValidDevice(device) {
		return ErrInvalid
	}
	if err := os.RemoveAll(filepath.Join(s.o.Dir, device)); err != nil {
		return ErrFailed
	}
	return nil
}

func (s *Store) lock(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busy[key] {
		return false
	}
	s.busy[key] = true
	return true
}

func (s *Store) unlock(key string) {
	s.mu.Lock()
	delete(s.busy, key)
	s.mu.Unlock()
}

func (s *Store) Refresh(ctx context.Context, device, pkg string, r io.Reader) (m Manifest, err error) {
	if err := check(device, pkg); err != nil {
		return Manifest{}, err
	}
	key := device + "/" + pkg
	if !s.lock(key) {
		return Manifest{}, ErrBusy
	}
	defer s.unlock(key)
	started := s.o.Now()
	defer func() {
		if recover() != nil {
			m, err = Manifest{}, ErrFailed
		}
		ms := s.o.Now().Sub(started).Milliseconds()
		if err != nil {
			s.o.Log.Warn("appdata copy failed", "device", device, "package", pkg, "error", err, "ms", ms)
			s.o.Audit(ctx, "appdata.copy.failed", key, `{"ms":`+strconv.FormatInt(ms, 10)+`}`)
			return
		}
		s.o.Log.Info("appdata copy", "device", device, "package", pkg, "databases", len(m.Databases), "bytes", m.Bytes, "entries", m.Entries, "skipped", m.Skipped, "ms", ms)
		detail, _ := json.Marshal(map[string]int64{"databases": int64(len(m.Databases)), "bytes": m.Bytes, "entries": int64(m.Entries), "skipped": int64(m.Skipped), "ms": ms})
		s.o.Audit(ctx, "appdata.copy", key, string(detail))
	}()
	if err := os.MkdirAll(filepath.Join(s.o.Dir, device), 0o700); err != nil {
		return Manifest{}, ErrFailed
	}
	tmp, err := os.MkdirTemp(filepath.Join(s.o.Dir, device), ".copy-")
	if err != nil {
		return Manifest{}, ErrFailed
	}
	defer os.RemoveAll(tmp)
	x, err := s.extract(ctx, r, tmp)
	if err != nil {
		return Manifest{}, err
	}
	m = Manifest{Device: device, Package: pkg, CopiedAt: s.o.Now().Unix(), Entries: x.entries, Skipped: x.skipped, Databases: []Database{}}
	for _, d := range x.dbs {
		d, ok := finalize(ctx, tmp, d, s.o.MaxFileBytes)
		if !ok {
			m.Skipped++
			continue
		}
		m.Bytes += d.Size
		m.Databases = append(m.Databases, d)
	}
	if err := ctx.Err(); err != nil {
		return Manifest{}, err
	}
	b, _ := json.Marshal(m)
	if err := os.WriteFile(filepath.Join(tmp, manifestName), b, 0o600); err != nil {
		return Manifest{}, ErrFailed
	}
	final := s.dir(device, pkg)
	s.store.Lock()
	defer s.store.Unlock()
	if s.usage(final)+m.Bytes > s.o.MaxStoreBytes {
		return Manifest{}, ErrTooLarge
	}
	old := tmp + ".old"
	if err := os.Rename(final, old); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return Manifest{}, ErrFailed
	}
	if err := os.Rename(tmp, final); err != nil {
		_ = os.Rename(old, final)
		return Manifest{}, ErrFailed
	}
	_ = os.RemoveAll(old)
	return m, nil
}

func (s *Store) acquire() bool {
	select {
	case s.open <- struct{}{}:
		return true
	default:
		return false
	}
}

func (s *Store) release() { <-s.open }

func (s *Store) Open(device, pkg, path string) (*os.File, Database, error) {
	d, file, err := s.locate(device, pkg, path)
	if err != nil {
		return nil, Database{}, err
	}
	f, err := os.Open(file)
	if err != nil {
		return nil, Database{}, ErrNotFound
	}
	return f, d, nil
}

func (s *Store) locate(device, pkg, path string) (Database, string, error) {
	if !deviceapi.ValidAppDataPath(path) {
		return Database{}, "", ErrInvalid
	}
	m, err := s.Manifest(device, pkg)
	if err != nil {
		return Database{}, "", err
	}
	for _, d := range m.Databases {
		if d.Path == path && validFile(d.File) {
			return d, filepath.Join(s.dir(device, pkg), d.File), nil
		}
	}
	return Database{}, "", ErrNotFound
}

func validFile(f string) bool {
	n, ok := strings.CutSuffix(f, ".db")
	if !ok || n == "" || len(n) > 6 {
		return false
	}
	_, err := strconv.ParseUint(n, 10, 32)
	return err == nil
}
