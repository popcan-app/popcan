package skills

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/agentdata"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/widgetdef"
	"github.com/popcan-app/popcan/internal/widgets"
)

const (
	MaxViews          = widgets.MaxPerOwner
	ViewTimeout       = 5 * time.Second
	maxViewCalls      = 200
	maxViewBytes      = 512 << 10
	maxDatabases      = 4
	maxDatabaseBytes  = 256 << 10
	maxDatabaseTables = 50
	// ViewConfig is the kv key of the settings a view gets over its defaults.
	ViewConfig = "config"

	maxSignalMinutes = 24 * 60
	maxConfig        = 4 << 10
	maxConfigKeys    = 24
)

var sqlName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,62}$`)

var columnTypes = []string{"text", "int", "real", "bool", "json"}

func viewNeed(kind string) string {
	if kind == scripthost.ViewWallet {
		return "wallet"
	}
	return "widgets"
}

func checkSignals(v *scripthost.ViewSpec) string {
	if v.Clock < 0 || v.Clock > maxSignalMinutes || v.TTL < 0 || v.TTL > maxSignalMinutes {
		return "its clock and ttl are 1 minute to 1 day"
	}
	if len(v.Config) == 0 || string(v.Config) == "null" {
		return ""
	}
	var c map[string]json.RawMessage
	if json.Unmarshal(v.Config, &c) != nil || len(c) > maxConfigKeys || len(v.Config) > maxConfig {
		return fmt.Sprintf("its config is an object of at most %d settings and %d KiB", maxConfigKeys, maxConfig>>10)
	}
	return ""
}

func checkViews(fns []scripthost.FnSpec) error {
	n := 0
	for _, f := range fns {
		v := f.View
		if v == nil {
			continue
		}
		bad := func(why string) error {
			return fmt.Errorf("%w: view %s: %s", ErrInvalid, truncate(f.Name, 64), why)
		}
		if n++; n > MaxViews {
			return fmt.Errorf("%w: more than %d views", ErrInvalid, MaxViews)
		}
		switch {
		case !slices.Contains([]string{scripthost.ViewWidget, scripthost.ViewWallet, scripthost.ViewPage}, v.Kind):
			return bad("its kind is unknown")
		case f.Mutates || len(f.Risk) > 0 || len(f.Params) > 0 && string(f.Params) != "null":
			return bad("a view takes no parameters and changes nothing")
		case !slices.Contains(f.Needs, "db") || !slices.Contains(f.Needs, viewNeed(v.Kind)):
			return bad("its needs are not those of a view")
		case v.ID != "" && !widgets.ValidID(v.ID):
			return bad("its id takes 1-48 characters a-z, 0-9 and -")
		case v.Kind != scripthost.ViewWidget && len(v.Sizes) > 0:
			return bad("only a widget has sizes")
		case v.Kind == scripthost.ViewWidget && (len(v.Sizes) == 0 || len(sortedSet(v.Sizes)) != len(v.Sizes) || len(minus(v.Sizes, widgetdef.Sizes)) > 0):
			return bad("its sizes are some of s, m, l and w, each once")
		}
		if why := checkSignals(v); why != "" {
			return bad(why)
		}
	}
	return nil
}

func checkDatabases(dbs []scripthost.Database) error {
	if len(dbs) > maxDatabases {
		return fmt.Errorf("%w: %d databases, at most %d", ErrInvalid, len(dbs), maxDatabases)
	}
	seen, size := map[string]bool{}, 0
	for _, d := range dbs {
		if !agentdata.ValidFile(d.File) {
			return fmt.Errorf("%w: %w", ErrInvalid, agentdata.FileError(d.File))
		}
		if seen[d.File] || d.File == "kv" {
			return fmt.Errorf("%w: database %s is defined twice or is Popcan's own", ErrInvalid, d.File)
		}
		seen[d.File] = true
		if err := agentdata.CheckMigrations(d.Migrations); err != nil {
			return fmt.Errorf("%w: database %s: %w", ErrInvalid, d.File, err)
		}
		for _, m := range d.Migrations {
			size += len(m)
		}
		if len(d.Tables) > maxDatabaseTables {
			return fmt.Errorf("%w: database %s names more than %d tables", ErrInvalid, d.File, maxDatabaseTables)
		}
		for name, cols := range d.Tables {
			if !sqlName.MatchString(name) || len(cols) == 0 || len(cols) > 100 {
				return fmt.Errorf("%w: database %s has a bad table %s", ErrInvalid, d.File, truncate(name, 64))
			}
			for c, kind := range cols {
				if !slices.Contains(columnTypes, kind) {
					return fmt.Errorf("%w: column %s of table %s has type %s; use %s", ErrInvalid, truncate(c, 64), name, truncate(kind, 64), strings.Join(columnTypes, ", "))
				}
				if !sqlName.MatchString(c) {
					return fmt.Errorf("%w: table %s of database %s has a bad column %s", ErrInvalid, name, d.File, truncate(c, 64))
				}
			}
		}
	}
	if size > maxDatabaseBytes {
		return fmt.Errorf("%w: the migrations take %d bytes, at most %d", ErrInvalid, size, maxDatabaseBytes)
	}
	return nil
}

// OnCode is called when the code of a skill on main or an approval of it changed.
func (s *Service) OnCode(f func(slug string)) { s.onCode.Store(&f) }

func (s *Service) codeMoved(slug string) {
	if f := s.onCode.Load(); f != nil {
		(*f)(slug)
	}
}

// CallerView is Popcan drawing a view. It has no rights of its own: the view runs when the owner approved it.
const CallerView = "view"

// Render calls an approved view of main with nothing but reading the database and answers what it returned.
func (s *Service) Render(ctx context.Context, slug, name string) (json.RawMessage, error) {
	g, err := s.Authorize(ctx, Caller{Kind: CallerView}, slug, name)
	if err != nil {
		return nil, err
	}
	if g.Function.View == nil {
		return nil, fmt.Errorf("%w: %s is not a view", ErrInvalid, name)
	}
	files, tree, err := s.repo.Code(slug, "")
	if err != nil {
		return nil, err
	}
	if tree != g.Skill.TreeHash {
		return nil, errUnread
	}
	return s.draw(ctx, slug, g, files, nil)
}

func (s *Service) draw(ctx context.Context, slug string, g Grant, files scripthost.Files, data scripthost.Module) (json.RawMessage, error) {
	if s.deps.Data == nil {
		return nil, scripthost.ErrUnavailable
	}
	owner := agentdata.Owner{Kind: "skill", ID: slug}
	if data == nil {
		data = (&skillData{st: s.deps.Data, owner: owner, granted: g.Needs}).viewModule()
	}
	params := struct {
		Config  json.RawMessage `json:"config,omitempty"`
		Clock   *Clock          `json:"clock,omitempty"`
		Weather any             `json:"weather,omitempty"`
	}{}
	if v := g.Function.View; v != nil {
		if v.Clock > 0 {
			params.Clock = ClockAt(s.now().In(s.location(ctx)))
		}
		if v.Weather {
			params.Weather = json.RawMessage("null")
			if f := s.weather.Load(); f != nil {
				if now := (*f)(ctx); now != nil {
					params.Weather = now
				}
			}
		}
	}
	if e, err := s.deps.Data.KVGet(ctx, owner, ViewConfig); err == nil {
		params.Config = e.Value
	}
	in, err := json.Marshal(params)
	if err != nil {
		return nil, ErrStorage
	}
	lim := s.limits
	lim.Timeout, lim.MaxHostCalls, lim.MaxValueBytes = ViewTimeout, maxViewCalls, maxViewBytes
	out, err := s.host.Call(ctx, files, "index.ts", g.Function.Name, in, false, scripthost.Env{
		Modules: map[string]scripthost.Module{"db": data}, Granted: g.Needs, Now: s.now, Limits: lim,
	})
	if err != nil {
		return nil, err
	}
	if s.deps.Hide != nil {
		out = s.deps.Hide(out)
		if v := g.Function.View; v != nil && v.Kind == scripthost.ViewPage {
			out = hideEscaped(out, s.deps.Hide)
		}
	}
	return out, nil
}

// tryView draws a view for a dry run, with the time and the weather as they are. A draft whose migrations are not on the live file sees them on a copy.
func (s *Service) tryView(ctx context.Context, slug string, g Grant, files scripthost.Files) (json.RawMessage, error) {
	if files == nil {
		var err error
		if files, _, err = s.repo.Code(slug, ""); err != nil {
			return nil, err
		}
	}
	if s.deps.Data == nil {
		return nil, scripthost.ErrUnavailable
	}
	d := &skillData{st: s.deps.Data, owner: agentdata.Owner{Kind: "skill", ID: slug}, granted: g.Needs, trial: true}
	defer d.close()
	m := d.viewModule()
	for _, want := range g.Skill.Meta.Databases {
		if err := d.migrate(ctx, want.File, want.Migrations); err != nil {
			return nil, toolErr(err)
		}
	}
	m["query"] = scripthost.Func{Need: "db", Call: func(ctx context.Context, a []any) (any, error) {
		return readOnly(ctx, d.store(optStr(a, 0)), d.owner, a)
	}}
	return s.draw(ctx, slug, g, files, m)
}

// WaitsOwner says whether the owner still has to approve the version of a view that is on main.
func (f Function) WaitsOwner() bool { return f.Status != StatusApproved }

// WidgetID is the id a view gives its widget, or one made of the skill and the name of the view.
func WidgetID(slug string, f Function) string {
	if f.View != nil && f.View.ID != "" {
		return f.View.ID
	}
	name := f.Name
	var b strings.Builder
	for i, r := range slug + "-" + name {
		switch {
		case r >= 'A' && r <= 'Z':
			if i > 0 {
				b.WriteByte('-')
			}
			b.WriteRune(r - 'A' + 'a')
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	if widgets.ValidID(out) {
		return out
	}
	sum := sha256.Sum256([]byte(slug + "#" + name))
	return strings.Trim(out[:min(len(out), 39)], "-") + "-" + hex.EncodeToString(sum[:4])
}

func errIsView(name string) error {
	return fmt.Errorf("%w: %s is a view: Popcan calls it when the skill's data or code changed; skills_dryrun shows what it answers", ErrInvalid, name)
}
