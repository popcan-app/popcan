package settings

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/store/db"
)

var (
	ErrUnknown = errors.New("settings: unknown key")
	ErrInvalid = errors.New("settings: invalid value")
)

type Kind string

const (
	String Kind = "string"
	Bool   Kind = "bool"
	Int    Kind = "int"
	Enum   Kind = "enum"
	Zone   Kind = "timezone"
)

type Def struct {
	Key     string             `json:"key"`
	Kind    Kind               `json:"kind"`
	Default string             `json:"default"`
	Group   string             `json:"group"`
	Options []string           `json:"options,omitempty"`
	Min     int                `json:"min,omitempty"`
	Max     int                `json:"max,omitempty"`
	Secret  bool               `json:"secret,omitempty"`
	Owner   bool               `json:"owner,omitempty"`
	Check   func(string) error `json:"-"`
	// Fresh says which new values need the owner to have signed in recently.
	Fresh func(value string) bool `json:"-"`
}

func (d Def) Validate(v string) error {
	switch d.Kind {
	case Bool:
		if v != "true" && v != "false" {
			return ErrInvalid
		}
	case Int:
		n, err := strconv.Atoi(v)
		if err != nil || (d.Max != 0 && (n < d.Min || n > d.Max)) {
			return ErrInvalid
		}
	case Enum:
		if !slices.Contains(d.Options, v) {
			return ErrInvalid
		}
	case String:
		if len(v) > 4096 || strings.ContainsRune(v, 0) {
			return ErrInvalid
		}
		if d.Check != nil && d.Check(v) != nil {
			return ErrInvalid
		}
	case Zone:
		if v == "" {
			return nil
		}
		if len(v) > 64 || strings.HasPrefix(v, "/") || strings.Contains(v, "..") {
			return ErrInvalid
		}
		if _, err := time.LoadLocation(v); err != nil || v == "Local" {
			return ErrInvalid
		}
	}
	return nil
}

type Store struct {
	q    *db.Queries
	now  func() time.Time
	defs map[string]Def

	mu    sync.RWMutex
	cache map[string]string
	subs  []func(key, value string)
	rule  func(ctx context.Context, key, value string) error
}

func New(q *db.Queries, now func() time.Time, defs []Def) *Store {
	m := make(map[string]Def, len(defs))
	for _, d := range defs {
		m[d.Key] = d
	}
	return &Store{q: q, now: now, defs: m, cache: map[string]string{}}
}

func (s *Store) Defs() []Def {
	out := make([]Def, 0, len(s.defs))
	for _, d := range s.defs {
		out = append(out, d)
	}
	slices.SortFunc(out, func(a, b Def) int { return strings.Compare(a.Key, b.Key) })
	return out
}

func (s *Store) Get(ctx context.Context, key string) string {
	d, ok := s.defs[key]
	if !ok {
		return ""
	}
	s.mu.RLock()
	v, ok := s.cache[key]
	s.mu.RUnlock()
	if ok {
		return v
	}
	v, err := s.q.GetSetting(ctx, key)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		v = d.Default
	case err != nil:
		return d.Default
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if cur, ok := s.cache[key]; ok {
		return cur
	}
	s.cache[key] = v
	return v
}

// Changed says when each setting that was ever set got its value.
func (s *Store) Changed(ctx context.Context) map[string]int64 {
	rows, _ := s.q.SettingTimes(ctx)
	out := make(map[string]int64, len(rows))
	for _, r := range rows {
		out[r.Key] = r.UpdatedAt
	}
	return out
}

func (s *Store) Bool(ctx context.Context, key string) bool { return s.Get(ctx, key) == "true" }

func (s *Store) Int(ctx context.Context, key string) int {
	n, _ := strconv.Atoi(s.Get(ctx, key))
	return n
}

func (s *Store) JSON(ctx context.Context, key string, v any) error {
	return json.Unmarshal([]byte(s.Get(ctx, key)), v)
}

func (s *Store) Set(ctx context.Context, key, value string) error {
	d, ok := s.defs[key]
	if !ok {
		return ErrUnknown
	}
	if err := d.Validate(value); err != nil {
		return err
	}
	if s.rule != nil {
		if err := s.rule(ctx, key, value); err != nil {
			return err
		}
	}
	if err := s.q.PutSetting(ctx, db.PutSettingParams{Key: key, Value: value, UpdatedAt: s.now().Unix()}); err != nil {
		return err
	}
	s.mu.Lock()
	s.cache[key] = value
	subs := slices.Clone(s.subs)
	s.mu.Unlock()
	for _, f := range subs {
		f(key, value)
	}
	return nil
}

// Restrict sets what refuses a valid value because of the other settings or of who asks. It is called before the first Set.
func (s *Store) Restrict(rule func(ctx context.Context, key, value string) error) { s.rule = rule }

func (s *Store) Reset(ctx context.Context, key string) error {
	d, ok := s.defs[key]
	if !ok {
		return ErrUnknown
	}
	if err := s.q.DeleteSetting(ctx, key); err != nil {
		return err
	}
	s.mu.Lock()
	s.cache[key] = d.Default
	subs := slices.Clone(s.subs)
	s.mu.Unlock()
	for _, f := range subs {
		f(key, d.Default)
	}
	return nil
}

func (s *Store) Location(ctx context.Context) *time.Location {
	if v := s.Get(ctx, "server.timeZone"); v != "" {
		if loc, err := time.LoadLocation(v); err == nil {
			return loc
		}
	}
	return time.Local
}

func (s *Store) Subscribe(f func(key, value string)) {
	s.mu.Lock()
	s.subs = append(s.subs, f)
	s.mu.Unlock()
}

func (s *Store) Forget() {
	s.mu.Lock()
	defer s.mu.Unlock()
	clear(s.cache)
}

func (s *Store) SecretKeys() []string {
	var out []string
	for _, d := range s.Defs() {
		if d.Secret {
			out = append(out, d.Key)
		}
	}
	return out
}
