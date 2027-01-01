package skills

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/errtext"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/trace"
	"github.com/popcan-app/popcan/internal/work"
	"github.com/popcan-app/popcan/internal/workspace"
)

var ErrStale = errors.New("skills: the skill changed on main since the draft started; save again with fresh")

const (
	ApplySelf     = "self"
	ApplyProposal = "proposal"

	ApplyApplied  = "applied"
	ApplyReverted = "reverted"
	// ApplyGone is told to Notices alone.
	ApplyGone      = "gone"
	ApplyPending   = "pending"
	ApplyTaken     = "taken"
	ApplyDiscarded = "discarded"

	MaxApplies = 500
)

type FileChange struct {
	Path    string  `json:"path"`
	Content *string `json:"content,omitempty"`
	Delete  bool    `json:"delete,omitempty"`
	Edits   []Edit  `json:"edits,omitempty"`
}

// Edit replaces the one place in a file where Old appears with New.
type Edit struct {
	Old string `json:"old"`
	New string `json:"new"`
}

const MaxEdits = 50

func applyEdits(path, src string, edits []Edit) (string, error) {
	if len(edits) > MaxEdits {
		return "", fmt.Errorf("%w: %s: at most %d edits", ErrInvalid, path, MaxEdits)
	}
	for i, e := range edits {
		switch n := strings.Count(src, e.Old); {
		case e.Old == "":
			return "", fmt.Errorf("%w: %s: edit %d has an empty old", ErrInvalid, path, i)
		case n == 0:
			return "", fmt.Errorf("%w: %s: edit %d: old is not in the file (edits apply in order, each to the result of the one before)", ErrInvalid, path, i)
		case n > 1:
			return "", fmt.Errorf("%w: %s: edit %d: old appears %d times; give more lines around it", ErrInvalid, path, i, n)
		}
		src = strings.Replace(src, e.Old, e.New, 1)
	}
	if len(src) > maxBytes(path) {
		return "", fmt.Errorf("%w: %s: the edited file is over %d bytes", ErrInvalid, path, maxBytes(path))
	}
	return src, nil
}

type SkillApply struct {
	ID         string       `json:"id"`
	Slug       string       `json:"slug"`
	Actor      string       `json:"actor"`
	Caller     string       `json:"caller"`
	Kind       string       `json:"kind" enum:"self,proposal"`
	Status     string       `json:"status" enum:"applied,reverted,pending,taken,discarded"`
	FromTree   string       `json:"fromTree,omitempty"`
	ToTree     string       `json:"toTree"`
	Reasons    []string     `json:"reasons"`
	Note       string       `json:"note,omitempty"`
	CreatedAt  int64        `json:"createdAt"`
	ResolvedAt int64        `json:"resolvedAt,omitempty"`
	Modules    []string     `json:"modules" doc:"The skills whose code changes, through shared/ too"`
	Paths      []string     `json:"paths" doc:"Every file that changes, from the root of the workspace; empty in changes older than it"`
	Added      []SkillRight `json:"added" doc:"The rights the change asks for that the owner has not given"`
	Kept       []SkillRight `json:"kept" doc:"The rights its skills already have"`

	// Offline are the published pages the change withdraws, for the owner's card.
	Offline []string `json:"-"`
	// Replaces is the proposal whose card did not say so, and Published when the last of those pages was published after it.
	Replaces  string `json:"-"`
	Published int64  `json:"-"`
	// Adds says that the change brings a new skill, which Revert does not take away.
	Adds bool `json:"-"`

	by Maker
}

type ApplyResult struct {
	Applied   bool          `json:"applied"`
	Review    bool          `json:"review"`
	Apply     string        `json:"apply,omitempty"`
	TreeHash  string        `json:"treeHash,omitempty" doc:"The skill's new version; empty when the change is not of one skill"`
	Modules   []string      `json:"modules" doc:"The skills whose code changes, through shared/ too"`
	Paths     []string      `json:"paths" doc:"Every file that changes, from the root of the workspace"`
	Reasons   []string      `json:"reasons"`
	Problems  []CodeProblem `json:"problems,omitempty"`
	Failed    []string      `json:"failedTests,omitempty"`
	TypeCheck string        `json:"typeCheck" enum:"on,unavailable" doc:"Whether type errors were checked (the TypeScript compiler is part of the server image)"`
	// Programs are the pages the change brings that passed their check.
	Programs   []ProgramReport `json:"programs,omitempty" doc:"Pages for visitors the change brings, with what visitors can read of them"`
	Regression string          `json:"regression,omitempty" doc:"The replay of the run that broke: passed, or how the new code left it"`
}

// Notices tell the owner about a change an agent applied on its own and about a draft that waits for them.
type Notices interface {
	SelfApplied(ctx context.Context, a SkillApply, diff []FileDiff)
	Proposed(ctx context.Context, a SkillApply, diff []FileDiff)
	// Refused says that a proposal the owner accepted did not land, because it takes a page offline and they let no agent delete.
	Refused(ctx context.Context, a SkillApply)
	// RevertAsks says that a change the owner takes back did not go yet, because pages it added were published since. After
	// an error the owner was not told, so the next try asks again.
	RevertAsks(ctx context.Context, a SkillApply, diff []FileDiff) error
	// Settled says that the owner's card about a change is out of date: the change now has this status, or an empty one
	// when a newer change took its place. ApplyGone means that its skill is gone.
	Settled(ctx context.Context, id, status string)
}

func (s *Service) SetNotices(n Notices) { s.notices = n }

func ActorOf(c Caller) string {
	if c.owner() {
		return "owner"
	}
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSuffix(c.Kind+"-"+c.ID+"-"+c.Draft, "-")) {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	return truncate(strings.Trim(b.String(), "-"), 48)
}

func (s *Service) mainCode(slug string) (scripthost.Files, string, error) {
	files, tree, err := s.repo.Code(slug, "")
	if errors.Is(err, ErrNotFound) {
		return nil, "", nil
	}
	return files, tree, err
}

func (s *Service) SaveDraft(ctx context.Context, c Caller, author, slug string, changes []FileChange, fresh bool, msg string) (saved DraftRef, problems []CodeProblem, err error) {
	if !ValidSlug(slug) || len(changes) == 0 || len(changes) > MaxSkillFiles*2 {
		return DraftRef{}, nil, ErrInvalid
	}
	actor := ActorOf(c)
	before, held := s.leases.Of(slug)
	if err := s.Hold(ctx, c, author, slug); err != nil {
		return DraftRef{}, nil, err
	}
	defer func() {
		if err != nil && (!held || before.Actor != actor) {
			s.Release(c, slug)
		}
	}()
	main, base, err := s.mainCode(slug)
	if err != nil {
		return DraftRef{}, nil, err
	}
	if main != nil {
		main, _ = splitShared(main)
	}
	files := maps.Clone(main)
	if !fresh {
		if d, df, err := s.repo.Draft(actor, slug); err == nil {
			files, base = df, d.Base
			files, _ = splitShared(files)
		} else if !errors.Is(err, ErrNotFound) {
			return DraftRef{}, nil, err
		} else if main == nil {
			if files, err = s.repo.Loose(actor, slug); err != nil {
				return DraftRef{}, nil, err
			}
		}
	}
	if files == nil {
		files = scripthost.Files{}
	}
	for _, ch := range changes {
		if strings.HasPrefix(ch.Path, workspace.SharedUp) {
			return DraftRef{}, nil, fmt.Errorf("%w: %s is outside the skill; change files of shared/ with workspace_edit", ErrInvalid, ch.Path)
		}
		if err := cleanName(ch.Path); err != nil {
			return DraftRef{}, nil, err
		}
		if _, had := files[ch.Path]; !had && !ch.Delete {
			if err := workspace.CheckModulePath(ch.Path); err != nil {
				return DraftRef{}, nil, fmt.Errorf("%w: %w", ErrInvalid, err)
			}
		}
		src, exists := files[ch.Path]
		next, keep, err := changeFile(ch, src, exists)
		if err != nil {
			return DraftRef{}, nil, err
		}
		if keep {
			files[ch.Path] = next
		} else {
			delete(files, ch.Path)
		}
	}
	if main == nil {
		if _, _, err := s.repo.Draft(actor, slug); errors.Is(err, ErrNotFound) {
			code, cerr := s.repo.Compose(actor, files)
			if cerr != nil {
				return DraftRef{}, nil, cerr
			}
			nerr := s.newBinding(ctx, slug, code)
			if errors.Is(nerr, scripthost.ErrUnavailable) {
				return DraftRef{}, nil, nerr
			}
			if _, ok := errors.AsType[*BindingError](nerr); ok {
				_, _, problems, berr := s.CheckProblemsFor(ctx, slug, code)
				return DraftRef{}, problems, berr
			}
		}
	}
	d, err := s.repo.SaveDraft(actor, slug, base, files, msg, author)
	if err != nil {
		return DraftRef{}, s.Problems(ctx, files, err), err
	}
	_, code, err := s.repo.Draft(actor, slug)
	if err != nil {
		return DraftRef{}, nil, err
	}
	_, _, problems, _ = s.CheckProblemsFor(ctx, slug, code)
	return d, problems, nil
}

// newBinding describes a brand-new skill before its first draft is written, so a draft under a
// name the binding rule refuses is never created.
func (s *Service) newBinding(ctx context.Context, slug string, files scripthost.Files) error {
	valid := CheckFiles(files) == nil
	meta, fns, err := s.describe(ctx, files)
	switch {
	case errors.Is(err, scripthost.ErrUnavailable):
		return err
	case valid && err == nil:
		return s.checkBinding(ctx, slug, meta, fns)
	}
	return nil
}

// Working is the skill's own files in the caller's draft, or on main when there is none.
func (s *Service) Working(c Caller, slug string) (scripthost.Files, string, bool, error) {
	files, tree, draft, err := s.WorkingCode(c, slug)
	if err != nil {
		return nil, "", false, err
	}
	own, _ := splitShared(files)
	return own, tree, draft, nil
}

// WorkingCode is Working with the files of shared/ the skill loads: all that a check, a test or a run needs.
func (s *Service) WorkingCode(c Caller, slug string) (scripthost.Files, string, bool, error) {
	s.leases.Touch(ActorOf(c), slug)
	if d, files, err := s.repo.Draft(ActorOf(c), slug); err == nil {
		return files, d.Tree, true, nil
	} else if !errors.Is(err, ErrNotFound) {
		return nil, "", false, err
	}
	files, tree, err := s.repo.Code(slug, "")
	return files, tree, false, err
}

func (s *Service) Draft(c Caller, slug string) (DraftRef, scripthost.Files, error) {
	return s.repo.Draft(ActorOf(c), slug)
}

func (s *Service) Drafts(c Caller, slug string) ([]DraftRef, error) {
	all, err := s.repo.Drafts(slug)
	if err != nil || c.owner() {
		return all, err
	}
	actor := ActorOf(c)
	return slices.DeleteFunc(all, func(d DraftRef) bool { return d.Actor != actor }), nil
}

func (s *Service) DiscardDraft(c Caller, slug string) error {
	defer s.Release(c, slug)
	return s.repo.DeleteDraft(ActorOf(c), slug)
}

func (s *Service) DraftDiff(d DraftRef) ([]FileDiff, error) {
	_, tree, err := s.mainCode(d.Slug)
	if err != nil {
		return nil, err
	}
	return s.repo.DiffTrees(tree, d.Tree)
}

// SavedDiff is what one save changed: the draft against the skill's files as they were before it, of the version tree.
func (s *Service) SavedDiff(before string, d DraftRef) ([]FileDiff, error) {
	return s.repo.DiffTrees(before, d.Tree)
}

func (s *Service) TestFiles(ctx context.Context, slug string, files scripthost.Files) TestRun {
	run, _ := s.testFiles(ctx, slug, files)
	return run
}

// testFiles fails only when the scripts could not run, which says nothing about the tests.
func (s *Service) testFiles(ctx context.Context, slug string, files scripthost.Files) (TestRun, error) {
	run := TestRun{Results: []scripthost.TestOutcome{}, RanAt: s.now().Unix()}
	names := make([]string, 0)
	for n := range files {
		if isTestFile(files, n) {
			names = append(names, n)
		}
	}
	slices.Sort(names)
	arts := testArtifacts(slug)
	var apps []string
	if len(names) > 0 {
		apps = s.testApps(ctx, files)
	}
	app := ""
	if len(apps) > 0 {
		app = apps[0]
	}
	var drawn []scripthost.FnSpec
	if len(names) > 0 && hasWalletView(files) {
		if _, fns, err := s.Check(ctx, files); err == nil {
			drawn = walletViews(fns)
		}
	}
	for _, n := range names {
		devs := testDevices(files, apps)
		mods := testModulesOn(files, devs, app)
		mods["artifacts"] = arts
		if strings.Contains(files[n], "testWidget") || strings.Contains(files[n], "testPage") {
			mods["fit"] = fitModule()
		}
		data, done := s.testData()
		mods["db"] = data
		storage, cleared := s.testStorage()
		mods["storage"] = storage
		phone := testFiles(files)
		mods["files"] = filesModule(phone, []string{"*"}, testKeep(storage), 0)
		mods["http"] = testHTTPModule(files, phone)
		maps.Copy(mods, declareModules())
		mods["hooks"], mods["task"], mods["agent"] = testHooksModule(files), testTaskModule(files), testAgentModule()
		maps.Copy(mods, testCommModules(files))
		env := scripthost.Env{Modules: nameCalls(mods, true), Granted: []string{"*"}, Now: fixedTestClock, Limits: scripthost.Limits{Timeout: testTimeout}, Run: testRun(files, devs, app), Slug: slug}
		res, err := s.host.Test(ctx, files, n, env)
		if err == nil {
			run.Remarks = addRemarks(run.Remarks, s.testRemarks(ctx, slug, files, drawn, data))
		}
		done()
		cleared()
		for i := range res {
			res[i].Name = n + " › " + res[i].Name
		}
		run.Results = append(run.Results, res...)
		if err != nil {
			run.Error = truncate(n+": "+errtext.Of(err), 2000)
			if errors.Is(err, scripthost.ErrUnavailable) {
				return run, err
			}
			break
		}
	}
	run.Results = append(run.Results, s.tapeOutcomes(ctx, slug, files)...)
	return run, nil
}

// isTestFile picks the tests of a skill, *.test.ts(x), and in a widget module or a service also its test.ts(x).
func isTestFile(files scripthost.Files, n string) bool {
	if strings.HasPrefix(n, workspace.SharedUp) {
		return false
	}
	return strings.HasSuffix(n, ".test.ts") || strings.HasSuffix(n, ".test.tsx") || (isModule(files) || isService(files)) && (n == "test.ts" || n == "test.tsx")
}

func failedTests(r TestRun) []string {
	out := []string{}
	for _, t := range r.Results {
		if !t.OK {
			out = append(out, t.Name)
		}
	}
	if r.Error != "" {
		out = append(out, r.Error)
	}
	return out
}

func hasErrors(ps []CodeProblem) bool {
	return slices.ContainsFunc(ps, func(p CodeProblem) bool { return p.Severity == scripthost.SeverityError })
}

// failedTape is the tape of the last run of the skill that broke in the caller's work, unless a
// later run of the same function finished: the repair chat works inside the work of the run it repairs.
func (s *Service) failedTape(ctx context.Context, slug string) *Tape {
	w, ok := work.From(ctx)
	if !ok {
		return nil
	}
	run, ref := "", ""
	_ = s.records(ctx, w.ID, func(r trace.TraceRecord) bool {
		switch r.Kind {
		case TraceFailure:
			var f Failure
			if json.Unmarshal(r.Data, &f) == nil {
				if fs, _, err := ParseRef(f.Ref); err == nil && fs == slug {
					run, ref = f.Run, f.Ref
				}
			}
		case TraceTape:
			var info TapeInfo
			if run != "" && json.Unmarshal(r.Data, &info) == nil && info.Ref == ref && info.Run != run && !info.Failed && info.Stopped == "" {
				run, ref = "", ""
			}
		}
		return true
	})
	if run == "" {
		return nil
	}
	_, t, err := s.RunTape(ctx, w.ID, run)
	if err != nil {
		return nil
	}
	return t
}

func (s *Service) reviewDrafts(ctx context.Context) bool {
	return s.deps.ReviewDrafts != nil && s.deps.ReviewDrafts(ctx)
}

func (s *Service) autoPays(ctx context.Context) bool {
	return s.deps.AutoPays == nil || s.deps.AutoPays(ctx)
}

var harmlessCall = regexp.MustCompile(`\bharmless\b`)

// unmarksPayments finds what would let a payment through unseen: a function that no longer says it pays, or more code a
// paying skill calls harmless.
func (s *Service) unmarksPayments(ctx context.Context, slug string, files scripthost.Files, fns []scripthost.FnSpec) ([]string, error) {
	sk, err := s.Get(ctx, slug)
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	pays := false
	// A renamed function counts as the old one.
	renamed := slices.ContainsFunc(fns, func(f scripthost.FnSpec) bool {
		return f.Mutates && !slices.Contains(f.Risk, riskPays) && !slices.ContainsFunc(sk.Functions, func(o Function) bool { return o.Name == f.Name })
	})
	for _, o := range sk.Functions {
		if !slices.Contains(o.Risk, riskPays) {
			continue
		}
		pays = true
		i := slices.IndexFunc(fns, func(f scripthost.FnSpec) bool { return f.Name == o.Name })
		if i < 0 && renamed || i >= 0 && !slices.Contains(fns[i].Risk, riskPays) {
			out = append(out, o.Name+" no longer says that it pays")
		}
	}
	if !pays {
		return nil, nil
	}
	before, _, err := s.mainCode(slug)
	if err != nil {
		return nil, err
	}
	count := func(files scripthost.Files) (n int) {
		for p, src := range files {
			if isCode(p) && !isTest(p) {
				n += len(harmlessCall.FindAllStringIndex(src, -1))
			}
		}
		return n
	}
	if count(files) > count(before) {
		out = append(out, "more of a skill that pays is called harmless")
	}
	return out, nil
}

// widens says what a change asks for beyond what the owner approved. direct is false for a skill
// changed only through shared/: its functions that wait for the owner go on waiting and say nothing.
func (s *Service) widens(ctx context.Context, slug string, direct bool, files scripthost.Files, meta Meta, fns []scripthost.FnSpec) ([]string, error) {
	sk, err := s.Get(ctx, slug)
	if errors.Is(err, ErrNotFound) {
		return []string{"a new skill needs the owner's first approval"}, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	old := map[string]Function{}
	for _, f := range sk.Functions {
		old[f.Name] = f
		if f.Status != StatusApproved && direct {
			out = append(out, "function "+f.Name+" waits for the owner")
		}
	}
	for _, f := range fns {
		o, ok := old[f.Name]
		if ok && !direct && o.Status != StatusApproved {
			continue
		}
		switch {
		case !ok:
			out = append(out, "new function "+f.Name)
			continue
		case len(minus(f.Needs, o.ApprovedNeeds)) > 0:
			out = append(out, f.Name+" needs "+strings.Join(minus(f.Needs, o.ApprovedNeeds), ", "))
		}
		if r := minus(f.Risk, o.Risk); len(r) > 0 {
			out = append(out, f.Name+" gains the risk "+strings.Join(r, ", "))
		}
		if f.Mutates && !o.Mutates {
			out = append(out, f.Name+" now changes things")
		}
		if !sameJSON(f.Returns, o.Returns) {
			out = append(out, f.Name+" changes what it returns")
		}
		out = append(out, toolBreaks(o, &f)...)
	}
	out = append(out, goneTools(old, fns)...)
	if h := minus(meta.Hosts, sk.Meta.Hosts); len(h) > 0 {
		out = append(out, "new hosts "+strings.Join(h, ", "))
	}
	if n := minus(meta.Needs, sk.Meta.Needs); len(n) > 0 {
		out = append(out, "the skill needs "+strings.Join(n, ", "))
	}
	if meta.App != sk.Meta.App {
		out = append(out, "the skill's app changes")
	}
	if a := minus(meta.Apps, sk.Meta.Apps); len(a) > 0 {
		out = append(out, "the skill moves to "+strings.Join(a, ", "))
	}
	mainFiles, _, err := s.mainCode(slug)
	if err != nil {
		return nil, err
	}
	before, berr := s.host.Checks(ctx, mainFiles)
	after, aerr := s.host.Checks(ctx, files)
	if err := errors.Join(berr, aerr); errors.Is(err, scripthost.ErrUnavailable) {
		return nil, err
	}
	if unreadable := berr != nil || aerr != nil; unreadable {
		return append(out, "the checks could not be read"), nil
	}
	return append(out, Weakened(before, after)...), nil
}

func sameJSON(a, b json.RawMessage) bool {
	norm := func(r json.RawMessage) []byte {
		var v any
		if len(bytes.TrimSpace(r)) == 0 || json.Unmarshal(r, &v) != nil {
			return nil
		}
		out, _ := json.Marshal(v)
		return out
	}
	return bytes.Equal(norm(a), norm(b))
}
