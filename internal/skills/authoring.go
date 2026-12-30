package skills

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/examples"
	"github.com/popcan-app/popcan/internal/mcpclient"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/workspace"
)

const (
	MaxWorkspaceChanges = 64

	maxGrepMatches = 200
	maxGrepLine    = 240
)

// WorkspaceEdit is what an edit of files outside skills left in the caller's draft.
type WorkspaceEdit struct {
	Changed   []string      `json:"changed" doc:"Every file the draft changes, from the root of the workspace"`
	Conflicts []string      `json:"conflicts,omitempty" doc:"Files main changed too since the draft started"`
	Modules   []string      `json:"modules" doc:"Skills whose code the draft changes, through shared/ too"`
	Problems  []CodeProblem `json:"problems"`
	// Programs are the pages of the draft that passed their check.
	Programs []ProgramReport `json:"programs,omitempty" doc:"Pages for visitors the draft changes, with what visitors can read of them"`
}

type WorkspaceFile struct {
	Path    string `json:"path"`
	Bytes   int64  `json:"bytes"`
	Virtual bool   `json:"virtual,omitempty" doc:"Written by Popcan when it is read, never saved"`
	Changed bool   `json:"changed,omitempty" doc:"Changed in your draft"`
}

type WorkspaceMatch struct {
	Path string `json:"path"`
	Line int    `json:"line"`
	Text string `json:"text"`
}

func moduleFolder(p string) bool {
	top, _, _ := strings.Cut(p, "/")
	return top == workspace.Apps || top == workspace.Sites || top == workspace.Workflows || top == workspace.Widgets || top == workspace.Services
}

// EditWorkspace changes files outside skills in the caller's draft; a skill's own files go through SaveDraft.
func (s *Service) EditWorkspace(ctx context.Context, c Caller, author string, changes []FileChange, fresh bool, msg string) (WorkspaceEdit, error) {
	if len(changes) == 0 || len(changes) > MaxWorkspaceChanges {
		return WorkspaceEdit{}, fmt.Errorf("%w: 1 to %d files", ErrInvalid, MaxWorkspaceChanges)
	}
	byPath := map[string]FileChange{}
	var paths []string
	for _, ch := range changes {
		if err := workspace.CheckPath(ch.Path); err != nil {
			return WorkspaceEdit{}, fmt.Errorf("%w: %w", ErrInvalid, err)
		}
		if inServer(ch.Path) && s.serverSide(ctx) == nil {
			return WorkspaceEdit{}, fmt.Errorf("%w: %w: %q is outside the workspace's folders", ErrInvalid, workspace.ErrPath, ch.Path)
		}
		if moduleFolder(ch.Path) {
			m, _, _ := workspace.Split(ch.Path)
			return WorkspaceEdit{}, fmt.Errorf("%w: %s belongs to the skill %s; change it with skills_save", ErrInvalid, ch.Path, m.Slug)
		}
		if _, twice := byPath[ch.Path]; twice {
			return WorkspaceEdit{}, fmt.Errorf("%w: %s is named twice", ErrInvalid, ch.Path)
		}
		byPath[ch.Path] = ch
		paths = append(paths, ch.Path)
	}
	err := s.repo.EditDraft(ActorOf(c), paths, fresh, msg, author, func(p, src string, exists bool) (string, bool, error) {
		return changeFile(byPath[p], src, exists)
	})
	if err != nil {
		return WorkspaceEdit{}, err
	}
	return s.draftState(ctx, c)
}

// WorkspaceDiff is what the caller's draft changes in these files against main.
func (s *Service) WorkspaceDiff(c Caller, paths []string) ([]FileDiff, error) {
	return s.repo.DraftFiles(ActorOf(c), paths)
}

// changeFile applies one change to a file and answers its new text; false deletes it.
func changeFile(ch FileChange, src string, exists bool) (string, bool, error) {
	switch {
	case ch.Delete && (ch.Content != nil || len(ch.Edits) > 0), ch.Content != nil && len(ch.Edits) > 0:
		return "", false, fmt.Errorf("%w: %s takes one of content, edits and delete", ErrInvalid, ch.Path)
	case ch.Delete:
		return "", false, nil
	case ch.Content != nil:
		return *ch.Content, true, nil
	case len(ch.Edits) == 0:
		return "", false, fmt.Errorf("%w: %s has neither content, edits nor delete", ErrInvalid, ch.Path)
	case !exists:
		return "", false, fmt.Errorf("%w: %s: edits need an existing file; send content for a new one", ErrInvalid, ch.Path)
	}
	out, err := applyEdits(ch.Path, src, ch.Edits)
	return out, err == nil, err
}

// DiscardWorkspace forgets everything the caller drafted, in skills too.
func (s *Service) DiscardWorkspace(c Caller) error {
	slugs, err := s.repo.DropDraft(ActorOf(c))
	for _, slug := range slugs {
		s.Release(c, slug)
	}
	return err
}

// DiscardUnlessProposed is DiscardWorkspace for a chat that is gone: a draft the owner is asked about stays until they answer.
func (s *Service) DiscardUnlessProposed(ctx context.Context, c Caller) error {
	all, err := s.q.ListSkillApplies(ctx, db.ListSkillAppliesParams{Lim: MaxApplies})
	if err != nil {
		return ErrStorage
	}
	if slices.ContainsFunc(all, func(a db.SkillApply) bool { return a.Status == ApplyPending && a.Actor == ActorOf(c) }) {
		return nil
	}
	return s.DiscardWorkspace(c)
}

func (s *Service) draftState(ctx context.Context, c Caller) (WorkspaceEdit, error) {
	actor := ActorOf(c)
	s.leases.Touch(actor)
	v, err := s.repo.View(actor)
	if err != nil {
		return WorkspaceEdit{}, err
	}
	out := WorkspaceEdit{Changed: v.Changed, Conflicts: v.Conflicts, Modules: []string{}, Problems: []CodeProblem{}}
	if out.Changed == nil {
		out.Changed = []string{}
	}
	l, err := s.repo.DraftLanding(actor, "")
	if errors.Is(err, ErrStale) {
		return out, nil
	}
	if err != nil {
		return WorkspaceEdit{}, err
	}
	affected, err := s.repo.Affected(l, "")
	if err != nil {
		return WorkspaceEdit{}, err
	}
	for _, m := range affected {
		out.Modules = append(out.Modules, m.Slug)
	}
	others, err := s.checkOthers(ctx, l)
	if err != nil {
		return WorkspaceEdit{}, err
	}
	lints, err := s.lintShared(ctx, l)
	if err != nil {
		return WorkspaceEdit{}, err
	}
	pages, wrong, err := s.draftPrograms(ctx, l)
	if err != nil {
		return WorkspaceEdit{}, err
	}
	out.Programs, out.Problems = pages, append(append(append(out.Problems, others...), lints...), wrong...)
	return out, nil
}

// TestWorkspace checks and tests everything the caller's draft changes as ApplyWorkspace would, and lands nothing.
func (s *Service) TestWorkspace(ctx context.Context, c Caller) (ApplyResult, error) {
	s.leases.Touch(ActorOf(c))
	l, err := s.repo.DraftLanding(ActorOf(c), "")
	if err != nil {
		return ApplyResult{}, err
	}
	if len(l.Paths) == 0 {
		return ApplyResult{}, ErrNotFound
	}
	mods, err := s.landedModules(ctx, l, "")
	if err != nil {
		return ApplyResult{}, err
	}
	res := ApplyResult{Reasons: []string{}, TypeCheck: s.TypeCheck(), Modules: slugsOf(mods), Paths: l.Paths}
	err = s.gateLanding(ctx, l, mods, false, &res)
	return res, err
}

// view is the workspace as the caller sees it: the files that are kept, and those Popcan writes.
func (s *Service) view(ctx context.Context, c Caller, main bool) (View, map[string]func() string, error) {
	actor := ActorOf(c)
	if main {
		actor = ""
	} else {
		s.leases.Touch(actor)
	}
	v, err := s.repo.View(actor)
	if err != nil {
		return View{}, nil, err
	}
	gen := s.generated(ctx, v.Modules)
	for p := range gen {
		if _, kept := v.Files[p]; kept {
			delete(gen, p)
		}
	}
	return v, gen, nil
}

func inFolder(p, dir string) bool { return dir == "" || p == dir || strings.HasPrefix(p, dir+"/") }

func cleanFolder(dir string) (string, error) {
	dir = strings.Trim(dir, "/")
	if dir == "" || dir == "." {
		return "", nil
	}
	if path.Clean(dir) != dir || strings.HasPrefix(dir, "..") || len(dir) > workspace.MaxPath {
		return "", fmt.Errorf("%w: folder", ErrInvalid)
	}
	return dir, nil
}

// WorkspaceTree lists the files under dir (all when empty) in the caller's draft, or on main.
func (s *Service) WorkspaceTree(ctx context.Context, c Caller, dir string, main bool) ([]WorkspaceFile, error) {
	dir, err := cleanFolder(dir)
	if err != nil {
		return nil, err
	}
	v, gen, err := s.view(ctx, c, main)
	if err != nil {
		return nil, err
	}
	out := []WorkspaceFile{}
	for p, b := range v.Files {
		if !inFolder(p, dir) || p == workspace.Ignore {
			continue
		}
		n, err := s.repo.BlobSize(b)
		if err != nil {
			return nil, err
		}
		out = append(out, WorkspaceFile{Path: p, Bytes: n, Changed: slices.Contains(v.Changed, p)})
	}
	for p, text := range gen {
		if inFolder(p, dir) {
			out = append(out, WorkspaceFile{Path: p, Bytes: int64(len(text())), Virtual: true})
		}
	}
	slices.SortFunc(out, func(a, b WorkspaceFile) int { return strings.Compare(a.Path, b.Path) })
	return out, nil
}

// WorkspaceRead is one file of the workspace in the caller's draft, or on main.
func (s *Service) WorkspaceRead(ctx context.Context, c Caller, p string, main bool) (string, error) {
	v, gen, err := s.view(ctx, c, main)
	if err != nil {
		return "", err
	}
	if b, ok := v.Files[p]; ok {
		text, err := s.repo.Blob(b)
		if err == nil && !isText(text) {
			return "", fmt.Errorf("%w: %s is not text", ErrInvalid, p)
		}
		return text, err
	}
	if text, ok := gen[p]; ok {
		return text(), nil
	}
	return "", ErrNotFound
}

// WorkspaceGrep finds the lines a RE2 pattern matches under dir. more says that there are matches left out.
func (s *Service) WorkspaceGrep(ctx context.Context, c Caller, pattern, dir string, ignoreCase, main bool) (found []WorkspaceMatch, more bool, err error) {
	if pattern == "" || len(pattern) > 500 {
		return nil, false, fmt.Errorf("%w: pattern", ErrInvalid)
	}
	if ignoreCase {
		pattern = "(?i)" + pattern
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, false, fmt.Errorf("%w: pattern: %w", ErrInvalid, err)
	}
	if dir, err = cleanFolder(dir); err != nil {
		return nil, false, err
	}
	v, gen, err := s.view(ctx, c, main)
	if err != nil {
		return nil, false, err
	}
	paths := slices.AppendSeq(slices.Collect(maps.Keys(v.Files)), maps.Keys(gen))
	slices.Sort(paths)
	found = []WorkspaceMatch{}
	for _, p := range paths {
		if !inFolder(p, dir) {
			continue
		}
		if ctx.Err() != nil {
			return nil, false, ctx.Err()
		}
		src := ""
		if b, ok := v.Files[p]; ok {
			if src, err = s.repo.Blob(b); err != nil {
				return nil, false, err
			}
		} else {
			src = gen[p]()
		}
		if ownServerFile(p) && !isText(src) {
			continue
		}
		for i, line := range strings.Split(src, "\n") {
			if !re.MatchString(line) {
				continue
			}
			if len(found) == maxGrepMatches {
				return found, true, nil
			}
			found = append(found, WorkspaceMatch{Path: p, Line: i + 1, Text: truncate(line, maxGrepLine)})
		}
	}
	return found, false, nil
}

const workspaceGuide = `# The workspace

Everything agents write for this server is in one git repository. This file, AGENTS.md in each skill's folder, tsconfig.json and .popcan/ (with .popcan/mcp/<server>.d.ts for each MCP server skills may call) are written by Popcan when they are read: they are always current and cannot be edited. The types of what code imports are in .popcan/types/: read index.md, then only the topics you need; .popcan/popcan.d.ts is all of them for the compiler, too long to read. Keep notes for other agents in AGENTS.local.md.

- apps/<package>/, browser/<site>/, workflows/<name>/: one skill each, an index.ts and the files it loads, with db.ts, wallet.ts, widgets.tsx, widgets/ and pages/ beside it for what Popcan draws from the skill's database. skills_list, skills_save, skills_check, skills_test and skills_apply work on one of them; skills_guide says how to write it. Its slug in those tools is the package with dots as dashes, or the folder's name.
- shared/: code more than one skill uses. A skill loads it with import { x } from "../../shared/x"; it cannot load another skill's files. A change here changes every skill that loads it: their checks and tests run on it, and they are approved under the same rules as after a change of their own.
- tasks/<slug>/TASK.md: a prompt that starts an agent in a new chat. A header between --- lines holds title, enabled, model (agent or fast), profile and at most one of every (15m, 30m, hourly, 2h, 6h, daily or weekly, spread out by the server; daily and weekly may add around: HH:MM or window: service, the owner's service time), cron (five fields, only when an exact minute matters), event (server-started, device-started, apk-installed) and hook; the prompt is below. hook is notification, mail, sms, call, app-updated or file, narrowed by app, from and words (lists with commas); file also takes kind (print, download, saved) and type (image/*). It is the same task as on the Tasks page. One you land yourself stays off until the owner turns it on, and one with a hook always waits for the owner. In its chat task_snapshots, task_snapshot_save and task_sql keep what one run leaves for the next.
- widgets/<name>/: a widget module, one folder with index.tsx (meta, its database, sources, actions and the widget as default export) and pages/<page>.tsx; everything comes from "popcan/widgets". skills_save takes it like a skill, with index.tsx instead of index.ts. A source({ every }) loads data on the server's schedule (fetch works there, for hosts in meta.hosts) and render reads it with useSource; an action({ mutates }) runs on a tap; openPage(name, params) links a page; useState(key, initial) keeps a small value (a tab, a flag, a count) that a tap changes without running anything. A widget is a folder: widgets/<name>.tsx is refused, and loose files found there move into modules or shared/widgets/. Start from a tested module: examples_search and examples_get (also in .popcan/examples/widget/ and page/), docs_get for the guides; for a new widget or page let the owner pick one of 2-3 variants with variants_propose. module_history and module_diff show how a module changed.
- services/<name>/: a service that other programs call over MCP, one folder with index.ts and a test; everything comes from "popcan/service". skills_save takes it like a skill, with the name as slug (at most 32 characters). export default defineService({ title, description, hosts, check }) says what it is, each exported tool({ description, input, output }, run) is a tool programs see, and each exported schedule({ every }, run) runs by itself and answers nothing. fetch works in both, for the hosts of the service; fetch(url, { key: { slot: "<slot>" } }) puts a key from Stash into the request, for a slot declared in stash.ts with defineSecret({ key, title, sites }): the code never sees it. It needs a test: test.ts calls the tools against recorded answers in fixtures/http.json ({ "GET https://...": { "status": 200, "body": "..." } }). Once the owner approves it, it is at /mcp/<name>; the owner makes a key for each program. Names, descriptions, inputs and answers of approved tools are a promise to those programs: a change that breaks one waits for the owner, and new optional inputs do not. An example is .popcan/examples/services/library/.
- public/<name>/index.tsx: a page for visitors, one React file with its server functions, written with workspace_edit. It is no skill: nobody calls or approves its functions, and nothing is shown to visitors until the owner publishes it. Later versions that build go online by themselves; one that may do more waits for the owner. Read .popcan/public.md before you write one: what its server functions may do (the page's database, kv, fetch, models, sending mail and SMS, a notice to the owner), the codes a failed call has and npm packages. It imports react, react-dom, popcan/public (.popcan/public.d.ts; examples are in .popcan/examples/public/) and the packages meta.packages pins, and nothing else. Popcan cuts it in two: what the component uses goes to every visitor, what server() uses stays on the server. A const the component reads is public, whatever it holds. The answers of workspace_edit, workspace_test and workspace_apply name in programs[].shared the values that both halves hold: check that a stranger may read each one, and move what is private into a const only server() uses.
- pages/ at the top: reserved; kept but does nothing. A page or widget over several skills belongs to a workflow: workflows/<name>/pages/<page>.mdx, with reads naming the skills.
- .agents/rules/, .agents/skills/, .agents/workflows/, .agents/decisions.md: what agents should know, here and in each skill's folder. The owner reviews every change to them, to AGENTS.local.md, to tasks/ and to package.json.

Which way to draw:

| The owner wants | Use |
| --- | --- |
| a few numbers of one skill, seen at a glance | defineWidget in the skill (widgets.tsx) |
| a widget with its own data, buttons or settings | a widget module (widgets/<name>/) |
| a long list, search, details | a page: pages/<name>.mdx of the skill, or definePage of the module |
| one view over several skills | a page of a workflow |
| a loyalty card, ticket or coupon to show at a till | the Wallet (wallet.ts) |
| a card for now, with no code behind it | widget_preview, then widget_define |
| something strangers open | public/<name>/ |

Local checks: tsconfig.json and .popcan/ hold the same types the server checks with, so where you have workspace_shell, tsc -p /workspace checks the types (not those of public/, which workspace_edit answers) and bun test runs plain logic quickly. It is the pinned compiler; do not install one. bun install in a module's folder puts the packages its package.json pins into node_modules, to read what is in them; node_modules, lock files and bunfig.toml are never saved. These are a convenience only: skills_check, skills_test, workspace_test and skills_dryrun run in the real runner and decide.

How to work: to use an app's data, look at the app and its traffic before you read types or examples. workspace_tree (examples are one line each; dir opens a folder), workspace_read and workspace_grep read any file. workspace_edit changes files outside skills in your draft, skills_save those of a skill; both go to the same draft, nobody else sees it, and main keeps running until you apply. workspace_test checks and tests all it changes; skills_apply lands one skill with the files of shared/ it loads, workspace_apply everything. What others landed meanwhile is merged in; a file both changed is refused and named: save it again with fresh. While you edit a skill it is yours: others are told so, and its scheduled tasks are skipped until you apply, discard or stop for 15 minutes.
`

const WorkspaceTSConfig = `{
  "compilerOptions": {
    "strict": true,
    "noEmit": true,
    "target": "es2022",
    "module": "esnext",
    "moduleResolution": "bundler",
    "lib": ["es2022"],
    "types": [],
    "skipLibCheck": true,
    "allowImportingTsExtensions": true,
    "resolveJsonModule": true,
    "isolatedModules": true,
    "jsx": "react-jsx",
    "jsxImportSource": "popcan"
  },
  "include": ["apps", "browser", "workflows", "widgets", "services", "shared", ".popcan/**/*.d.ts"]
}
`

// generated are the files Popcan writes when the workspace is read.
func (s *Service) generated(ctx context.Context, mods []workspace.Module) map[string]func() string {
	text := func(v string) func() string { return func() string { return v } }
	out := map[string]func() string{
		workspace.Guide:                          text(workspaceGuide),
		"tsconfig.json":                          text(WorkspaceTSConfig),
		workspace.Generated + "/popcan.d.ts":     text("// All types in one file, for the compiler. To read them start with .popcan/types/index.md: parts by topic.\n" + Declarations),
		workspace.Generated + "/skills-guide.md": text(Guide + "\n"),
	}
	for p, src := range typeFiles() {
		out[workspace.Generated+"/types/"+p] = text(src)
	}
	if seeds, err := SeedFiles(); err == nil {
		for slug, seed := range seeds {
			for p, src := range seed {
				out[workspace.Generated+"/examples/"+slug+"/"+p] = text(src)
			}
		}
	}
	if all, err := Samples(); err == nil {
		for slug, files := range all {
			for p, src := range files {
				out[workspace.Generated+"/examples/"+workspace.Workflows+"/"+slug+"/"+p] = text(src)
			}
		}
	}
	if all, err := ServiceExamples(); err == nil {
		for slug, files := range all {
			for p, src := range files {
				out[workspace.Generated+"/examples/"+workspace.Services+"/"+slug+"/"+p] = text(src)
			}
		}
	}
	if all, err := examples.All(); err == nil {
		for _, e := range all {
			for p, src := range e.Files {
				out[workspace.Generated+"/examples/"+e.Kind+"/"+e.ID+"/"+p] = text(src)
			}
		}
	}
	for _, m := range mods {
		out[m.Dir()+"/"+workspace.Guide] = func() string { return s.passport(ctx, m) }
	}
	for _, k := range s.programKinds() {
		for p, src := range k.Files() {
			out[workspace.Generated+"/"+p] = text(src)
		}
	}
	if s.serverSide(ctx) != nil {
		out[workspace.Guide] = text(workspaceGuide + serverFolderGuide)
		out[workspace.Generated+"/server-apps.md"] = text(ServerAppsGuide)
	}
	maps.Copy(out, s.mcpDeclarations(ctx))
	return out
}

// mcpDeclarations type the tools of every MCP server skills may call now, one file a server.
func (s *Service) mcpDeclarations(ctx context.Context) map[string]func() string {
	m := s.mcpServers()
	if m == nil {
		return nil
	}
	tools, err := m.RuntimeTools(ctx)
	if err != nil {
		return nil
	}
	by := map[string][]mcpclient.RuntimeTool{}
	for _, t := range tools {
		by[t.Server] = append(by[t.Server], t)
	}
	out := map[string]func() string{}
	for server, list := range by {
		text := mcpclient.Declarations(server, list)
		out[workspace.Generated+"/"+mcpclient.DeclarationsFile(server)] = func() string { return text }
	}
	return out
}

func plain(v string) string { return strings.Join(strings.Fields(v), " ") }

// passport tells an agent what a skill's folder holds.
func (s *Service) passport(ctx context.Context, m workspace.Module) string {
	var b strings.Builder
	line := func(format string, args ...any) { _, _ = fmt.Fprintf(&b, format+"\n", args...) }
	line("# %s", m.Name)
	line("")
	line("Skill %s (%s). Change it with skills_save, slug %s.", m.Slug, m.Kind, m.Slug)
	if m.Kind == workspace.App {
		line("App package: %s.", m.Name)
	}
	sk, err := s.Get(ctx, m.Slug)
	if err != nil {
		line("Not on main yet.")
		return b.String()
	}
	if v := plain(sk.Meta.Description); v != "" {
		line("%s", v)
	}
	line("State: %s.", sk.State)
	if e := sk.Editing; e != nil {
		line("Edited now by %s.", plain(e.By))
	}
	if len(sk.Meta.Hosts) > 0 {
		line("Hosts: %s.", strings.Join(sk.Meta.Hosts, ", "))
	}
	if m.Kind == workspace.App && s.deps.AppFacts != nil {
		f := s.deps.AppFacts(ctx, m.Slug, m.Name)
		if f.Version != "" {
			line("App version installed: %s.", f.Version)
		}
		if len(f.Undecrypted) > 0 {
			line("Hosts that cannot be decrypted, read their data from the screen: %s.", strings.Join(f.Undecrypted, ", "))
		}
		if len(f.Databases) > 0 {
			line("Databases that can be read (appdata_query): %s.", strings.Join(f.Databases, ", "))
		}
	}
	if r, err := s.q.LastGoodRun(ctx, m.Slug); err == nil {
		with := ""
		if r.AppVersion != "" {
			with = " with version " + r.AppVersion + " of the app"
		}
		line("Last good run: %s%s.", time.Unix(r.FinishedAt, 0).UTC().Format("2006-01-02 15:04 UTC"), with)
	}
	line("")
	line("Functions on main:")
	for _, f := range sk.Functions {
		more := ""
		if len(f.Needs) > 0 {
			more += "; needs " + strings.Join(f.Needs, ", ")
		}
		if len(f.Risk) > 0 {
			more += "; risk " + strings.Join(f.Risk, ", ")
		}
		line("- %s#%s (%s%s): %s", m.Slug, f.Name, f.Status, more, plain(f.Why))
	}
	return b.String()
}

func (s *Service) lintShared(ctx context.Context, l Landing) ([]CodeProblem, error) {
	units, changed, err := s.sharedUnits(l)
	if err != nil {
		return nil, err
	}
	var out []scripthost.Problem
	for _, p := range slices.Sorted(maps.Keys(units)) {
		if !changed[p] {
			continue
		}
		for _, pr := range s.host.Lint(ctx, units[p]) {
			if pr.Severity == scripthost.SeverityError && pr.File == p {
				pr.File = workspace.Shared + "/" + p
				out = append(out, pr)
			}
		}
	}
	return numbered(out), nil
}

// sharedUnits are the code files of shared/ after a landing that load a file it changes.
func (s *Service) sharedUnits(l Landing) (units map[string]scripthost.Files, changed map[string]bool, err error) {
	changed = map[string]bool{}
	for _, p := range l.Paths {
		if rest, ok := strings.CutPrefix(p, workspace.Shared+"/"); ok {
			changed[rest] = true
		}
	}
	if len(changed) == 0 {
		return nil, changed, nil
	}
	if units, err = s.repo.SharedUnits(l.To); err != nil {
		return nil, nil, err
	}
	maps.DeleteFunc(units, func(_ string, files scripthost.Files) bool {
		return !slices.ContainsFunc(slices.Collect(maps.Keys(files)), func(f string) bool { return changed[f] })
	})
	return units, changed, nil
}

func (s *Service) testShared(ctx context.Context, l Landing) ([]string, error) {
	units, _, err := s.sharedUnits(l)
	if err != nil {
		return nil, err
	}
	var failed []string
	for _, p := range slices.Sorted(maps.Keys(units)) {
		if !isTest(p) {
			continue
		}
		files := units[p]
		maps.DeleteFunc(files, func(f, _ string) bool { return isTest(f) && f != p })
		run, err := s.testFiles(ctx, workspace.Shared, files)
		if err != nil {
			return nil, err
		}
		for _, name := range failedTests(run) {
			failed = append(failed, workspace.Shared+"/"+name)
		}
	}
	return failed, nil
}
