package skills

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/net/publicsuffix"

	"github.com/popcan-app/popcan/internal/traffic"

	"github.com/popcan-app/popcan/internal/agentdata"
	"github.com/popcan-app/popcan/internal/agentpolicy"
	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/fetch"
	"github.com/popcan-app/popcan/internal/ai"
	"github.com/popcan-app/popcan/internal/assets"
	"github.com/popcan-app/popcan/internal/declare"
	"github.com/popcan-app/popcan/internal/mcpclient"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/typecheck"
	"github.com/popcan-app/popcan/internal/skillfiles"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/takes"
	"github.com/popcan-app/popcan/internal/wallet"
	"github.com/popcan-app/popcan/internal/widgets"
	"github.com/popcan-app/popcan/internal/workspace"
)

var (
	ErrInvalid     = errors.New("skills: invalid skill")
	ErrNotFound    = errors.New("skills: not found")
	ErrStorage     = errors.New("skills: storage failure")
	ErrNotApproved = errors.New("skills: function not approved by the owner")
	ErrUnconfirmed = errors.New("skills: this function pays and the owner has not confirmed it")
	ErrDenied      = errors.New("skills: caller may not use this function")
	ErrChanged     = errors.New("skills: the skill changed since it was shown")
	ErrPublished   = errors.New("skills: this takes a page offline that was published after it was put to you, so nothing changed; the Inbox says more")
	ErrTapeDropped = errors.New("skills: the work's trace is full (8 MiB), so the run's tape was not kept")
)

var errUnread = fmt.Errorf("%w: the skill's new code is not read yet; scripts are starting, try again in a minute", scripthost.ErrUnavailable)

const (
	StatusApproved = "approved"
	StatusPending  = "pending"
)

var Needs = []string{"devices", "devices.control", "devices.shell", "web", "net", "image", "db", "kv", "artifacts", "widgets", "notify", "storage", "files.read", "files.write", "keyboard", "camera", "mail", "mail.send", "sms", "sms.send", "calls", "notifications", "codes", "traffic", "wallet.read", "wallet", "calendar.read", "calendar.free", "calendar.book", "ai"}

var stashSlug = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

func ValidNeed(n string) bool {
	if pkg, ok := strings.CutPrefix(n, "apps:"); ok {
		return pkg == "*" || agenttools.ValidPackage(pkg)
	}
	if pkg, ok := strings.CutPrefix(n, "appdata:"); ok {
		return agenttools.ValidPackage(pkg)
	}
	if slug, ok := strings.CutPrefix(n, "stash.otp:"); ok {
		return stashSlug.MatchString(slug)
	}
	if slug, ok := strings.CutPrefix(n, DBReadNeed); ok {
		return ValidSlug(slug)
	}
	if server, ok := strings.CutPrefix(n, MCPNeed); ok {
		return mcpclient.ValidServerName(server)
	}
	return slices.Contains(Needs, n)
}

type Meta struct {
	Name        string            `json:"name"`
	App         string            `json:"app,omitempty"`
	Version     string            `json:"version,omitempty"`
	Description string            `json:"description,omitempty"`
	Hosts       []string          `json:"hosts"`
	Needs       []string          `json:"needs"`
	Repair      string            `json:"repair,omitempty" enum:",off,ask,auto" doc:"What happens when a run of a task, widget or Wallet action breaks: the agent repairs it (auto, the default), the owner is asked first, or nothing"`
	Apps        []string          `json:"apps,omitempty" doc:"Other apps the skill moves to (withApp, switchTo, open); every run holds them with the skill's app"`
	Uses        []string          `json:"uses,omitempty" doc:"Device resources the code uses (clipboard, keyboard), found when it is saved; every run holds them"`
	Declared    *declare.Declared `json:"declared,omitempty" doc:"What stash.ts, network.ts, media.ts, backup.ts and tasks.ts declare; in force once approved"`
	Service     *ServiceMeta      `json:"service,omitempty" doc:"Set when the skill is a service that programs call over MCP"`
	// Databases are what defineDatabase declares, found when the skill is read.
	Databases []scripthost.Database `json:"-"`
	// Settings are what defineSettings names in settings.ts.
	Settings []scripthost.Setting `json:"-"`
}

type Function struct {
	scripthost.FnSpec
	Status        string   `json:"status" enum:"approved,pending"`
	ApprovedNeeds []string `json:"approvedNeeds"`
	NewNeeds      []string `json:"newNeeds"`
	NewHosts      []string `json:"newHosts"`
	ApprovedAt    int64    `json:"approvedAt,omitempty"`
}

type TestRun struct {
	TreeHash string                   `json:"treeHash"`
	Results  []scripthost.TestOutcome `json:"results"`
	Error    string                   `json:"error,omitempty"`
	RanAt    int64                    `json:"ranAt"`
	// Remarks are WalletRemarks of what the tests left in their databases, for the agent alone.
	Remarks []string `json:"-"`
}

type Skill struct {
	Slug      string     `json:"slug"`
	TreeHash  string     `json:"treeHash"`
	Commit    string     `json:"commit"`
	Meta      Meta       `json:"meta"`
	Functions []Function `json:"functions"`
	Tests     *TestRun   `json:"tests,omitempty"`
	UpdatedAt int64      `json:"updatedAt"`
	App       string     `json:"app,omitempty" doc:"The app the skill is bound to and named after"`
	Paused    string     `json:"paused,omitempty" doc:"Why the pack the skill came with is paused; only the owner can run its functions then"`
	State     string     `json:"state" enum:"active,paused,held" doc:"paused while the app is not installed on the phone, held while it came back with another signing key"`
	Installed bool       `json:"installed" doc:"Whether the skill's app is installed on the phone"`
	Kind      string     `json:"kind" enum:"app,browser,workflow,widget,service" doc:"What the skill is for: an app, a site in the browser, a widget module in widgets/, a service in services/ that programs call over MCP, or neither"`
	Editing   *Editing   `json:"editing,omitempty" doc:"Who is editing the skill now; its scheduled tasks are skipped meanwhile"`
}

type Caller struct {
	Kind string
	ID   string
	// Draft keeps the drafts of one chat apart from the caller's others.
	Draft string
	Allow func(need string) bool
	// Unattended runs have no person at the other end.
	Unattended bool
	// List holds every function a caller from outside (Outside) may run, by ref, with the rights accepted for it. For
	// such a caller a missing list is an empty one; the others have no list.
	List map[string]FunctionRights
}

func (c Caller) owner() bool { return c.Kind == "owner" }

// mayBrowse says whether the caller may send requests with the owner's sign-in in the phone's browser.
func (c Caller) mayBrowse() bool { return c.owner() || c.Allow == nil || c.Allow("devices.control") }

// covers says whether the caller holds every need and host of the code itself, so running or applying it gives the caller nothing new.
// Reading another skill's database or calling an MCP server is never covered: only the owner opens them.
func (c Caller) covers(meta Meta, fns []scripthost.FnSpec) bool {
	if c.owner() {
		return true
	}
	if c.Allow == nil || len(meta.Hosts) > 0 && !c.Allow("net") {
		return false
	}
	for _, f := range fns {
		if slices.Contains(f.Needs, "net") && slices.Contains(f.Needs, "web") && !c.mayBrowse() {
			return false
		}
		for _, n := range f.Needs {
			if !c.Allow(n) || strings.HasPrefix(n, DBReadNeed) || strings.HasPrefix(n, MCPNeed) {
				return false
			}
		}
	}
	for _, n := range meta.Needs {
		if !c.Allow(n) {
			return false
		}
	}
	return true
}

type Deps struct {
	Devices    agenttools.Devices
	WebContent agenttools.WebContent
	// Files are those of the phone's shared storage.
	Files      agenttools.Files
	AppData    agenttools.AppData
	HTTPPolicy func(ctx context.Context) fetch.Policy
	// Fetch answers the HTTP requests of runs in place of the network, after the same check of scheme and hosts; tests give it fixtures.
	Fetch   func(ctx context.Context, req fetch.Request) (fetch.Response, error)
	Data    *agentdata.Store
	Widgets *widgets.Service
	Assets  *assets.Service
	Wallet  *wallet.Service
	// Calendar answers what is on the owner's calendar, what is free, and claims times.
	Calendar Calendar
	// AI makes the calls of the ai module; the keys stay behind it.
	AI     ai.Service
	Notify func(ctx context.Context, owner, title, body string) error
	Mail   Mail
	SMS    SMS
	Calls  Calls
	Codes  Codes
	// Arrivals lets a run wait for a message or a notification. Without it such waits are not available.
	Arrivals Arrivals
	// Readable says whether the owner's settings still let skills read the event a hook starts a run on. Nil means yes.
	Readable func(ctx context.Context, kind, id, app string) bool
	SignIns  SignIns
	// Keys puts the owner's keys into the requests of approved code.
	Keys Keys
	// NetworkReady waits for the network a skill declared and says why a run cannot start, or nothing.
	NetworkReady func(ctx context.Context, ns []declare.DeclaredNetwork) (why string)
	// SlotFilled says whether a Stash slot already holds an entry, for a skill that is new to it.
	SlotFilled func(ctx context.Context, key string) bool
	// Storage keeps the files of skills outside git.
	Storage *skillfiles.Store
	// Asks reaches the owner, who agrees before a function pays, sends or deletes when their answers say so. Without it nothing is asked, as in tests.
	Asks  Asks
	Rules Rules
	// Hide is applied to what a run leaves behind: its artifacts and its tape.
	Hide func([]byte) []byte
	// AppNow says which version of an app is on the phone and in which language it runs, for a take. Without it takes name no app.
	AppNow  func(ctx context.Context, pkg string) (takes.App, error)
	Traffic *traffic.Ring
	Replay  Replayer
	// BrowserUnread says that the browser's own traffic is not read, because the owner chose nothing for it.
	BrowserUnread func(ctx context.Context) bool
	Traces        Traces
	ScreenText    func(ctx context.Context) bool
	// May refuses a need the owner's answers about agents close, and every call while agents are paused. own marks a run the
	// owner started themselves.
	May func(ctx context.Context, own bool, need string) error
	// Deletes is the owner's answer about deleting; without it the owner is asked.
	Deletes func(ctx context.Context) agentpolicy.Level
	// ReviewDrafts makes every draft that widens a skill or weakens its checks wait for the owner, even one within the agent's own rights.
	ReviewDrafts func(ctx context.Context) bool
	// AutoPays says whether payments go ahead without the owner. While they do not, a draft may not take the mark off a payment by itself.
	AutoPays func(ctx context.Context) bool
	// Packages gives widget modules the packages they pin; without it a module that pins any cannot be read.
	Packages Packages
	// AppFacts is what the server already knows of the app a skill works with, for the skill's AGENTS.md. It must not ask the phone.
	AppFacts func(ctx context.Context, slug, pkg string) AppFacts
	// Scratch is where tests and fixtures keep their databases and files while they run, the system's temporary folder when empty.
	Scratch string
}

// AppFacts holds names only, already cleaned: they stand in a file agents take as Popcan's word.
type AppFacts struct {
	Version string
	// Undecrypted hosts keep their traffic closed to Popcan, and Databases could be read lately.
	Undecrypted, Databases []string
}

func (s *Service) scratch(pattern string) (string, error) {
	if s.deps.Scratch != "" {
		if err := os.MkdirAll(s.deps.Scratch, 0o700); err != nil {
			return "", err
		}
	}
	return os.MkdirTemp(s.deps.Scratch, pattern)
}

type Service struct {
	mu         sync.RWMutex
	repo       *Repo
	q          *db.Queries
	host       scripthost.Engine
	deps       Deps
	now        func() time.Time
	limits     scripthost.Limits
	arts       ArtifactStore
	remote     *Remote
	lives      lives
	notices    Notices
	types      typecheck.Checker
	onState    []func(context.Context, StateChange)
	onDeclared []func(context.Context)
	onTasks    func(context.Context, Landed)
	hooks      []DeleteHook
	leases     *workspace.Leases
	relist     func(ctx context.Context)
	onCode     atomic.Pointer[func(slug string)]
	origin     atomic.Pointer[func(ctx context.Context, slug string) (PackOrigin, bool)]
	weather    atomic.Pointer[func(ctx context.Context) any]
	zone       atomic.Pointer[func(ctx context.Context) *time.Location]
	reach      atomic.Pointer[func(host string, ok bool)]
	titles     sync.Map
	sources    atomic.Pointer[Sources]
	mcp        atomic.Pointer[MCP]
	serverApps atomic.Pointer[ServerApps]
	drawLane   atomic.Pointer[DrawLane]
	visitors   visitors
	programs   struct {
		mu    sync.Mutex
		sync  sync.Mutex
		kinds map[workspace.ProgramKind]ProgramKind
	}
}

func New(repo *Repo, q *db.Queries, host scripthost.Engine, deps Deps, now func() time.Time) *Service {
	return &Service{repo: repo, q: q, host: engine{Engine: host, pkgs: deps.Packages}, deps: deps, now: now, limits: scripthost.DefaultLimits(), arts: SQLArtifacts(q), leases: workspace.NewLeases(now)}
}

func (s *Service) Repo() *Repo { return s.repo }

func parseMeta(raw json.RawMessage, hint func(string) string) (Meta, error) {
	var m Meta
	if len(raw) > 16<<10 || json.Unmarshal(raw, &m) != nil {
		return Meta{}, fmt.Errorf("%w: meta", ErrInvalid)
	}
	if len(m.Name) > 80 || len(m.App) > 255 || len(m.Version) > 40 || len(m.Description) > 500 || len(m.Hosts) > 32 || len(m.Needs) > 32 {
		return Meta{}, fmt.Errorf("%w: meta", ErrInvalid)
	}
	if m.App != "" && !agenttools.ValidPackage(m.App) {
		return Meta{}, fmt.Errorf("%w: meta.app", ErrInvalid)
	}
	for _, h := range m.Hosts {
		if !fetch.HostAllowed(fetch.Policy{Allow: []string{"*"}}, strings.TrimPrefix(h, "*.")) || strings.Contains(h, "*") && !strings.HasPrefix(h, "*.") {
			return Meta{}, fmt.Errorf("%w: meta.hosts", ErrInvalid)
		}
		if WideHost(h) {
			return Meta{}, fmt.Errorf("%w: meta.hosts has %s, which lets in the pages of anybody; name the hosts of the app or service", ErrInvalid, truncate(h, 64))
		}
	}
	for _, n := range m.Needs {
		if !ValidNeed(n) {
			return Meta{}, fmt.Errorf("%w: meta.needs has %s, which is not a capability; %s", ErrInvalid, truncate(n, 64), hint(n))
		}
	}
	if !slices.Contains([]string{"", "off", "ask", "auto"}, m.Repair) {
		return Meta{}, fmt.Errorf("%w: meta", ErrInvalid)
	}
	if len(m.Apps) > 15 {
		return Meta{}, fmt.Errorf("%w: meta.apps", ErrInvalid)
	}
	for _, a := range m.Apps {
		if !agenttools.ValidPackage(a) {
			return Meta{}, fmt.Errorf("%w: meta.apps", ErrInvalid)
		}
	}
	m.Apps = slices.DeleteFunc(sortedSet(m.Apps), func(a string) bool { return a == m.App })
	m.Uses, m.Declared = nil, nil
	m.Hosts = sortedSet(m.Hosts)
	m.Needs = sortedSet(m.Needs)
	return m, nil
}

// WideHost says whether a pattern stands on a suffix anybody can get a name under, like *.co.uk or *.github.io.
func WideHost(host string) bool {
	rest, ok := strings.CutPrefix(host, "*")
	if !ok {
		return false
	}
	rest = strings.TrimPrefix(rest, ".")
	suffix, _ := publicsuffix.PublicSuffix(rest)
	return rest == "" || suffix == rest
}

func sortedSet(in []string) []string {
	out := slices.Clone(in)
	if out == nil {
		out = []string{}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func validFnName(n string) bool {
	if n == "" || len(n) > 64 || n == "meta" {
		return false
	}
	for i, c := range n {
		letter := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_'
		digit := i > 0 && c >= '0' && c <= '9'
		if !letter && !digit {
			return false
		}
	}
	return true
}

func (s *Service) describe(ctx context.Context, files scripthost.Files) (Meta, []scripthost.FnSpec, error) {
	d, err := s.host.Describe(ctx, files, "index.ts", scripthost.Env{Modules: s.stubModules(), Limits: scripthost.Limits{Timeout: 10 * time.Second}})
	if err != nil {
		return Meta{}, nil, err
	}
	meta, err := parseMeta(d.Meta, func(n string) string { return needHint(n, s.allModules()) })
	if err != nil {
		return Meta{}, nil, err
	}
	if len(d.Functions) > 100 {
		return Meta{}, nil, fmt.Errorf("%w: too many functions", ErrInvalid)
	}
	if err := checkViews(d.Functions); err != nil {
		return Meta{}, nil, err
	}
	if err := checkWork(meta, d.Functions); err != nil {
		return Meta{}, nil, err
	}
	if err := checkService(files, meta, d.Functions); err != nil {
		return Meta{}, nil, err
	}
	if err := checkDatabases(d.Databases); err != nil {
		return Meta{}, nil, err
	}
	meta.Databases, meta.Settings = d.Databases, d.Settings
	var badNeeds []string
	for _, f := range d.Functions {
		if !validFnName(f.Name) || len(f.Why) > 500 || len(f.Needs) > 32 || len(f.Risk) > 8 {
			return Meta{}, nil, fmt.Errorf("%w: function %s", ErrInvalid, truncate(f.Name, 64))
		}
		for _, n := range f.Needs {
			if !ValidNeed(n) {
				if len(badNeeds) < 8 {
					badNeeds = append(badNeeds, fmt.Sprintf("function %s needs %s, which is not a capability; %s", f.Name, truncate(n, 64), needHint(n, s.allModules())))
				}
				continue
			}
			if len(meta.Needs) > 0 && !slices.Contains(meta.Needs, n) {
				return Meta{}, nil, fmt.Errorf("%w: function %s needs %s, which the skill's meta.needs does not list", ErrInvalid, f.Name, truncate(n, 64))
			}
		}
		for _, r := range f.Risk {
			if !slices.Contains([]string{"pays", "sends", "deletes", "signsIn"}, r) {
				return Meta{}, nil, fmt.Errorf("%w: function %s risk", ErrInvalid, f.Name)
			}
		}
		for _, sc := range []json.RawMessage{f.Params, f.Returns} {
			if _, err := scripthost.ParseSchema(sc); err != nil {
				return Meta{}, nil, fmt.Errorf("%w: function %s schema", ErrInvalid, f.Name)
			}
		}
	}
	if len(badNeeds) > 0 {
		return Meta{}, nil, fmt.Errorf("%w: %s", ErrInvalid, strings.Join(badNeeds, "; and "))
	}
	if meta.Declared, err = s.declared(ctx, files, meta); err != nil {
		return Meta{}, nil, err
	}
	if err := checkHooks(meta, d.Functions); err != nil {
		return Meta{}, nil, err
	}
	if err := checkSettings(meta, d.Functions); err != nil {
		return Meta{}, nil, err
	}
	return meta, d.Functions, s.lintApps(ctx, files, &meta, d.Functions)
}

func needHint(n string, mods map[string]scripthost.Module) string {
	needs := moduleNeeds(mods)
	mod, _, _ := strings.Cut(n, ".")
	if ns, ok := needs[mod]; ok {
		return fmt.Sprintf("%s.* functions need %s", mod, strings.Join(ns, " or "))
	}
	if mod != n && ValidNeed(mod) {
		return fmt.Sprintf("use %q: needs are capabilities, not functions", mod)
	}
	var other []string
	for _, m := range slices.Sorted(maps.Keys(needs)) {
		named := func(n string) bool { return n == `"`+m+`"` || strings.HasPrefix(n, `"`+m+`.`) }
		if ns := needs[m]; m != "hooks" && !slices.ContainsFunc(ns, named) {
			other = append(other, fmt.Sprintf("%s.* needs %s", m, strings.Join(ns, " or ")))
		}
	}
	return fmt.Sprintf("use %s, apps:<package>, appdata:<package>, stash.otp:<slug>, db:read:<skill> or mcp:<server>; other modules: %s", strings.Join(Needs, ", "), strings.Join(other, ", "))
}

func moduleNeeds(mods map[string]scripthost.Module) map[string][]string {
	out := map[string][]string{}
	for name, m := range mods {
		var ns []string
		for _, f := range m {
			if f.Need == "" {
				continue
			}
			n := f.Need
			if strings.HasSuffix(n, ":") {
				n += "<package>"
			}
			ns = append(ns, `"`+n+`"`)
		}
		if len(ns) > 0 {
			slices.Sort(ns)
			out[name] = slices.Compact(ns)
		}
	}
	return out
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

func (s *Service) Check(ctx context.Context, files scripthost.Files) (Meta, []scripthost.FnSpec, error) {
	if err := CheckFiles(files); err != nil {
		return Meta{}, nil, err
	}
	return s.describe(ctx, files)
}

func (s *Service) History(_ context.Context, slug string, limit int) ([]Commit, error) {
	return s.repo.History(slug, limit)
}

func (s *Service) FilesAt(_ context.Context, slug, rev string) (scripthost.Files, string, error) {
	return s.repo.Files(slug, rev)
}

func (s *Service) Diff(_ context.Context, slug, rev string) ([]FileDiff, error) {
	return s.repo.Diff(slug, rev)
}

func (s *Service) Save(ctx context.Context, slug string, files scripthost.Files, msg, author string) (Skill, error) {
	if !ValidSlug(slug) {
		return Skill{}, ErrInvalid
	}
	code, err := s.repo.Compose("", files)
	if err != nil {
		return Skill{}, err
	}
	meta, fns, err := s.Check(ctx, code)
	if err != nil {
		return Skill{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if now, err := s.repo.Compose("", files); err != nil || !maps.Equal(now, code) {
		return Skill{}, ErrChanged
	}
	return s.store(ctx, slug, files, meta, fns, msg, author)
}

func (s *Service) store(ctx context.Context, slug string, files scripthost.Files, meta Meta, fns []scripthost.FnSpec, msg, author string) (Skill, error) {
	if err := s.checkBinding(ctx, slug, meta, fns); err != nil {
		return Skill{}, err
	}
	old, err := s.q.GetSkill(ctx, slug)
	if errors.Is(err, sql.ErrNoRows) {
		if err := s.purge(ctx, slug); err != nil {
			return Skill{}, err
		}
	}
	s.repo.SetApp(slug, meta.App)
	commit, err := s.repo.Save(slug, files, msg, author)
	if err != nil {
		return Skill{}, err
	}
	_, tree, err := s.repo.Files(slug, "")
	if err != nil {
		return Skill{}, err
	}
	if err := s.index(ctx, slug, tree, commit, meta, fns); err != nil {
		return Skill{}, err
	}
	if tree != old.TreeHash {
		s.outdate(ctx, nil, []string{slug})
	}
	return s.Get(ctx, slug)
}

func (s *Service) index(ctx context.Context, slug, tree, commit string, meta Meta, fns []scripthost.FnSpec) error {
	mb, _ := json.Marshal(meta)
	dbs, err := json.Marshal(meta.Databases)
	if err != nil || meta.Databases == nil {
		dbs = []byte("[]")
	}
	set, err := json.Marshal(meta.Settings)
	if err != nil || meta.Settings == nil {
		set = []byte("[]")
	}
	if err := s.q.PutSkill(ctx, db.PutSkillParams{Slug: slug, TreeHash: tree, CommitHash: commit, Meta: string(mb), UpdatedAt: s.now().Unix(), Databases: string(dbs), Settings: string(set)}); err != nil {
		return ErrStorage
	}
	if err := s.q.DeleteSkillFunctions(ctx, slug); err != nil {
		return ErrStorage
	}
	for _, f := range fns {
		b, _ := json.Marshal(f)
		if err := s.q.InsertSkillFunction(ctx, db.InsertSkillFunctionParams{Slug: slug, Name: f.Name, Spec: string(b)}); err != nil {
			return ErrStorage
		}
	}
	if err := s.sweepSettings(ctx, slug, meta, fns); err != nil {
		return err
	}
	if err := s.bind(ctx, slug, meta); err != nil {
		return err
	}
	s.codeMoved(slug)
	return nil
}

type changedSkill struct {
	slug, tree string
	files      scripthost.Files
}

// changed forgets the skills the repository no longer has and returns those whose code is not the one stored.
func (s *Service) changed(ctx context.Context) ([]changedSkill, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	slugs, err := s.repo.Slugs()
	if err != nil {
		return nil, err
	}
	rows, err := s.q.ListSkills(ctx)
	if err != nil {
		return nil, ErrStorage
	}
	for _, r := range rows {
		if !slices.Contains(slugs, r.Slug) {
			if err := s.purge(ctx, r.Slug); err != nil {
				return nil, err
			}
		}
	}
	var out []changedSkill
	for _, slug := range slugs {
		files, tree, err := s.repo.Code(slug, "")
		if err != nil {
			continue
		}
		if i := slices.IndexFunc(rows, func(r db.Skill) bool { return r.Slug == slug }); i < 0 || rows[i].TreeHash != tree {
			out = append(out, changedSkill{slug: slug, tree: tree, files: files})
		}
	}
	return out, nil
}

// Sync reads the skills whose code changed outside the service. A skill that cannot be read because
// scripts cannot run now keeps what is stored of it and makes Sync fail with scripthost.ErrUnavailable.
func (s *Service) Sync(ctx context.Context) error {
	list, err := s.changed(ctx)
	if err != nil {
		return err
	}
	var away error
	for _, c := range list {
		meta, fns, err := s.describe(ctx, c.files)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, scripthost.ErrUnavailable) {
			away = err
			continue
		}
		if _, apps := errors.AsType[*AppsError](err); err != nil && !apps {
			meta, fns = Meta{Name: c.slug, Hosts: []string{}, Needs: []string{}}, nil
		}
		if err := s.reindex(ctx, c, meta, fns); err != nil {
			return err
		}
	}
	return away
}

func (s *Service) reindex(ctx context.Context, c changedSkill, meta Meta, fns []scripthost.FnSpec) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, tree, err := s.repo.Files(c.slug, ""); err != nil || tree != c.tree {
		return nil
	}
	hist, _ := s.repo.History(c.slug, 1)
	commit := ""
	if len(hist) > 0 {
		commit = hist[0].Hash
	}
	return s.index(ctx, c.slug, c.tree, commit, meta, fns)
}

func (s *Service) purge(ctx context.Context, slug string) error {
	s.lives.end(slug)
	_ = s.q.DeleteSkillSnapshots(ctx, SkillSnapshots(slug, ""))
	if err := s.arts.DeleteAll(ctx, slug); err != nil {
		return err
	}
	for _, del := range []func(context.Context, string) error{s.q.DeleteSkillApprovals, s.q.DeleteSkillTests, s.q.DeleteSkill, s.q.DeleteSkillApp, s.q.SkillSettingsForget, s.goOn} {
		if err := del(ctx, slug); err != nil {
			return ErrStorage
		}
	}
	s.codeMoved(slug)
	return nil
}

func decodeList(s string) []string {
	var out []string
	if json.Unmarshal([]byte(s), &out) != nil || out == nil {
		return []string{}
	}
	return out
}

func minus(a, b []string) []string {
	out := []string{}
	for _, x := range a {
		if !slices.Contains(b, x) {
			out = append(out, x)
		}
	}
	return out
}

func (s *Service) build(ctx context.Context, row db.Skill) (Skill, error) {
	sk := Skill{Slug: row.Slug, TreeHash: row.TreeHash, Commit: row.CommitHash, UpdatedAt: row.UpdatedAt, Functions: []Function{}, State: StateActive}
	s.appState(ctx, &sk)
	sk.Kind, sk.Editing = s.kind(row.Slug), s.editing(row.Slug)
	if err := json.Unmarshal([]byte(row.Meta), &sk.Meta); err != nil {
		return Skill{}, ErrStorage
	}
	_ = json.Unmarshal([]byte(row.Databases), &sk.Meta.Databases)
	_ = json.Unmarshal([]byte(row.Settings), &sk.Meta.Settings)
	if sk.Meta.Hosts == nil {
		sk.Meta.Hosts = []string{}
	}
	if sk.Meta.Needs == nil {
		sk.Meta.Needs = []string{}
	}
	fns, err := s.q.ListSkillFunctions(ctx, row.Slug)
	if err != nil {
		return Skill{}, ErrStorage
	}
	approvals, err := s.q.ListSkillApprovals(ctx, row.Slug)
	if err != nil {
		return Skill{}, ErrStorage
	}
	for _, f := range fns {
		var spec scripthost.FnSpec
		if json.Unmarshal([]byte(f.Spec), &spec) != nil {
			continue
		}
		fn := Function{FnSpec: spec, Status: StatusPending, ApprovedNeeds: []string{}, NewNeeds: spec.Needs, NewHosts: sk.Meta.Hosts}
		if i := slices.IndexFunc(approvals, func(a db.SkillApproval) bool { return a.Name == f.Name }); i >= 0 {
			a := approvals[i]
			fn.ApprovedNeeds = decodeList(a.Needs)
			fn.NewNeeds = minus(spec.Needs, fn.ApprovedNeeds)
			fn.NewHosts = minus(sk.Meta.Hosts, decodeList(a.Hosts))
			fn.ApprovedAt = a.ApprovedAt
			if a.TreeHash == row.TreeHash {
				fn.Status = StatusApproved
			}
		}
		sk.Functions = append(sk.Functions, fn)
	}
	if t, err := s.q.GetSkillTests(ctx, row.Slug); err == nil {
		tr := &TestRun{TreeHash: t.TreeHash, Error: t.Error, RanAt: t.RanAt}
		_ = json.Unmarshal([]byte(t.Results), &tr.Results)
		if tr.Results == nil {
			tr.Results = []scripthost.TestOutcome{}
		}
		sk.Tests = tr
	}
	return sk, nil
}

func (s *Service) Get(ctx context.Context, slug string) (Skill, error) {
	row, err := s.q.GetSkill(ctx, slug)
	if errors.Is(err, sql.ErrNoRows) {
		return Skill{}, ErrNotFound
	}
	if err != nil {
		return Skill{}, ErrStorage
	}
	return s.build(ctx, row)
}

func (s *Service) List(ctx context.Context) ([]Skill, error) {
	rows, err := s.q.ListSkills(ctx)
	if err != nil {
		return nil, ErrStorage
	}
	out := make([]Skill, 0, len(rows))
	for _, r := range rows {
		sk, err := s.build(ctx, r)
		if err != nil {
			return nil, err
		}
		out = append(out, sk)
	}
	return out, nil
}

func (s *Service) shown(ctx context.Context, slug string, seen Shown) (Skill, scripthost.Files, error) {
	sk, err := s.Get(ctx, slug)
	if err != nil {
		return Skill{}, nil, err
	}
	files, tree, err := s.repo.Code(slug, "")
	if err != nil {
		return Skill{}, nil, err
	}
	approvals, err := s.q.ListSkillApprovals(ctx, slug)
	if err != nil {
		return Skill{}, nil, ErrStorage
	}
	if tree != sk.TreeHash || seen != shownOf(sk, approvals) {
		return Skill{}, nil, ErrChanged
	}
	return sk, files, nil
}

// GatesError says why the owner's approval needs the override: check errors (types and lints
// included) or failing tests and tapes.
type GatesError struct {
	Reasons []string
}

func (e *GatesError) Error() string {
	return "skills: the checks did not pass: " + strings.Join(e.Reasons, "; ")
}

func (e *GatesError) Unwrap() error { return ErrInvalid }

func (s *Service) Gates(ctx context.Context, slug string, files scripthost.Files) []string {
	var out []string
	_, _, problems, err := s.CheckProblems(ctx, files)
	if err != nil || hasErrors(problems) {
		var first []string
		for _, p := range problems {
			if p.Severity == scripthost.SeverityError && len(first) < 3 {
				first = append(first, fmt.Sprintf("%s:%d %s", p.File, p.Line, p.Message))
			}
		}
		out = append(out, "the check found errors ("+strings.Join(first, "; ")+")")
	}
	if failed := failedTests(s.TestFiles(ctx, slug, files)); len(failed) > 0 {
		out = append(out, "tests failed ("+strings.Join(failed[:min(len(failed), 3)], "; ")+")")
	}
	return out
}

// Approve approves when the gates pass (Gates); ApproveAnyway is the owner's override.
func (s *Service) Approve(ctx context.Context, slug string, names []string, seen Shown) (Skill, error) {
	if len(names) == 0 {
		return Skill{}, fmt.Errorf("%w: no functions named", ErrInvalid)
	}
	sk, files, err := s.shown(ctx, slug, seen)
	if err != nil {
		return Skill{}, err
	}
	if err := hiddenIn(files); err != nil {
		return Skill{}, err
	}
	tree := sk.TreeHash
	if reasons := s.Gates(ctx, slug, files); len(reasons) > 0 {
		return Skill{}, &GatesError{Reasons: reasons}
	}
	return s.approve(ctx, slug, names, seen, tree)
}

func (s *Service) ApproveAnyway(ctx context.Context, slug string, names []string, seen Shown) (Skill, error) {
	return s.approve(ctx, slug, names, seen, "")
}

func (s *Service) approve(ctx context.Context, slug string, names []string, seen Shown, gated string) (Skill, error) {
	defer s.declaredChanged(ctx)
	if len(names) == 0 {
		return Skill{}, fmt.Errorf("%w: no functions named", ErrInvalid)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sk, files, err := s.shown(ctx, slug, seen)
	if err != nil {
		return Skill{}, err
	}
	if gated != "" && sk.TreeHash != gated {
		return Skill{}, ErrChanged
	}
	if err := hiddenIn(files); err != nil {
		return Skill{}, err
	}
	for _, n := range names {
		i := slices.IndexFunc(sk.Functions, func(f Function) bool { return f.Name == n })
		if i < 0 {
			return Skill{}, ErrNotFound
		}
		if sk.Functions[i].Status != StatusPending {
			return Skill{}, ErrChanged
		}
	}
	hosts, _ := json.Marshal(sk.Meta.Hosts)
	list, _ := json.Marshal(names)
	if err := s.q.ApproveSkillFunctions(ctx, db.ApproveSkillFunctionsParams{Slug: slug, Names: string(list), TreeHash: sk.TreeHash, Hosts: string(hosts), ApprovedAt: s.now().Unix(), Declared: sk.Meta.declared().Encode()}); err != nil {
		return Skill{}, ErrStorage
	}
	s.codeMoved(slug)
	return s.Get(ctx, slug)
}

func (s *Service) Revoke(ctx context.Context, slug, name string) (Skill, error) {
	defer s.declaredChanged(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.q.DeleteSkillApproval(ctx, db.DeleteSkillApprovalParams{Slug: slug, Name: name}); err != nil {
		return Skill{}, ErrStorage
	}
	s.codeMoved(slug)
	return s.Get(ctx, slug)
}

// ParseRef reads a function reference. The part before # is the skill's slug or the package of its app.
func ParseRef(ref string) (slug, fn string, err error) {
	slug, fn, ok := strings.Cut(ref, "#")
	if strings.Contains(slug, ".") && workspace.ValidPackage(slug) {
		slug = AppSlug(slug)
	}
	if !ok || !ValidSlug(slug) || !validFnName(fn) {
		return "", "", fmt.Errorf("%w: ref", ErrInvalid)
	}
	return slug, fn, nil
}

type Hooks struct {
	Step  func(label string)
	Log   func(scripthost.Line)
	RunID string
	// TaskID is the task the run is of; its snapshots belong to it.
	TaskID string
	// Event names the kind and the id of the event a hook started the run on.
	Event   string
	Profile int
	Display int
	Resume  *Resume
	// ResumeOf is the run this one resumes or continues.
	ResumeOf string
	Failed   func(Failure)
	DryRun   bool
	Draft    bool
	// Scratch gives the run an empty database and storage of its own, as a replay has.
	Scratch bool
	// Confirmed is the tree hash of the skill whose payment the owner allowed for this run.
	Confirmed string
}

// CallerWidget runs what a widget names.
const CallerWidget = "widget"

// CallerPage runs what a page names.
const CallerPage = "page"

// Tapped says whether a run was started by a button of a widget or a page: the owner pressed it, the skill wrote it.
func Tapped(kind string) bool { return kind == CallerWidget || kind == CallerPage }

// Pays says whether a function is marked as one that pays, whatever else it is marked with.
func Pays(f Function) bool { return slices.Contains(f.Risk, "pays") }

type Grant struct {
	Function Function
	Skill    Skill
	Needs    []string
	Hosts    []string
}

// Authorize says whether the caller may run a function now. A view is nobody's to run: Popcan calls it by itself.
func (s *Service) Authorize(ctx context.Context, c Caller, slug, name string) (Grant, error) {
	if c.Kind == CallerVisitor {
		g, _, _, err := s.visitorGrant(ctx, c, slug, name)
		return g, err
	}
	g, err := s.authorize(ctx, c, slug, name)
	if err == nil && g.Function.View != nil && c.Kind != CallerView {
		return Grant{}, errIsView(name)
	}
	return g, err
}

func (s *Service) authorize(ctx context.Context, c Caller, slug, name string) (Grant, error) {
	if !c.listed(slug, name) {
		return Grant{}, ErrDenied
	}
	sk, err := s.Get(ctx, slug)
	if errors.Is(err, ErrNotFound) {
		if _, _, err := s.repo.Files(slug, ""); err == nil {
			return Grant{}, errUnread
		}
		return Grant{}, fmt.Errorf("%w: no skill %s on main", ErrNotFound, slug)
	}
	if err != nil {
		return Grant{}, err
	}
	i := slices.IndexFunc(sk.Functions, func(f Function) bool { return f.Name == name })
	if i < 0 {
		names := make([]string, len(sk.Functions))
		for j, f := range sk.Functions {
			names[j] = f.Name
		}
		return Grant{}, fnNotFound(slug, name, names)
	}
	fn := sk.Functions[i]
	g := Grant{Function: fn, Skill: sk}
	if c.owner() {
		g.Needs, g.Hosts = fn.Needs, sk.Meta.Hosts
		return g, nil
	}
	if err := s.packPaused(ctx, slug); err != nil {
		return Grant{}, err
	}
	if b, ok := s.binding(ctx, slug); ok {
		if err := pausedErr(slug, b); err != nil {
			return Grant{}, err
		}
	}
	if fn.Status != StatusApproved {
		return Grant{}, ErrNotApproved
	}
	a, err := s.q.GetSkillApproval(ctx, db.GetSkillApprovalParams{Slug: slug, Name: name})
	if err != nil || a.TreeHash != sk.TreeHash {
		return Grant{}, ErrNotApproved
	}
	approved := decodeList(a.Needs)
	for _, n := range fn.Needs {
		if !slices.Contains(approved, n) || (c.Allow != nil && !c.Allow(n)) {
			return Grant{}, fmt.Errorf("%w: needs %s", ErrDenied, n)
		}
	}
	g.Needs, g.Hosts = fn.Needs, decodeList(a.Hosts)
	if err := c.accepts(slug, g); err != nil {
		return Grant{}, err
	}
	return g, nil
}

func (s *Service) Call(ctx context.Context, c Caller, ref string, params json.RawMessage, h Hooks) (json.RawMessage, error) {
	slug, name, err := CallRef(c.Kind, ref)
	if err != nil {
		return nil, err
	}
	if c.Kind == CallerVisitor {
		return s.callVisitor(ctx, c, slug, name, params, h)
	}
	var (
		g     Grant
		files scripthost.Files
	)
	if Outside(c.Kind) && h.Draft {
		return nil, ErrDenied
	}
	if h.Draft {
		g, files, err = s.draftGrant(ctx, c, slug, name)
	} else {
		g, err = s.authorize(ctx, c, slug, name)
	}
	if err != nil {
		return nil, err
	}
	if err := s.mayGetEvent(ctx, g, h.Event, params); err != nil {
		return nil, err
	}
	if g.Function.View != nil {
		if !h.DryRun {
			return nil, errIsView(name)
		}
		return s.tryView(ctx, slug, g, files)
	}
	if s.deps.Asks == nil && Tapped(c.Kind) && Pays(g.Function) && h.Confirmed != g.Skill.TreeHash {
		return nil, ErrUnconfirmed
	}
	if len(params) == 0 {
		params = json.RawMessage("{}")
	}
	if err := scripthost.Validate(g.Function.Params, params, 1<<20); err != nil {
		return nil, err
	}
	if err := s.may(ctx, c.owner(), ""); err != nil {
		return nil, err
	}
	if err := s.Ready(ctx, c, ref); err != nil {
		return nil, err
	}
	if err := s.networkReady(ctx, slug); err != nil {
		return nil, err
	}
	alive := s.lives.of(slug)
	if files == nil {
		var tree string
		if files, tree, err = s.repo.Code(slug, ""); err != nil {
			return nil, err
		}
		if tree != g.Skill.TreeHash {
			return nil, errUnread
		}
	}
	lim := s.limits
	if g.Function.Timeout > 0 {
		lim.Timeout = min(time.Duration(g.Function.Timeout)*time.Millisecond, 10*time.Minute)
	}
	call, err := s.workParams(ctx, slug, g.Skill, g.Function.FnSpec, params)
	if err != nil {
		return nil, err
	}
	mods := s.modules(slug, g.Needs, workHosts(g.Function.FnSpec, g.Hosts), h.Profile)
	if s.deps.Data != nil {
		data, sd := dbModule(s.deps.Data, agentdata.Owner{Kind: "skill", ID: slug}, g.Needs)
		sd.trial = h.Draft || h.DryRun
		defer sd.close()
		mods["db"] = data
	}
	maps.Copy(mods["devices"], switchModule(s.switcher(), appScope{apps: runApps(g.Skill.Meta, g.Needs), policy: s.httpPolicy(workHosts(g.Function.FnSpec, g.Hosts)), display: h.Display, profile: h.Profile}))
	mods["artifacts"] = s.runArtifacts(slug, g.Needs, h, alive)
	if h.Scratch {
		defer s.emptied(mods)()
	}
	if h.DryRun {
		s.dryWrites(mods, slug)
		dryFiles(mods["files"], s.deps.Files, h.Profile)
	}
	st := s.newRun(ctx, g, ref, h, params)
	st.signsInAsked = Outside(c.Kind)
	st.risky = st.risky || st.signsInAsked && st.has(riskSignsIn)
	mods["signin"] = signInModule(s.deps.SignIns, SignInCaller{Skill: slug, Run: h.RunID, After: h.ResumeOf, Draft: h.Draft, Codes: has(g.Needs, "codes")}, signInScope{
		apps: runApps(g.Skill.Meta, g.Needs), hosts: g.Hosts, profile: h.Profile, card: st.card,
		slot: func(ctx context.Context, key string) (declare.DeclaredSlot, error) { return s.slotFor(ctx, slug, key) },
	}, h.Display)
	if Outside(c.Kind) && !st.has(riskSignsIn) {
		mods["signin"] = closeSignIn(mods["signin"])
	}
	mods["http"] = httpModule(s.httpClient(workHosts(g.Function.FnSpec, g.Hosts)), s.browserClient(g.Needs, workHosts(g.Function.FnSpec, g.Hosts)), s.keysOf(slug, h.Profile, h.Draft || g.Function.Status != StatusApproved), s.attach(g.Needs, h.Profile))
	mods["ask"] = st.askModule()
	mods["hooks"] = s.hooksModule(slug, runApps(g.Skill.Meta, g.Needs), s.now())
	mods["task"] = s.snapshotModule(slug, name, h)
	mods["agent"] = agentModule(st.handoff)
	mods["mcp"] = (&mcpRun{
		mcp: s.mcpServers(), granted: g.Needs, mutates: g.Function.Mutates, source: g.Function.Source != nil,
		ask: st.ask, action: st.action, hide: s.deps.Hide,
	}).module()
	st.wrap(mods)
	env := scripthost.Env{
		Modules: nameCalls(mods, false),
		Granted: g.Needs,
		Now:     st.nowFunc(s.now),
		Limits:  lim,
		Step:    h.Step,
		Log:     st.log(h.Log),
		Run:     st.env(),
		Slug:    slug,
	}
	if err := st.enter(ctx); err != nil {
		return nil, err
	}
	out, err := s.host.Call(withRun(ctx, c, g.Function.Risk, h.Event, h.Profile), files, "index.ts", name, call, g.Function.Mutates, env)
	switch stopped := st.stoppedBefore(); {
	case stopped != "":
		out, err = json.Marshal(map[string]any{"dryRun": true, "stoppedBefore": stopped})
	case st.handedOff() != "":
		out, err = nil, fmt.Errorf("%w: %s", ErrHandoff, st.handedOff())
	case st.waits():
		out, err = nil, ErrWaiting
	case err == nil:
		if err = checkReturns(g.Function.Returns, out); err == nil && g.Function.Source != nil && len(out) > MaxSourceData {
			out, err = nil, fmt.Errorf("%w: a source answers at most %d KiB", scripthost.ErrTooLarge, MaxSourceData>>10)
		}
	default:
		err = s.goneDuringRun(ctx, runApps(g.Skill.Meta, g.Needs), err)
	}
	if ctx.Err() == nil {
		if st.stoppedBefore() == "" {
			st.tape.returned(out)
		}
		st.finish(ctx, err)
	}
	if g.Function.Source != nil {
		class := ""
		if err != nil {
			kind := ""
			if st.handedOff() != "" {
				kind = FailedHandoff
			}
			class, _ = st.class(kind)
		}
		s.keepSource(ctx, slug, g, h, out, err, class)
	}
	return out, err
}

// draftGrant runs the caller's draft of a skill (main when there is none). An agent's draft
// runs with its own needs and hosts when the agent holds all of them itself; otherwise only
// with what the owner already approved for that function on main.
func (s *Service) draftGrant(ctx context.Context, c Caller, slug, name string) (Grant, scripthost.Files, error) {
	files, tree, draft, err := s.WorkingCode(c, slug)
	if errors.Is(err, ErrNotFound) {
		return Grant{}, nil, fmt.Errorf("%w: skill %s has neither a draft of yours nor a main version", ErrNotFound, slug)
	}
	if err != nil {
		return Grant{}, nil, err
	}
	if !draft {
		g, err := s.authorize(ctx, c, slug, name)
		return g, nil, err
	}
	meta, fns, err := s.Check(ctx, files)
	if err != nil {
		return Grant{}, nil, err
	}
	i := slices.IndexFunc(fns, func(f scripthost.FnSpec) bool { return f.Name == name })
	if i < 0 {
		names := make([]string, len(fns))
		for j, f := range fns {
			names[j] = f.Name
		}
		return Grant{}, nil, fnNotFound(slug, name, names)
	}
	fn := fns[i]
	g := Grant{Function: Function{FnSpec: fn}, Skill: Skill{Slug: slug, TreeHash: tree, Meta: meta}, Needs: fn.Needs, Hosts: meta.Hosts}
	if c.covers(meta, []scripthost.FnSpec{fn}) {
		return g, files, nil
	}
	approved, err := s.authorize(ctx, c, slug, name)
	if err != nil {
		return Grant{}, nil, err
	}
	switch {
	case len(minus(fn.Needs, approved.Needs)) > 0:
		return Grant{}, nil, fmt.Errorf("%w: the draft needs %s, which the owner has not approved", ErrDenied, strings.Join(minus(fn.Needs, approved.Needs), ", "))
	case len(minus(meta.Hosts, approved.Hosts)) > 0:
		return Grant{}, nil, fmt.Errorf("%w: the draft reaches hosts the owner has not approved", ErrDenied)
	case fn.Mutates && !approved.Function.Mutates:
		return Grant{}, nil, fmt.Errorf("%w: the draft changes things and the approved version does not", ErrDenied)
	}
	g.Function.Risk = sortedSet(append(slices.Clone(fn.Risk), approved.Function.Risk...))
	return g, files, nil
}

func fnNotFound(slug, name string, names []string) error {
	list := "none"
	if len(names) > 0 {
		slices.Sort(names)
		list = strings.Join(names, ", ")
	}
	return fmt.Errorf("%w: skill %s has no function %s; its functions: %s. Only fn(...) values exported from index.ts are functions: re-export one from another file with export { %s } from \"./file\"", ErrNotFound, slug, name, list, name)
}

const testTimeout = 30 * time.Second

func (s *Service) Test(ctx context.Context, slug string) (TestRun, error) {
	files, tree, err := s.repo.Code(slug, "")
	if err != nil {
		return TestRun{}, err
	}
	run, err := s.testFiles(ctx, slug, files)
	if err != nil {
		return TestRun{}, err
	}
	run.TreeHash = tree
	b, _ := json.Marshal(run.Results)
	if err := s.q.PutSkillTests(ctx, db.PutSkillTestsParams{Slug: slug, TreeHash: tree, Results: string(b), Error: run.Error, RanAt: run.RanAt}); err != nil {
		return TestRun{}, ErrStorage
	}
	return run, nil
}

func fixedTestClock() time.Time { return time.Date(2026, 1, 15, 9, 0, 0, 0, time.UTC) }
