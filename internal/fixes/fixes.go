// Package fixes repairs what apps leave out of the accessibility tree: the owner's own fixes per app (rename, hide,
// group, set a role, bind a voice command), labels a vision model guesses for unnamed controls, and elements it
// recognises on a screen that has no tree at all (DECISIONS 188).
package fixes

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/popcan-app/popcan/internal/ai"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/mirror"
	"github.com/popcan-app/popcan/internal/models"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	Rename  = "rename"
	Hide    = "hide"
	SetRole = "role"
	Group   = "group"
	Command = "command"

	MaxPerApp   = 200
	MaxFixes    = 5000
	MaxKey      = 300
	MaxName     = 200
	MaxPhrase   = 60
	MaxGroup    = 50
	BundleKind  = "popcan.a11y-fixes"
	BundleV     = 1
	caller      = "a11y"
	idPrefix    = "fix_"
	maxBundle   = 1 << 20
	maxGuesses  = 20000
	pruneGuess  = 1000
	maxListRows = MaxFixes
)

var (
	ErrInvalid  = errors.New("fixes: that fix cannot be kept")
	ErrNotFound = errors.New("fixes: no such fix")
	ErrFull     = errors.New("fixes: too many fixes for this app or in all")
	ErrStorage  = errors.New("fixes: storage failure")
	ErrUnset    = errors.New("fixes: no model is set for this kind of work")
	ErrCloud    = errors.New("fixes: the model is not on this server or the home network, and screen contents may not leave it")
	ErrSecure   = errors.New("fixes: the app protects this screen, so nothing can read it")
	ErrFailed   = errors.New("fixes: the model failed")
	ErrNothing  = errors.New("fixes: the model found nothing on this screen")
)

// Gesture is a touch a voice command makes, in fractions of the screen.
type Gesture struct {
	Kind string  `json:"kind" enum:"tap,longPress,swipe"`
	X    float64 `json:"x" minimum:"0" maximum:"1"`
	Y    float64 `json:"y" minimum:"0" maximum:"1"`
	X2   float64 `json:"x2,omitempty" minimum:"0" maximum:"1"`
	Y2   float64 `json:"y2,omitempty" minimum:"0" maximum:"1"`
}

// Fix is one of the owner's repairs of an app's screens. Elements are named by their key in the mirror.
type Fix struct {
	ID        string   `json:"id"`
	Package   string   `json:"package"`
	Kind      string   `json:"kind" enum:"rename,hide,role,group,command"`
	Target    string   `json:"target,omitempty" doc:"The element's key: rename, hide, role, and the element a command activates"`
	Targets   []string `json:"targets,omitempty" doc:"The elements a group holds"`
	Name      string   `json:"name,omitempty" doc:"The new name, or the group's"`
	Role      string   `json:"role,omitempty"`
	Phrase    string   `json:"phrase,omitempty" doc:"What the owner says for a command"`
	Gesture   *Gesture `json:"gesture,omitempty" doc:"The touch of a command that has no element"`
	CreatedAt int64    `json:"createdAt"`
}

// body is what a row keeps in its value.
type body struct {
	Targets []string `json:"targets,omitempty"`
	Name    string   `json:"name,omitempty"`
	Role    string   `json:"role,omitempty"`
	Phrase  string   `json:"phrase,omitempty"`
	Gesture *Gesture `json:"gesture,omitempty"`
	Target  string   `json:"target,omitempty"`
}

// Settings is the part of the settings store fixes read.
type Settings interface {
	Get(ctx context.Context, key string) string
}

// Roles is the part of the router of models fixes show.
type Roles interface {
	Roles(ctx context.Context) ([]models.ModelRole, error)
}

type Deps struct {
	Store    *store.Store
	AI       ai.Service
	Roles    Roles
	Settings Settings
	Now      func() time.Time
	Log      *slog.Logger
}

type Service struct {
	d Deps

	mu       sync.Mutex
	inflight map[string]bool
	cache    map[string][]Fix
	busy     chan struct{}
}

func New(d Deps) *Service {
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.Log == nil {
		d.Log = slog.New(slog.DiscardHandler)
	}
	return &Service{d: d, inflight: map[string]bool{}, cache: map[string][]Fix{}, busy: make(chan struct{}, 1)}
}

func validKey(k string) bool {
	return k != "" && len(k) <= MaxKey && textcap.Valid(k, MaxKey) && textcap.Line(k, MaxKey) == k
}

// Phrase folds what the owner says into the form commands are matched in: lower case letters, digits and single spaces.
func Phrase(s string) string {
	var b strings.Builder
	space := false
	for _, r := range strings.ToLower(s) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '\'':
			if space && b.Len() > 0 {
				b.WriteByte(' ')
			}
			space = false
			b.WriteRune(r)
		default:
			space = true
		}
	}
	return b.String()
}

func unit(v float64) bool { return !math.IsNaN(v) && v >= 0 && v <= 1 }

// Check cleans a fix and says whether it can be kept.
func Check(f Fix) (Fix, error) {
	if !deviceapi.ValidPackage(f.Package) {
		return Fix{}, ErrInvalid
	}
	out := Fix{Package: f.Package, Kind: f.Kind}
	name := textcap.Line(f.Name, MaxName)
	switch f.Kind {
	case Rename:
		if !validKey(f.Target) || name == "" {
			return Fix{}, ErrInvalid
		}
		out.Target, out.Name = f.Target, name
	case Hide:
		if !validKey(f.Target) {
			return Fix{}, ErrInvalid
		}
		out.Target = f.Target
	case SetRole:
		if !validKey(f.Target) || !slices.Contains(mirror.Roles, f.Role) {
			return Fix{}, ErrInvalid
		}
		out.Target, out.Role = f.Target, f.Role
	case Group:
		if name == "" || len(f.Targets) < 2 || len(f.Targets) > MaxGroup {
			return Fix{}, ErrInvalid
		}
		for _, k := range f.Targets {
			if !validKey(k) || slices.Contains(out.Targets, k) {
				return Fix{}, ErrInvalid
			}
			out.Targets = append(out.Targets, k)
		}
		out.Name = name
	case Command:
		p := Phrase(f.Phrase)
		if p == "" || len(p) > MaxPhrase || strings.Count(p, " ") > 5 {
			return Fix{}, ErrInvalid
		}
		out.Phrase = p
		switch {
		case f.Target != "" && f.Gesture == nil:
			if !validKey(f.Target) {
				return Fix{}, ErrInvalid
			}
			out.Target = f.Target
		case f.Target == "" && f.Gesture != nil:
			g := *f.Gesture
			if !slices.Contains([]string{"tap", "longPress", "swipe"}, g.Kind) || !unit(g.X) || !unit(g.Y) || !unit(g.X2) || !unit(g.Y2) {
				return Fix{}, ErrInvalid
			}
			if g.Kind != "swipe" {
				g.X2, g.Y2 = 0, 0
			} else if g.X == g.X2 && g.Y == g.Y2 {
				return Fix{}, ErrInvalid
			}
			out.Gesture = &g
		default:
			return Fix{}, ErrInvalid
		}
	default:
		return Fix{}, ErrInvalid
	}
	return out, nil
}

// identity is what a newer fix of the same kind replaces.
func identity(f Fix) string {
	switch f.Kind {
	case Group:
		return strings.Join(f.Targets, "\n")
	case Command:
		return f.Phrase
	}
	return f.Target
}

func fromRow(r db.A11yFix) (Fix, bool) {
	var b body
	if json.Unmarshal([]byte(r.Value), &b) != nil {
		return Fix{}, false
	}
	f := Fix{ID: r.ID, Package: r.Package, Kind: r.Kind, Target: b.Target, Targets: b.Targets, Name: b.Name, Role: b.Role, Phrase: b.Phrase, Gesture: b.Gesture, CreatedAt: r.CreatedAt}
	if r.Kind != Group && r.Kind != Command {
		f.Target = r.Target
	}
	c, err := Check(f)
	if err != nil {
		return Fix{}, false
	}
	c.ID, c.CreatedAt = f.ID, f.CreatedAt
	return c, true
}

// Add keeps a fix; one of the same kind for the same element, group or phrase is replaced.
func (s *Service) Add(ctx context.Context, f Fix) (Fix, error) {
	c, err := Check(f)
	if err != nil {
		return Fix{}, err
	}
	b, err := json.Marshal(body{Targets: c.Targets, Name: c.Name, Role: c.Role, Phrase: c.Phrase, Gesture: c.Gesture, Target: c.Target})
	if err != nil {
		return Fix{}, ErrInvalid
	}
	c.ID, c.CreatedAt = ids.New(idPrefix), s.d.Now().Unix()
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.cache, c.Package)
	err = s.tx(ctx, func(q *db.Queries) error {
		if err := q.A11yFixReplace(ctx, db.A11yFixReplaceParams{Package: c.Package, Kind: c.Kind, Target: identity(c)}); err != nil {
			return err
		}
		n, err := q.A11yFixCountOf(ctx, c.Package)
		if err != nil {
			return err
		}
		all, err := q.A11yFixCount(ctx)
		if err != nil {
			return err
		}
		if n >= MaxPerApp || all >= MaxFixes {
			return ErrFull
		}
		return q.A11yFixInsert(ctx, db.A11yFixInsertParams{ID: c.ID, Package: c.Package, Kind: c.Kind, Target: identity(c), Value: string(b), CreatedAt: c.CreatedAt})
	})
	switch {
	case errors.Is(err, ErrFull):
		return Fix{}, err
	case err != nil:
		return Fix{}, ErrStorage
	}
	return c, nil
}

func (s *Service) tx(ctx context.Context, f func(q *db.Queries) error) error {
	return s.d.Store.Tx(ctx, f)
}

// Of lists the fixes of one app, oldest first.
func (s *Service) Of(ctx context.Context, pkg string) ([]Fix, error) {
	s.mu.Lock()
	if c, ok := s.cache[pkg]; ok {
		s.mu.Unlock()
		return c, nil
	}
	s.mu.Unlock()
	rows, err := s.d.Store.Q.A11yFixesOf(ctx, pkg)
	if err != nil {
		return nil, ErrStorage
	}
	out := []Fix{}
	for _, r := range rows {
		if f, ok := fromRow(r); ok {
			out = append(out, f)
		}
	}
	s.mu.Lock()
	s.cache[pkg] = out
	s.mu.Unlock()
	return out, nil
}

// All lists every fix, by app.
func (s *Service) All(ctx context.Context) ([]Fix, error) {
	rows, err := s.d.Store.Q.A11yFixesAll(ctx, maxListRows)
	if err != nil {
		return nil, ErrStorage
	}
	out := []Fix{}
	for _, r := range rows {
		if f, ok := fromRow(r); ok {
			out = append(out, f)
		}
	}
	return out, nil
}

func (s *Service) Delete(ctx context.Context, id string) error {
	if !ids.Valid(id, idPrefix) {
		return ErrNotFound
	}
	n, err := s.d.Store.Q.A11yFixDelete(ctx, id)
	s.forget()
	switch {
	case err != nil:
		return ErrStorage
	case n == 0:
		return ErrNotFound
	}
	return nil
}

// DeleteApp drops every fix of one app.
func (s *Service) DeleteApp(ctx context.Context, pkg string) error {
	if !deviceapi.ValidPackage(pkg) {
		return ErrInvalid
	}
	_, err := s.d.Store.Q.A11yFixDeleteApp(ctx, pkg)
	s.forget()
	if err != nil {
		return ErrStorage
	}
	return nil
}

func (s *Service) forget() {
	s.mu.Lock()
	clear(s.cache)
	s.mu.Unlock()
}

// Bundle is the fixes of one app as a file another owner can import.
type Bundle struct {
	Format  string `json:"format" enum:"popcan.a11y-fixes"`
	Version int    `json:"version" minimum:"1" maximum:"1"`
	Package string `json:"package"`
	Fixes   []Fix  `json:"fixes" maxItems:"200"`
}

func (s *Service) Export(ctx context.Context, pkg string) (Bundle, error) {
	if !deviceapi.ValidPackage(pkg) {
		return Bundle{}, ErrInvalid
	}
	fs, err := s.Of(ctx, pkg)
	if err != nil {
		return Bundle{}, err
	}
	out := Bundle{Format: BundleKind, Version: BundleV, Package: pkg, Fixes: []Fix{}}
	for _, f := range fs {
		f.ID, f.CreatedAt = "", 0
		out.Fixes = append(out.Fixes, f)
	}
	return out, nil
}

// Import adds the fixes of a bundle to its app: each is checked as if the owner made it here, and none of them can
// do more than the owner's own fixes can.
func (s *Service) Import(ctx context.Context, b Bundle) (int, error) {
	if b.Format != BundleKind || b.Version != BundleV || !deviceapi.ValidPackage(b.Package) || len(b.Fixes) > MaxPerApp {
		return 0, ErrInvalid
	}
	var checked []Fix
	for _, f := range b.Fixes {
		f.Package = b.Package
		c, err := Check(f)
		if err != nil {
			return 0, err
		}
		checked = append(checked, c)
	}
	n := 0
	for _, f := range checked {
		if _, err := s.Add(ctx, f); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// consent lets screen contents reach a model on this server or the home network, and others only with a11y.cloud.
func (s *Service) consent(ctx context.Context, local bool) bool {
	return local || s.d.Settings.Get(ctx, "a11y.cloud") == "true"
}

// Caller is how the accessibility features reach models: Popcan's own calls, with a11y.cloud as the owner's word.
func (s *Service) Caller() ai.Caller { return ai.Caller{Popcan: caller, Consent: s.consent} }

func mapErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return err
	case errors.Is(err, ai.ErrUnset), errors.Is(err, ai.ErrExternal), errors.Is(err, ai.ErrKey):
		return ErrUnset
	case errors.Is(err, ai.ErrConsent):
		return ErrCloud
	}
	return ErrFailed
}

// Side is how the accessibility features can use one model role now.
type Side struct {
	Ready      bool   `json:"ready"`
	Problem    string `json:"problem,omitempty" enum:"unset,external,key,cloud" doc:"Why the role cannot be used now: unset, external (an agent CLI), key, or cloud (not local while a11y.cloud is off)"`
	Connection string `json:"connection,omitempty"`
	Model      string `json:"model,omitempty"`
	Address    string `json:"address,omitempty" doc:"The host that gets the screen contents"`
	Local      bool   `json:"local"`
}

type Status struct {
	Fast   Side `json:"fast" doc:"Voice requests the commands do not cover"`
	Vision Side `json:"vision" doc:"Guessed labels and recognised screens"`
	Cloud  bool `json:"cloud" doc:"a11y.cloud: screen contents and spoken requests may go to models outside this server and the home network"`
}

func (s *Service) side(ctx context.Context, roles []models.ModelRole, role ai.Role) Side {
	i := slices.IndexFunc(roles, func(r models.ModelRole) bool { return r.Role == role })
	if i < 0 {
		return Side{Problem: "unset"}
	}
	r := roles[i]
	out := Side{Connection: r.ConnectionName, Model: r.UsedModel, Address: r.Address, Local: r.Local}
	switch {
	case r.Problem == "unset" || r.Problem == "external" || r.Problem == "key":
		out.Problem = r.Problem
	case !s.consent(ctx, r.Local):
		out.Problem = "cloud"
	default:
		out.Ready = true
	}
	return out
}

func (s *Service) Status(ctx context.Context) (Status, error) {
	if s.d.Roles == nil {
		return Status{Fast: Side{Problem: "unset"}, Vision: Side{Problem: "unset"}}, nil
	}
	roles, err := s.d.Roles.Roles(ctx)
	if err != nil {
		return Status{}, ErrStorage
	}
	return Status{Fast: s.side(ctx, roles, ai.Fast), Vision: s.side(ctx, roles, ai.Vision), Cloud: s.d.Settings.Get(ctx, "a11y.cloud") == "true"}, nil
}

// ForgetGuesses drops every guessed label, so the model is asked again.
func (s *Service) ForgetGuesses(ctx context.Context) error {
	if err := s.d.Store.Q.A11yGuessForget(ctx); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return ErrStorage
	}
	return nil
}
