package skills

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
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
	n, routes, pages := 0, map[string]bool{}, map[string]bool{}
	for _, f := range fns {
		if f.View != nil && f.View.Kind == scripthost.ViewPage {
			pages[f.Name] = true
		}
	}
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
		case slices.ContainsFunc(f.Needs, func(n string) bool { return strings.HasPrefix(n, MCPNeed) }):
			return bad("a view cannot call an MCP server; call it from a source and read the answer with useSource")
		case v.ID != "" && !widgets.ValidID(v.ID):
			return bad("its id takes 1-48 characters a-z, 0-9 and -")
		case v.Kind != scripthost.ViewWidget && len(v.Sizes) > 0:
			return bad("only a widget has sizes")
		case v.Kind == scripthost.ViewWidget && (len(v.Sizes) == 0 || len(sortedSet(v.Sizes)) != len(v.Sizes) || len(minus(v.Sizes, widgetdef.Sizes)) > 0):
			return bad("its sizes are some of s, m, l and w, each once")
		case v.Kind != scripthost.ViewPage && (v.Name != "" || v.Params != nil):
			return bad("only a page has a name and params")
		case v.Name != "" && !widgetdef.ValidPageName(v.Name):
			return bad("its name is 1 to 64 letters, digits, dashes and underscores")
		}
		var le *widgetdef.LinkError
		if err := widgetdef.ValidParams(v.Params); errors.As(err, &le) {
			return bad("its params: " + le.Hint)
		}
		if v.Kind == scripthost.ViewPage {
			route := routeOf(f.Name, v)
			if routes[route] || route != f.Name && pages[route] {
				return bad("another page is also named " + truncate(route, 64))
			}
			routes[route] = true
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

// Render calls an approved view of main with nothing but reading the database and answers what it returned. A page
// gets the params it is drawn with, which must be ones it declares. state is what the owner's taps made of the values the
// view reads with useState.
func (s *Service) Render(ctx context.Context, slug, name string, params map[string]string, state widgetdef.States) (json.RawMessage, error) {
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
	if len(params) > 0 {
		if g.Function.View.Kind != scripthost.ViewPage {
			return nil, fmt.Errorf("%w: only a page takes params", ErrInvalid)
		}
		l := widgetdef.Link{Module: slug, Page: g.Function.Route()}
		for _, k := range slices.Sorted(maps.Keys(params)) {
			l.Params = append(l.Params, widgetdef.Param{Key: k, Value: params[k]})
		}
		if _, err := widgetdef.ParseLink(l.String()); err != nil {
			return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
		}
		if err := widgetdef.CheckParams(g.Function.View.Params, l); err != nil {
			return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
		}
	}
	return s.drawWith(ctx, slug, g, files, nil, params, state)
}

func (s *Service) draw(ctx context.Context, slug string, g Grant, files scripthost.Files, data scripthost.Module) (json.RawMessage, error) {
	return s.drawWith(ctx, slug, g, files, data, nil, nil)
}

func (s *Service) drawWith(ctx context.Context, slug string, g Grant, files scripthost.Files, data scripthost.Module, page map[string]string, state widgetdef.States) (json.RawMessage, error) {
	if s.deps.Data == nil {
		return nil, scripthost.ErrUnavailable
	}
	owner := agentdata.Owner{Kind: "skill", ID: slug}
	if data == nil {
		data = (&skillData{st: s.deps.Data, owner: owner, granted: g.Needs}).viewModule()
	}
	params := struct {
		Config  json.RawMessage   `json:"config,omitempty"`
		Clock   *Clock            `json:"clock,omitempty"`
		Weather any               `json:"weather,omitempty"`
		Params  map[string]string `json:"params,omitempty"`
		Sources map[string]any    `json:"sources,omitempty"`
		State   widgetdef.States  `json:"state,omitempty"`
	}{Params: page, State: state, Sources: s.sourceFrame(ctx, slug, g.Skill)}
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
	out, err := s.host.Call(cachedOnly(ctx), files, "index.ts", g.Function.Name, in, false, scripthost.Env{
		Modules: map[string]scripthost.Module{"db": data}, Granted: g.Needs, Now: s.now, Limits: lim, Slug: slug,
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

func routeOf(name string, v *scripthost.ViewSpec) string {
	if v.Name != "" {
		return v.Name
	}
	return strings.TrimPrefix(name, "page_")
}

// Route is the name links open a page by: its own name, or the function's without page_.
func (f Function) Route() string {
	if f.View == nil {
		return ""
	}
	return routeOf(f.Name, f.View)
}

// Page is the page a link or the panel names, by the name of its function or the one links use.
func (sk Skill) Page(name string) (Function, bool) {
	var byRoute *Function
	for i, f := range sk.Functions {
		if f.View == nil || f.View.Kind != scripthost.ViewPage {
			continue
		}
		if f.Name == name {
			return f, true
		}
		if byRoute == nil && f.Route() == name {
			byRoute = &sk.Functions[i]
		}
	}
	if byRoute == nil {
		return Function{}, false
	}
	return *byRoute, true
}

// ErrNoPage is a link to a page the skill does not declare, or with params it does not take.
var ErrNoPage = errors.New("skills: no such page")

// PageLink finds the page a link opens and checks its params against the ones the page declares.
func (sk Skill) PageLink(l widgetdef.Link) (Function, error) {
	f, ok := sk.Page(l.Page)
	if !ok || sk.Slug != l.Module {
		return Function{}, fmt.Errorf("%w: %s has no page %s", ErrNoPage, l.Module, l.Page)
	}
	if err := widgetdef.CheckParams(f.View.Params, l); err != nil {
		return Function{}, fmt.Errorf("%w: %w", ErrNoPage, err)
	}
	return f, nil
}

// TapNeeds is what the function a tap on a widget runs requires that the tap cannot give: words, a picture or a
// choice the owner makes first, which belong on a page or in a button's fields.
func TapNeeds(f Function, t widgetdef.Tap) []string {
	var s struct {
		Required []string `json:"required"`
	}
	if len(f.Params) == 0 || json.Unmarshal(f.Params, &s) != nil {
		return nil
	}
	return slices.DeleteFunc(s.Required, func(k string) bool { return slices.Contains(t.Gives(), k) })
}

// TapAdvice tells an agent what to do about a tap whose function needs what the tap cannot give.
func TapAdvice(fn string, needs []string) string {
	return fmt.Sprintf("%s needs %s, which a tap on the widget cannot give; link the tap to a page that asks for it (open:page:<skill>/<page>), or give the button fields", fn, strings.Join(needs, ", "))
}
