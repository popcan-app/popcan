// Package compose reads the compose file of a server app. What it does not know it refuses.
package compose

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	File         = "compose.yaml"
	OverrideFile = "compose.override.yaml"

	MaxFile     = 256 << 10
	MaxDepth    = 20
	MaxNodes    = 20000
	MaxText     = 1 << 20
	MaxKey      = 256
	MaxServices = 40
	MaxLines    = 1000
	maxList     = 500
	maxDetail   = 200
	maxPath     = 1000

	DefaultMemory    int64 = 2 << 30
	DefaultProcesses int64 = 512

	minMemory    int64 = 6 << 20
	maxMemory    int64 = 1 << 40
	maxShared    int64 = 16 << 30
	maxProcesses int64 = 32768
	maxFiles     int64 = 1 << 20
	maxMilliCPU  int64 = 512_000
	maxGrace           = 10 * time.Minute
	maxSpan            = 24 * time.Hour
	maxRetries         = 1000
	maxPorts           = 1024
)

type Files struct {
	Compose  []byte
	Override []byte
	// Own are the owner's files beside them, by their names below files/.
	Own map[string]Own
}

// Own is one file of the owner. Text is there for a file of at most spec.MaxFill that is text.
type Own struct {
	Sum    string
	Size   int64
	Run    bool
	Binary bool
	Text   string
}

type Vars struct {
	App  string
	TZ   string
	PUID string
	PGID string
	// Answers are what the owner gave for the variables of spec.Unanswered. They stand in the plan in clear text.
	Answers map[string]string
}

type reader struct {
	input    Files
	vars     Vars
	lines    []spec.Line
	full     bool
	waits    bool
	given    int
	known    map[string]spec.Text
	plan     spec.Plan
	origins  map[string]string
	volumes  map[string]volume
	users    map[string]string
	casa     casa
	aliases  map[string]*node
	ports    map[string][]published
	hints    []hint
	password *node
	mine     map[string]Own
	fills    map[string]spec.Text
	used     []string
	starts   map[string]*node
	besides  []beside
	envs     map[string]envRead
	warned   map[string]bool
	// texts are the files of configs and secrets by the names those have.
	texts map[string]string
	// trace is for the test that holds the list of fields against this reader.
	trace  func(path string, readers map[string]func(*node))
	taking *node
	// away are the parts that are off. all is the whole file read with everything on, only while one is off, and everything
	// says that this is that reading.
	away       map[string]bool
	all        *reader
	everything bool
	// blind says that a volume waits for a value, so not every folder is known.
	blind bool
	// unruly says that a line of the sign-in or the settings is refused already.
	unruly bool
	// hard are the needs of a part that are refused already, by service and need.
	hard map[[2]string]bool
}

var appName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,38}[a-z0-9])?$`)

// ValidName says whether an app can have this name.
func ValidName(app string) bool { return appName.MatchString(app) && !spec.PopcansOwn(app) }

// Read answers with an empty plan when a line is refused or a variable has no value yet.
func Read(files Files, vars Vars) (spec.Plan, []spec.Line) {
	return newReader(files, vars).answer()
}

func newReader(files Files, vars Vars) *reader {
	return &reader{
		input: files, vars: vars, known: map[string]spec.Text{}, origins: map[string]string{}, volumes: map[string]volume{},
		users: map[string]string{}, ports: map[string][]published{}, mine: files.Own, fills: map[string]spec.Text{},
		envs: map[string]envRead{}, warned: map[string]bool{}, texts: map[string]string{},
	}
}

func (r *reader) answer() (spec.Plan, []spec.Line) {
	r.read(r.input)
	slices.SortStableFunc(r.lines, func(a, b spec.Line) int {
		return cmp.Or(
			cmp.Compare(b.File, a.File), cmp.Compare(a.Line, b.Line), cmp.Compare(a.Column, b.Column),
			cmp.Compare(a.Code, b.Code), cmp.Compare(a.Path, b.Path), cmp.Compare(a.Detail, b.Detail),
		)
	})
	lines := slices.Compact(r.lines)
	if lines == nil {
		lines = []spec.Line{}
	}
	if spec.Blocked(lines) || len(spec.Unanswered(lines)) > 0 {
		return spec.Plan{}, lines
	}
	if _, err := spec.Encode(r.plan); err != nil {
		return spec.Plan{}, append(lines, spec.Line{Answer: spec.Refused, Code: spec.TooMuch, File: File, Line: 1, Column: 1, Detail: strconv.Itoa(spec.MaxPlan)})
	}
	return r.plan, lines
}

func (r *reader) read(files Files) {
	files = Files{Compose: Visible(files.Compose), Override: Visible(files.Override)}
	r.unseen(File, files.Compose)
	r.unseen(OverrideFile, files.Override)
	base := r.parse(File, files.Compose)
	over := &node{file: OverrideFile, line: 1, column: 1}
	if len(files.Override) > 0 {
		over = r.parse(OverrideFile, files.Override)
	}
	if base == nil || over == nil {
		return
	}
	name(base, "")
	name(over, "")
	if !r.identity(base, over) {
		return
	}
	r.know(base, over)
	r.parts(base, over)
	r.fill(base, 0)
	r.fill(over, 0)
	r.shape(base)
	r.shape(over)
	root := whole(base, over)
	name(root, "")
	r.envFiles(root)
	r.waits, _ = mark(root)
	if n := root.get("services"); n != nil {
		r.blind = slices.ContainsFunc(n.keys, func(f field) bool { v := f.node.get("volumes"); return v != nil && v.asked })
	}
	r.top(root)
}

func (r *reader) identity(base, over *node) bool {
	n := over.get("name")
	if n == nil {
		n = base.get("name")
	}
	switch {
	case n == nil && r.vars.App == "":
		r.refuse(base, spec.Missing, "name")
		return false
	case n == nil:
		n = base
	case n.kind != scalar:
		r.refuse(n, spec.WrongForm, "name")
		return false
	case r.vars.App == "":
		r.plan.App = n.raw
	case n.raw != r.vars.App:
		r.refuse(n, spec.OtherName, n.raw)
		return false
	}
	if r.vars.App != "" {
		r.plan.App = r.vars.App
	}
	if !ValidName(r.plan.App) {
		r.refuse(n, spec.BadName, r.plan.App)
		return false
	}
	return true
}

func (r *reader) top(root *node) {
	r.plan.Network.Exit = spec.Direct
	r.plan.Folders, r.plan.Configs, r.plan.Secrets = []spec.Folder{}, []spec.Config{}, []spec.Secret{}
	r.plan.Copies = noCopies()
	r.plan.Connect = []spec.Connection{}
	var services, popcan, page, pack *node
	r.each(root, map[string]func(*node){
		"name":      func(*node) {},
		"version":   r.drop(spec.OldLine, ""),
		"services":  func(n *node) { services = n },
		"volumes":   r.topVolumes,
		"networks":  r.topNetworks,
		"configs":   r.topConfigs,
		"secrets":   r.topSecrets,
		"include":   r.never(spec.NotSupported, "include"),
		popcanBlock: func(n *node) { popcan = n },
		packBlock:   func(n *node) { pack = n },
		"x-casaos":  func(n *node) { page = n; r.say(spec.Dropped, n, spec.OtherBlock, "x-casaos") },
	})
	if services.empty() || services.kind != mapping {
		at := services
		if at == nil {
			at = root
		}
		r.refuse(at, spec.Missing, "services")
		return
	}
	if len(services.keys) > MaxServices {
		r.refuse(services, spec.TooMuch, "services")
		return
	}
	r.takeAliases(services)
	r.plan.Services = []spec.Service{}
	for _, f := range services.keys {
		if !serviceName.MatchString(f.name) || isPopcans(f.name) {
			r.refuse(f.at, spec.BadName, f.name)
			continue
		}
		r.plan.Services = append(r.plan.Services, r.service(f))
	}
	slices.SortFunc(r.plan.Services, func(a, b spec.Service) int { return cmp.Compare(a.Name, b.Name) })
	r.order(services)
	r.readCasa(page)
	r.popcan(popcan)
	r.pack(pack)
	r.noAccounts(popcan, pack)
	r.ownFiles(root)
	r.bareSecrets()
	r.missed()
	r.values(services)
	r.useStorage()
	r.declared(services)
	r.signInRules(popcan, pack)
	r.spare()
	r.closed()
	r.staysOff(services)
	r.suggest()
	r.owners()
	r.takes()
	sortBy(r.plan.Configs, func(c spec.Config) string { return c.Name })
}

// staysOff says that nothing starts the service of the page again, which few files mean.
func (r *reader) staysOff(services *node) {
	if r.plan.Web == nil {
		return
	}
	if s, ok := r.plan.Service(r.plan.Web.Service); ok && s.Restart.When == spec.RestartNever {
		at := services.get(s.Name)
		if n := at.get("restart"); n != nil {
			at = n
		}
		r.say(spec.Said, at, spec.NoRestart, s.Name)
	}
}

// say names a line by what the file says: a value the owner gave shows only in a question about it.
func (r *reader) say(answer spec.Answer, n *node, code spec.Code, detail string) {
	if n.answered && answer != spec.Asks {
		detail = n.raw
	}
	r.put(answer, n, code, detail)
}

func (r *reader) put(answer spec.Answer, n *node, code spec.Code, detail string) {
	if r.full {
		return
	}
	if len(r.lines) >= MaxLines {
		r.full = true
		answer, code, detail = spec.Refused, spec.TooMuch, "lines"
	}
	r.lines = append(r.lines, spec.Line{
		Answer: answer, Code: code, File: n.file, Line: n.line, Column: n.column,
		Path: textcap.Line(n.path, maxDetail), Service: textcap.Line(n.owner, maxDetail), Detail: textcap.Line(detail, maxDetail),
	})
}

// refuse waits while a value is missing below n: with it the line may be fine, and there is no plan before.
func (r *reader) refuse(n *node, code spec.Code, detail string) {
	if n.asked {
		return
	}
	r.say(spec.Refused, n, code, detail)
}

func (r *reader) drop(code spec.Code, detail string) func(*node) {
	return func(n *node) { r.put(spec.Dropped, n, code, detail) }
}

func (r *reader) never(code spec.Code, detail string) func(*node) {
	return func(n *node) {
		if n.empty() || n.kind == scalar && n.raw == "" {
			r.say(spec.Dropped, n, spec.AlreadySo, detail)
			return
		}
		r.put(spec.Refused, n, code, detail)
	}
}

// each gives every key of a map to its reader. A key without one is refused.
func (r *reader) each(n *node, readers map[string]func(*node)) {
	if r.trace != nil && n != nil {
		r.trace(n.path, readers)
	}
	if n.empty() && n.kind != scalar {
		return
	}
	if n.kind != mapping {
		r.wrong(n, "")
		return
	}
	for _, f := range n.keys {
		at := *f.node
		at.line, at.column = f.at.line, f.at.column
		read, ok := readers[f.name]
		switch {
		case ok:
			read(&at)
		case strings.HasPrefix(f.name, "x-"):
			r.say(spec.Dropped, &at, spec.OtherBlock, f.name)
		default:
			r.put(spec.Refused, &at, spec.UnknownLine, f.name)
		}
	}
}

func (r *reader) wrong(n *node, detail string) {
	if !n.failed {
		r.refuse(n, spec.WrongForm, detail)
	}
}

func sortBy[T any](in []T, key func(T) string) {
	slices.SortStableFunc(in, func(a, b T) int { return cmp.Compare(key(a), key(b)) })
}
