package workspace

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/serverapps/compose"
)

var ErrPath = errors.New("workspace: path not allowed")

type Kind string

const (
	App      Kind = "app"
	Browser  Kind = "browser"
	Workflow Kind = "workflow"
	Widget   Kind = "widget"
	// Service is a module programs call over MCP, services/<slug>/index.ts.
	Service Kind = "service"

	MaxSlug = 64
	MaxPath = 180

	Apps      = "apps"
	Sites     = "browser"
	Workflows = "workflows"
	Shared    = "shared"
	Tasks     = "tasks"
	Widgets   = "widgets"
	Services  = "services"
	Pages     = "pages"
	Public    = "public"
	Agents    = ".agents"

	Notes     = "AGENTS.local.md"
	Guide     = "AGENTS.md"
	Manifest  = "package.json"
	Decisions = "decisions.md"
	Entry     = "index.ts"
	// WidgetEntry is the entry of a widget module, widgets/<slug>/index.tsx.
	WidgetEntry = "index.tsx"
	TaskFile    = "TASK.md"
	Ignore      = ".gitignore"
	NodeModules = "node_modules"

	// SharedUp is how a module's own files reach shared/: every module folder is two levels deep.
	SharedUp = "../../" + Shared + "/"
)

// IgnoreText is the .gitignore Popcan commits.
const IgnoreText = "/apps/*/runs/\n/browser/*/runs/\n/workflows/*/runs/\n/tasks/*/runs/\nnode_modules/\n.popcan/\n"

var packageName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z][A-Za-z0-9_]*)+$`)

func ValidPackage(p string) bool { return len(p) <= 255 && packageName.MatchString(p) }

func ValidSlug(s string) bool {
	if s == "" || len(s) > MaxSlug || s[0] < 'a' || s[0] > 'z' || s == "types" {
		return false
	}
	return strings.Trim(s, "abcdefghijklmnopqrstuvwxyz0123456789-") == "" && !strings.HasSuffix(s, "-")
}

// AppSlug is the only name a skill for pkg may have: the package in lower case with dots and
// underscores as dashes, cut to 55 characters plus 8 hex digits of its SHA-256 when longer than 64.
func AppSlug(pkg string) string {
	s := strings.ToLower(strings.NewReplacer(".", "-", "_", "-").Replace(pkg))
	if len(s) > MaxSlug {
		sum := sha256.Sum256([]byte(pkg))
		s = strings.TrimRight(s[:55], "-") + "-" + hex.EncodeToString(sum[:])[:8]
	}
	return strings.TrimRight(s, "-")
}

// Module is one folder of code under apps/, browser/, workflows/, widgets/ or services/. Slug is its name everywhere
// outside git: in function references, approvals, data and tools.
type Module struct {
	Kind Kind
	Name string
	Slug string
}

func (m Module) Dir() string {
	switch m.Kind {
	case App:
		return Apps + "/" + m.Name
	case Browser:
		return Sites + "/" + m.Name
	case Widget:
		return Widgets + "/" + m.Name
	case Service:
		return Services + "/" + m.Name
	}
	return Workflows + "/" + m.Name
}

// EntryFile is the file a module starts from: index.tsx for a widget module, index.ts for the rest.
func (m Module) EntryFile() string {
	if m.Kind == Widget {
		return WidgetEntry
	}
	return Entry
}

func AppModule(pkg string) Module { return Module{App, pkg, AppSlug(pkg)} }

// ModuleAt is the module a folder such as apps/com.vinted holds.
func ModuleAt(dir string) (Module, bool) {
	top, name, ok := strings.Cut(dir, "/")
	if !ok || strings.Contains(name, "/") {
		return Module{}, false
	}
	switch {
	case top == Apps && ValidPackage(name) && ValidSlug(AppSlug(name)):
		return AppModule(name), true
	case top == Sites && ValidSlug(name):
		return Module{Browser, name, name}, true
	case top == Workflows && ValidSlug(name):
		return Module{Workflow, name, name}, true
	case top == Widgets && ValidSlug(name):
		return Module{Widget, name, name}, true
	case top == Services && ValidSlug(name):
		return Module{Service, name, name}, true
	}
	return Module{}, false
}

// Split tells which module a path of the workspace is in and its path there.
func Split(p string) (Module, string, bool) {
	parts := strings.SplitN(p, "/", 3)
	if len(parts) != 3 || parts[2] == "" {
		return Module{}, "", false
	}
	m, ok := ModuleAt(parts[0] + "/" + parts[1])
	return m, parts[2], ok
}

func refuse(p, why string) error {
	if len(p) > 80 {
		p = p[:80]
	}
	return fmt.Errorf("%w: %q %s", ErrPath, p, why)
}

func segments(p string) ([]string, error) {
	if p == "" || len(p) > MaxPath {
		return nil, refuse(p, "is empty or too long")
	}
	for _, r := range p {
		if r < 0x20 || r > 0x7e || strings.ContainsRune(`\:*?"<>|`, r) {
			return nil, refuse(p, "has a character file names may not have")
		}
	}
	if path.Clean(p) != p || p[0] == '/' {
		return nil, refuse(p, "is not a plain relative path")
	}
	segs := strings.Split(p, "/")
	for _, s := range segs {
		switch {
		case strings.HasPrefix(s, ".") && s != Agents:
			return nil, refuse(p, "has a name that starts with a dot")
		case strings.HasSuffix(s, ".") || strings.TrimSpace(s) != s:
			return nil, refuse(p, "has a name that ends with a dot or a space")
		case strings.EqualFold(s, NodeModules):
			return nil, refuse(p, "is in node_modules, which is never saved")
		case strings.EqualFold(s, "bunfig.toml"):
			return nil, refuse(p, "is not used: Popcan has its own settings for Bun")
		}
	}
	return segs, nil
}

func agentsPath(p string, segs []string) error {
	switch {
	case len(segs) == 2 && segs[1] == Decisions:
		return nil
	case len(segs) > 2 && slices.Contains([]string{"rules", "skills", "workflows"}, segs[1]) && !slices.Contains(segs[1:], Agents):
		return nil
	}
	return refuse(p, "is not one of .agents/rules/, .agents/skills/, .agents/workflows/ and .agents/decisions.md")
}

// inner checks the path inside a module or a task: .agents/ only at its top, runs/ never.
func inner(p string, segs []string) error {
	switch {
	case len(segs) == 0:
		return refuse(p, "names a folder")
	case segs[0] == Agents:
		return agentsPath(p, segs)
	case strings.EqualFold(segs[0], "runs"):
		return refuse(p, "is in runs/, which is never saved")
	case segs[len(segs)-1] == Guide:
		return refuse(p, "is written by Popcan; keep notes in "+Notes)
	case slices.Contains(segs, Agents):
		return refuse(p, "has .agents below the top of its folder")
	}
	return nil
}

// CheckModulePath says whether a file may be written at p inside a module's folder.
func CheckModulePath(p string) error {
	segs, err := segments(p)
	if err != nil {
		return err
	}
	return inner(p, segs)
}

// CheckPath says whether a file may be written at p, a path from the root of the workspace.
func CheckPath(p string) error {
	if app, rest, ok := strings.Cut(strings.TrimPrefix(p, Server+"/"), "/"+ServerOwn+"/"); ok && strings.HasPrefix(p, Server+"/") && compose.ValidName(app) {
		return CheckServerOwn(rest)
	}
	segs, err := segments(p)
	if err != nil {
		return err
	}
	if len(segs) == 1 {
		switch p {
		case Notes, Manifest:
			return nil
		case Guide, "tsconfig.json":
			return refuse(p, "is written by Popcan; keep notes in "+Notes)
		}
		return refuse(p, "is not a file of the workspace's root: only "+Notes+" and "+Manifest+" are")
	}
	switch segs[0] {
	case Agents:
		return agentsPath(p, segs)
	case Apps, Sites, Workflows:
		if _, _, ok := Split(p); !ok {
			return refuse(p, "is not in a module: apps/<package>/, browser/<site>/ or workflows/<name>/")
		}
		return inner(p, segs[2:])
	case Widgets:
		if _, _, ok := Split(p); !ok {
			return refuse(p, "is not in a widget module: widgets/<name>/index.tsx")
		}
		return inner(p, segs[2:])
	case Services:
		if _, _, ok := Split(p); !ok {
			return refuse(p, "is not in a service: services/<name>/index.ts")
		}
		return inner(p, segs[2:])
	case Tasks:
		if !ValidSlug(segs[1]) {
			return refuse(p, "is not in tasks/<slug>/")
		}
		return inner(p, segs[2:])
	case Public:
		if _, ok := ProgramAt(p); !ok {
			return refuse(p, "is not a page for visitors: each is one file, public/<name>/index.tsx")
		}
		return nil
	case Server:
		if _, _, ok := ServerFile(p); !ok {
			return refuse(p, "is not a file of a server app: server/<app>/ holds "+strings.Join(PlanFiles(), ", ")+", "+ServerOwn+"/, "+ServerGuide+" and "+ServerNotes)
		}
		return nil
	case Shared, Pages:
		if slices.Contains(segs, Agents) || segs[len(segs)-1] == Guide {
			return refuse(p, "is not a file this folder may have")
		}
		return nil
	}
	return refuse(p, "is outside the workspace's folders")
}

// guides are the files agents read as directions wherever they find them, in lower case.
var guides = []string{"agents.md", "agents.local.md", "claude.md", "claude.local.md", "gemini.md"}

// Instructions says whether an agent reads the file as directions: rules, skills, notes (those about a server app too)
// and prompt tasks.
func Instructions(p string) bool {
	segs := strings.Split(p, "/")
	if _, plan, ok := ServerFile(p); ok {
		return !plan
	}
	return slices.Contains(segs, Agents) || segs[0] == Tasks || slices.Contains(guides, strings.ToLower(segs[len(segs)-1]))
}

// Steers says whether a file is in force as soon as it lands, for more than the skill it is in:
// instructions and dependencies. No function's approval covers it.
func Steers(p string) bool { return p == Manifest || Instructions(p) }
