package skills

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/agentdata"
	"github.com/popcan-app/popcan/internal/ai"
	"github.com/popcan-app/popcan/internal/bookings"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/workspace"
)

const (
	// pageRoot starts the reference of a published page's function, public/<name>#<function>. No skill can have such a name.
	pageRoot = "public/"

	// VisitorTimeout is how long one call of a visitor may run, whatever its function asks for.
	VisitorTimeout = 20 * time.Second
	// MaxVisitorResult is the largest answer a visitor gets.
	MaxVisitorResult = 64 << 10
	// VisitorTokens is what the visitors of one page may use of the owner's models in a day (UTC).
	VisitorTokens = 200_000
	// VisitorNotices is how many notices a page may leave the owner in a day (UTC). Later ones are dropped and the call goes on.
	VisitorNotices = 20
)

// visitorNeeds are the needs a page for visitors may have. None of them reads what is the owner's: letters, texts, the phone, what
// is in the calendar or the databases of skills.
var visitorNeeds = []string{"ai", "calendar.book", "calendar.free", "db", "image", "kv", "mail.send", "net", "notify", "sms.send"}

// Program is the server half of a page as the owner published it.
type Program struct {
	Version   string
	Source    string
	Functions []scripthost.FnSpec
	Hosts     []string
	// Bookings are the options of bookings() in the published version, by the names of their consts.
	Bookings map[string]json.RawMessage
}

// stands says whether a booking with these options may go into the calendar without the owner's yes.
func (p Program) stands(o bookings.Options) bool {
	for _, raw := range p.Bookings {
		if seen, err := bookings.ParseOptions(raw); err == nil && reflect.DeepEqual(seen, o) {
			return true
		}
	}
	return false
}

// pageCalendar asks the owner about each booking whose options the published version does not name, whatever the code of the page says.
type pageCalendar struct {
	Calendar
	p Program
}

func (c pageCalendar) Book(ctx context.Context, owner string, o bookings.Options, in bookings.Input) (bookings.Result, error) {
	if !c.p.stands(o) {
		o.Confirm = nil
	}
	return c.Calendar.Book(ctx, owner, o, in)
}

// Rights are what each function of the page may do.
func (p Program) Rights() map[string]FunctionRights {
	out := make(map[string]FunctionRights, len(p.Functions))
	for _, f := range p.Functions {
		out[f.Name] = PageRights(f, p.Hosts)
	}
	return out
}

// PageRights are what a server function of a page may do. Hosts count only for one that may use the network.
func PageRights(f scripthost.FnSpec, hosts []string) FunctionRights {
	if !slices.Contains(f.Needs, "net") {
		hosts = nil
	}
	return FunctionRights{Needs: sortedSet(f.Needs), Hosts: sortedSet(hosts), Risk: sortedSet(f.Risk), Mutates: f.Mutates}
}

// Visitors run the functions of published pages: Engine is apart from the one of the owner's skills, and Program answers
// ErrNotFound for a page that is not published.
type Visitors struct {
	Engine  scripthost.Engine
	Program func(ctx context.Context, page string) (Program, error)
}

type visitors struct {
	mu  sync.Mutex
	set Visitors
	day int64
	// tokens counts by page what its visitors used of the models today.
	tokens  map[string]int64
	notices map[string]int
}

// SetVisitors lets callers of the kind CallerVisitor in. Without it none of their calls runs.
func (s *Service) SetVisitors(v Visitors) {
	s.visitors.mu.Lock()
	defer s.visitors.mu.Unlock()
	s.visitors.set = v
}

// PageRef names a server function of a published page.
func PageRef(page, fn string) string { return pageRoot + page + "#" + fn }

// CallRef is ParseRef for one kind of caller: visitors call functions of published pages only, everybody else those of skills.
func CallRef(kind, ref string) (slug, fn string, err error) {
	if kind != CallerVisitor {
		return ParseRef(ref)
	}
	slug, fn, ok := strings.Cut(ref, "#")
	if page, is := strings.CutPrefix(slug, pageRoot); !ok || !is || !workspace.ValidSlug(page) || !validFnName(fn) {
		return "", "", fmt.Errorf("%w: a visitor calls published pages only", ErrDenied)
	}
	return slug, fn, nil
}

// NotForVisitors says why a page may not have a function, or nothing.
func NotForVisitors(f scripthost.FnSpec) string {
	if f.View != nil || f.Source != nil || f.Action != nil || f.Tool {
		return "is no server function; use server() for what visitors call"
	}
	for _, n := range f.Needs {
		if !slices.Contains(visitorNeeds, n) {
			return "needs " + n + ", which no page for visitors may have"
		}
	}
	for _, r := range f.Risk {
		if r != riskSends {
			return "has the risk " + r + ", which asks the owner each time; a visitor's call cannot wait for that"
		}
	}
	return ""
}

func (s *Service) visitorGrant(ctx context.Context, c Caller, slug, name string) (Grant, Program, scripthost.Engine, error) {
	refuse := func(err error) (Grant, Program, scripthost.Engine, error) { return Grant{}, Program{}, nil, err }
	page, ok := strings.CutPrefix(slug, pageRoot)
	if !ok || !c.listed(slug, name) {
		return refuse(ErrDenied)
	}
	s.visitors.mu.Lock()
	set := s.visitors.set
	s.visitors.mu.Unlock()
	if set.Engine == nil || set.Program == nil {
		return refuse(scripthost.ErrUnavailable)
	}
	p, err := set.Program(ctx, page)
	if err != nil {
		return refuse(err)
	}
	i := slices.IndexFunc(p.Functions, func(f scripthost.FnSpec) bool { return f.Name == name })
	if i < 0 {
		return refuse(ErrNotFound)
	}
	f := p.Functions[i]
	if why := NotForVisitors(f); why != "" {
		return refuse(fmt.Errorf("%w: %s", ErrDenied, why))
	}
	now := PageRights(f, p.Hosts)
	g := Grant{Function: Function{FnSpec: f, Status: StatusApproved}, Skill: Skill{Slug: slug, TreeHash: p.Version}, Needs: now.Needs, Hosts: now.Hosts}
	return g, p, set.Engine, c.accepts(slug, g)
}

// callVisitor runs a function of a published page. It has no checkpoints, no snapshots, no trace and nothing that waits for
// the owner or hands over to an agent, and gets only the modules named here.
func (s *Service) callVisitor(ctx context.Context, c Caller, slug, name string, params json.RawMessage, h Hooks) (json.RawMessage, error) {
	g, p, engine, err := s.visitorGrant(ctx, c, slug, name)
	if err != nil {
		return nil, err
	}
	if len(params) == 0 {
		params = json.RawMessage("{}")
	}
	if err := scripthost.Validate(g.Function.Params, params, MaxVisitorResult); err != nil {
		return nil, err
	}
	lim := s.limits
	lim.Timeout = VisitorTimeout
	if own := time.Duration(g.Function.Timeout) * time.Millisecond; own > 0 {
		lim.Timeout = min(own, VisitorTimeout)
	}
	page := strings.TrimPrefix(slug, pageRoot)
	owner := agentdata.Owner{Kind: agentdata.KindPage, ID: page}
	comm := s.commModules(slug)
	mods := map[string]scripthost.Module{
		"http":   httpModule(s.httpClient(g.Hosts), nil, nil, nil),
		"image":  imageModule(),
		"mail":   {"send": comm["mail"]["send"]},
		"sms":    {"send": comm["sms"]["send"]},
		"notify": notifyModule(s.visitorNotify(page), owner.String()),
		"ai":     s.visitorAI(page, slug).module(),
	}
	cal := s.deps.Calendar
	if cal != nil {
		cal = pageCalendar{Calendar: cal, p: p}
	}
	calendar := calendarModule(cal, owner.String())
	mods["calendar"] = scripthost.Module{"free": calendar["free"], "book": calendar["book"]}
	if s.deps.Data != nil {
		maps.Copy(mods, dataModules(s.deps.Data, owner, g.Needs))
		data, sd := dbModule(s.deps.Data, owner, g.Needs)
		defer sd.close()
		mods["db"] = data
		onlyMarkedWrite(mods, s.deps.Data, owner, g.Function.Mutates)
	}
	env := scripthost.Env{Modules: nameCalls(mods, false), Granted: g.Needs, Now: s.now, Limits: lim, Log: h.Log, Slug: page}
	out, err := engine.Call(withRun(ctx, c, g.Function.Risk, "", 0), scripthost.Files{workspace.Entry: p.Source}, workspace.Entry, name, params, g.Function.Mutates, env)
	if err != nil {
		return nil, err
	}
	if len(out) > MaxVisitorResult {
		return nil, fmt.Errorf("%w: a visitor gets at most %d KiB", scripthost.ErrTooLarge, MaxVisitorResult>>10)
	}
	return out, checkReturns(g.Function.Returns, out)
}

var visitorWrites = map[string][]string{"kv": {"set", "delete"}, "db": {"exec", "batch"}}

// onlyMarkedWrite keeps a page's function that is not marked mutates from writing, since the owner accepts the marks.
// The migrations of the page still run with whichever function comes first.
func onlyMarkedWrite(mods map[string]scripthost.Module, st *agentdata.Store, owner agentdata.Owner, mutates bool) {
	for module, names := range visitorWrites {
		for _, name := range names {
			f := mods[module][name]
			f.Mutates = true
			mods[module][name] = f
		}
	}
	if !mutates {
		mods["db"]["query"] = scripthost.Func{Need: "db", Call: func(ctx context.Context, a []any) (any, error) { return readOnly(ctx, st, owner, a) }}
	}
}

// today is asked with v.mu held.
func (v *visitors) today(now time.Time) {
	if day := now.Unix() / (24 * 60 * 60); v.tokens == nil || day != v.day {
		v.day, v.tokens, v.notices = day, map[string]int64{}, map[string]int{}
	}
}

func (s *Service) visitorNotify(page string) func(ctx context.Context, owner, title, body string) error {
	if s.deps.Notify == nil {
		return nil
	}
	return func(ctx context.Context, owner, title, body string) error {
		v := &s.visitors
		v.mu.Lock()
		v.today(s.now())
		v.notices[page]++
		full := v.notices[page] > VisitorNotices
		v.mu.Unlock()
		if full {
			return nil
		}
		return s.deps.Notify(ctx, owner, title, body)
	}
}

var errVisitorTokens = errors.New("the visitors of this page used up what they may ask the models today")

func (s *Service) visitorAI(page, slug string) *aiRun {
	return &aiRun{svc: s.deps.AI, caller: ai.Caller{Skill: slug}, owner: slug, share: func(n int64) error {
		v := &s.visitors
		v.mu.Lock()
		defer v.mu.Unlock()
		v.today(s.now())
		if n == 0 && v.tokens[page] >= VisitorTokens {
			return fmt.Errorf("%w: %w", scripthost.ErrTooLarge, errVisitorTokens)
		}
		v.tokens[page] += n
		return nil
	}}
}

var (
	serverImport = regexp.MustCompile(`import \{ server as `)
	pageHandle   = regexp.MustCompile(`(?:const|let|var)\s+([A-Za-z_$][\w$]*)\s*=\s*(bookings|defineDatabase)\s*\(`)
	// tableCalls are the calls on a handle of a database and whether they write.
	tableCalls = map[string]bool{"insert": true, "upsert": true, "update": true, "delete": true, "run": true, "get": false, "find": false, "count": false}
)

// analyzed puts the handles of a page's server half into the words the analysis of skills knows, line for line.
func analyzed(source string) string {
	out := serverImport.ReplaceAllString(source, "import { fn as ")
	for _, m := range pageHandle.FindAllStringSubmatch(source, -1) {
		module, between := "calendar", ""
		if m[2] == "defineDatabase" {
			module, between = "db", `(?:tables\s*\.\s*[\w$]+\s*\.\s*)?`
		}
		call := regexp.MustCompile(`(^|[^\w$.])` + regexp.QuoteMeta(m[1]) + `\s*\.\s*` + between + `(\w+)\s*\(`)
		out = call.ReplaceAllString(out, "${1}"+module+".${2}(")
	}
	return out
}

// AnalyzePage is the analysis a skill gets before it lands, for the server half of a page.
func (s *Service) AnalyzePage(ctx context.Context, source string, meta Meta, fns []scripthost.FnSpec) ([]scripthost.Problem, error) {
	spec := s.lintSpec(meta, fns)
	for module, names := range visitorWrites {
		for _, name := range names {
			f := spec.Modules[module][name]
			f.Mutates = true
			spec.Modules[module][name] = f
		}
	}
	for name, writes := range tableCalls {
		spec.Modules["db"][name] = scripthost.LintHost{Need: "db", Mutates: writes}
	}
	return s.host.Analyze(ctx, scripthost.Files{workspace.Entry: analyzed(source)}, spec)
}
