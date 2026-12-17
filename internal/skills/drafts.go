package skills

import (
	"bytes"
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/chatref"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/trace"
	"github.com/popcan-app/popcan/internal/work"
)

var ErrStale = errors.New("skills: the skill changed on main since the draft started; save again with fresh")

const (
	ApplySelf     = "self"
	ApplyProposal = "proposal"

	ApplyApplied   = "applied"
	ApplyReverted  = "reverted"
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
	if len(src) > MaxFileBytes {
		return "", fmt.Errorf("%w: %s: the edited file is over %d bytes", ErrInvalid, path, MaxFileBytes)
	}
	return src, nil
}

type SkillApply struct {
	ID         string   `json:"id"`
	Slug       string   `json:"slug"`
	Actor      string   `json:"actor"`
	Caller     string   `json:"caller"`
	Kind       string   `json:"kind" enum:"self,proposal"`
	Status     string   `json:"status" enum:"applied,reverted,pending,taken,discarded"`
	FromTree   string   `json:"fromTree,omitempty"`
	ToTree     string   `json:"toTree"`
	Reasons    []string `json:"reasons"`
	Note       string   `json:"note,omitempty"`
	CreatedAt  int64    `json:"createdAt"`
	ResolvedAt int64    `json:"resolvedAt,omitempty"`
}

type ApplyResult struct {
	Applied    bool          `json:"applied"`
	Review     bool          `json:"review"`
	Apply      string        `json:"apply,omitempty"`
	TreeHash   string        `json:"treeHash"`
	Reasons    []string      `json:"reasons"`
	Problems   []CodeProblem `json:"problems,omitempty"`
	Failed     []string      `json:"failedTests,omitempty"`
	TypeCheck  string        `json:"typeCheck" enum:"on,unavailable" doc:"Whether type errors were checked (the TypeScript compiler is part of the server image)"`
	Regression string        `json:"regression,omitempty" doc:"The replay of the run that broke: passed, or how the new code left it"`
}

// Notices tell the owner about a change an agent applied on its own and about a draft that waits for them.
type Notices interface {
	SelfApplied(ctx context.Context, a SkillApply, diff []FileDiff)
	Proposed(ctx context.Context, a SkillApply, diff []FileDiff)
}

func (s *Service) SetNotices(n Notices) { s.notices = n }

func ActorOf(c Caller) string {
	if c.owner() {
		return "owner"
	}
	var b strings.Builder
	for _, r := range strings.ToLower(c.Kind + "-" + c.ID) {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	return truncate(strings.Trim(b.String(), "-"), 48)
}

func (s *Service) mainFiles(slug string) (scripthost.Files, string, error) {
	files, tree, err := s.repo.Files(slug, "")
	if errors.Is(err, ErrNotFound) {
		return nil, "", nil
	}
	return files, tree, err
}

func (s *Service) SaveDraft(ctx context.Context, c Caller, author, slug string, changes []FileChange, fresh bool, msg string) (DraftRef, []CodeProblem, error) {
	if err := s.notRenaming(); err != nil {
		return DraftRef{}, nil, err
	}
	if !ValidSlug(slug) || len(changes) == 0 || len(changes) > MaxSkillFiles*2 {
		return DraftRef{}, nil, ErrInvalid
	}
	actor := ActorOf(c)
	main, base, err := s.mainFiles(slug)
	if err != nil {
		return DraftRef{}, nil, err
	}
	files := maps.Clone(main)
	if !fresh {
		if d, df, err := s.repo.Draft(actor, slug); err == nil {
			files, base = df, d.Base
		} else if !errors.Is(err, ErrNotFound) {
			return DraftRef{}, nil, err
		}
	}
	if files == nil {
		files = scripthost.Files{}
	}
	for _, ch := range changes {
		if _, err := scripthost.CleanPath(ch.Path); err != nil {
			return DraftRef{}, nil, fmt.Errorf("%w: file name", ErrInvalid)
		}
		switch {
		case ch.Delete && (ch.Content != nil || len(ch.Edits) > 0), ch.Content != nil && len(ch.Edits) > 0:
			return DraftRef{}, nil, fmt.Errorf("%w: %s takes one of content, edits and delete", ErrInvalid, ch.Path)
		case ch.Delete:
			delete(files, ch.Path)
		case ch.Content != nil:
			files[ch.Path] = *ch.Content
		case len(ch.Edits) > 0:
			src, ok := files[ch.Path]
			if !ok {
				return DraftRef{}, nil, fmt.Errorf("%w: %s: edits need an existing file; send content for a new one", ErrInvalid, ch.Path)
			}
			if files[ch.Path], err = applyEdits(ch.Path, src, ch.Edits); err != nil {
				return DraftRef{}, nil, err
			}
		default:
			return DraftRef{}, nil, fmt.Errorf("%w: %s has neither content, edits nor delete", ErrInvalid, ch.Path)
		}
	}
	if main == nil {
		if _, _, err := s.repo.Draft(actor, slug); errors.Is(err, ErrNotFound) {
			nerr := s.newBinding(ctx, slug, files)
			if errors.Is(nerr, scripthost.ErrUnavailable) {
				return DraftRef{}, nil, nerr
			}
			if _, ok := errors.AsType[*BindingError](nerr); ok {
				_, _, problems, berr := s.CheckProblemsFor(ctx, slug, files)
				return DraftRef{}, problems, berr
			}
		}
	}
	d, err := s.repo.SaveDraft(actor, slug, base, files, msg, author)
	if err != nil {
		return DraftRef{}, s.Problems(ctx, files, err), err
	}
	_, _, problems, _ := s.CheckProblemsFor(ctx, slug, files)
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

// Working is the caller's draft of a skill, or main when there is none.
func (s *Service) Working(c Caller, slug string) (scripthost.Files, string, bool, error) {
	if d, files, err := s.repo.Draft(ActorOf(c), slug); err == nil {
		return files, d.Tree, true, nil
	} else if !errors.Is(err, ErrNotFound) {
		return nil, "", false, err
	}
	files, tree, err := s.repo.Files(slug, "")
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
	return s.repo.DeleteDraft(ActorOf(c), slug)
}

func (s *Service) DraftDiff(d DraftRef) ([]FileDiff, error) {
	_, tree, err := s.mainFiles(d.Slug)
	if err != nil {
		return nil, err
	}
	return s.repo.DiffTrees(tree, d.Tree)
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
		if strings.HasSuffix(n, ".test.ts") {
			names = append(names, n)
		}
	}
	slices.Sort(names)
	arts := testArtifacts(slug)
	for _, n := range names {
		mods := testModules(files)
		mods["artifacts"] = arts
		data, done := testData()
		mods["db"] = data
		maps.Copy(mods, testCommModules(files))
		env := scripthost.Env{Modules: mods, Granted: []string{"*"}, Now: fixedTestClock, Limits: scripthost.Limits{Timeout: testTimeout}, Run: testRun(files)}
		res, err := s.host.Test(ctx, files, n, env)
		done()
		for i := range res {
			res[i].Name = n + " › " + res[i].Name
		}
		run.Results = append(run.Results, res...)
		if err != nil {
			run.Error = truncate(n+": "+err.Error(), 2000)
			if errors.Is(err, scripthost.ErrUnavailable) {
				return run, err
			}
			break
		}
	}
	run.Results = append(run.Results, s.tapeOutcomes(ctx, slug, files)...)
	return run, nil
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

// ApplyDraft puts the caller's draft on main. It applies on its own and stays approved when it widens
// nothing and weakens no check (workspace AUTOMATION-PLAN §0.2, §0.5); otherwise the owner gets a card.
func (s *Service) ApplyDraft(ctx context.Context, c Caller, label, slug, note string) (ApplyResult, error) {
	if err := s.notRenaming(); err != nil {
		return ApplyResult{}, err
	}
	actor := ActorOf(c)
	d, files, err := s.repo.Draft(actor, slug)
	if err != nil {
		return ApplyResult{}, err
	}
	_, mainTree, err := s.mainFiles(slug)
	if err != nil {
		return ApplyResult{}, err
	}
	if mainTree != d.Base {
		return ApplyResult{}, ErrStale
	}
	res := ApplyResult{TreeHash: d.Tree, Reasons: []string{}, TypeCheck: s.TypeCheck()}
	meta, fns, problems, cerr := s.CheckProblemsFor(ctx, slug, files)
	if errors.Is(cerr, scripthost.ErrUnavailable) {
		return ApplyResult{}, cerr
	}
	if broken := cerr != nil || hasErrors(problems); broken {
		res.Problems, res.Reasons = problems, []string{"the check found errors"}
		return res, nil
	}
	if failed := failedTests(s.TestFiles(ctx, slug, files)); len(failed) > 0 {
		res.Failed, res.Reasons = failed, []string{"tests failed"}
		return res, nil
	}
	if t := s.failedTape(ctx, slug); t != nil {
		r := s.Regression(ctx, files, t)
		res.Regression = "passed"
		if !r.OK {
			res.Regression = cmp.Or(r.Diverged, r.Error)
			res.Reasons = []string{"the new code does not replay the run that broke up to where it broke"}
			return res, nil
		}
	}
	reasons, err := s.widens(ctx, slug, files, meta, fns)
	if err != nil {
		return ApplyResult{}, err
	}
	note = truncate(strings.TrimSpace(note), 500)
	unmarked, err := s.unmarksPayments(ctx, slug, files, fns)
	if err != nil {
		return ApplyResult{}, err
	}
	reasons = append(reasons, unmarked...)
	if chatref.Client(ctx) != "" {
		reasons = append(reasons, "an API client asked for this change")
	}
	if len(reasons) > 0 && (s.reviewDrafts(ctx) || len(unmarked) > 0 && !s.autoPays(ctx) || !c.covers(meta, fns)) {
		res.Review, res.Reasons = true, reasons
		res.Apply, err = s.propose(ctx, d, label, note, reasons)
		return res, err
	}
	res.Applied = true
	res.Apply, err = s.selfApply(ctx, d, files, meta, fns, label, note)
	return res, err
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
	before, _, err := s.mainFiles(slug)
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

func (s *Service) widens(ctx context.Context, slug string, files scripthost.Files, meta Meta, fns []scripthost.FnSpec) ([]string, error) {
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
		if f.Status != StatusApproved {
			out = append(out, "function "+f.Name+" waits for the owner")
		}
	}
	for _, f := range fns {
		o, ok := old[f.Name]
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
	}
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
	mainFiles, _, err := s.mainFiles(slug)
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

func (s *Service) selfApply(ctx context.Context, d DraftRef, files scripthost.Files, meta Meta, fns []scripthost.FnSpec, label, note string) (string, error) {
	s.mu.Lock()
	sk, err := s.Get(ctx, d.Slug)
	if errors.Is(err, ErrNotFound) && d.Base == "" {
		err = nil
	}
	if err != nil || sk.TreeHash != d.Base {
		s.mu.Unlock()
		return "", ErrStale
	}
	approvals, err := s.q.ListSkillApprovals(ctx, d.Slug)
	if err != nil {
		s.mu.Unlock()
		return "", ErrStorage
	}
	after, err := s.store(ctx, d.Slug, files, meta, fns, d.Message, d.Author)
	if err != nil {
		s.mu.Unlock()
		return "", err
	}
	names := make([]string, 0, len(after.Functions))
	for _, f := range after.Functions {
		names = append(names, f.Name)
	}
	hosts, _ := json.Marshal(after.Meta.Hosts)
	list, _ := json.Marshal(names)
	if err := s.q.ApproveSkillFunctions(ctx, db.ApproveSkillFunctionsParams{Slug: d.Slug, Names: string(list), TreeHash: after.TreeHash, Hosts: string(hosts), ApprovedAt: s.now().Unix()}); err != nil {
		s.mu.Unlock()
		return "", ErrStorage
	}
	prev, _ := json.Marshal(approvals)
	a := SkillApply{ID: ids.New("sap_"), Slug: d.Slug, Actor: d.Actor, Caller: truncate(label, 80), Kind: ApplySelf, Status: ApplyApplied, FromTree: d.Base, ToTree: after.TreeHash, Reasons: []string{}, Note: note, CreatedAt: s.now().Unix()}
	err = s.insertApply(ctx, a, string(prev))
	s.mu.Unlock()
	if err != nil {
		return "", err
	}
	_ = s.repo.DeleteDraft(d.Actor, d.Slug)
	if s.notices != nil {
		diff, _ := s.repo.DiffTrees(a.FromTree, a.ToTree)
		s.notices.SelfApplied(context.WithoutCancel(ctx), a, diff)
	}
	return a.ID, nil
}

func (s *Service) propose(ctx context.Context, d DraftRef, label, note string, reasons []string) (string, error) {
	if p, err := s.q.PendingSkillProposal(ctx, db.PendingSkillProposalParams{Slug: d.Slug, Actor: d.Actor, ToTree: d.Tree}); err == nil {
		return p.ID, nil
	}
	a := SkillApply{ID: ids.New("sap_"), Slug: d.Slug, Actor: d.Actor, Caller: truncate(label, 80), Kind: ApplyProposal, Status: ApplyPending, FromTree: d.Base, ToTree: d.Tree, Reasons: reasons, Note: note, CreatedAt: s.now().Unix()}
	if err := s.insertApply(ctx, a, "[]"); err != nil {
		return "", err
	}
	if s.notices != nil {
		diff, _ := s.repo.DiffTrees(a.FromTree, a.ToTree)
		s.notices.Proposed(context.WithoutCancel(ctx), a, diff)
	}
	return a.ID, nil
}

func (s *Service) insertApply(ctx context.Context, a SkillApply, approvals string) error {
	reasons, _ := json.Marshal(a.Reasons)
	if err := s.q.InsertSkillApply(ctx, db.InsertSkillApplyParams{
		ID: a.ID, Slug: a.Slug, Actor: a.Actor, Caller: a.Caller, Kind: a.Kind, Status: a.Status, FromTree: a.FromTree, ToTree: a.ToTree,
		Approvals: approvals, Reasons: string(reasons), Note: a.Note, CreatedAt: a.CreatedAt,
	}); err != nil {
		return ErrStorage
	}
	_ = s.q.PruneSkillApplies(ctx, MaxApplies)
	return nil
}

func applyOf(r db.SkillApply) SkillApply {
	return SkillApply{ID: r.ID, Slug: r.Slug, Actor: r.Actor, Caller: r.Caller, Kind: r.Kind, Status: r.Status, FromTree: r.FromTree, ToTree: r.ToTree, Reasons: decodeList(r.Reasons), Note: r.Note, CreatedAt: r.CreatedAt, ResolvedAt: r.ResolvedAt}
}

func (s *Service) Applies(ctx context.Context, slug string, limit int) ([]SkillApply, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.q.ListSkillApplies(ctx, db.ListSkillAppliesParams{Slug: slug, Lim: int64(limit)})
	if err != nil {
		return nil, ErrStorage
	}
	out := make([]SkillApply, 0, len(rows))
	for _, r := range rows {
		out = append(out, applyOf(r))
	}
	return out, nil
}

func (s *Service) apply(ctx context.Context, id, kind, status string) (db.SkillApply, error) {
	r, err := s.q.GetSkillApply(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return db.SkillApply{}, ErrNotFound
	}
	if err != nil {
		return db.SkillApply{}, ErrStorage
	}
	if r.Kind != kind || r.Status != status {
		return db.SkillApply{}, ErrChanged
	}
	return r, nil
}

func (s *Service) resolve(ctx context.Context, id, was, status string) error {
	n, err := s.q.ResolveSkillApply(ctx, db.ResolveSkillApplyParams{Status: status, ResolvedAt: s.now().Unix(), ID: id, Was: was})
	if err != nil {
		return ErrStorage
	}
	if n != 1 {
		return ErrChanged
	}
	return nil
}

// Revert returns a skill to the approved version a self-applied change replaced, approvals included.
func (s *Service) Revert(ctx context.Context, id string) (Skill, error) {
	r, err := s.apply(ctx, id, ApplySelf, ApplyApplied)
	if err != nil {
		return Skill{}, err
	}
	files, err := s.repo.TreeFiles(r.FromTree)
	if err != nil {
		return Skill{}, err
	}
	fromMeta, fromFns, err := s.Check(ctx, files)
	if err != nil {
		return Skill{}, err
	}
	files, added, err := s.withBoundApp(ctx, r.Slug, files)
	if err != nil {
		return Skill{}, err
	}
	meta, fns := fromMeta, fromFns
	if added {
		if meta, fns, err = s.Check(ctx, files); err != nil {
			return Skill{}, err
		}
	}
	var prev []db.SkillApproval
	if json.Unmarshal([]byte(r.Approvals), &prev) != nil {
		return Skill{}, ErrStorage
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if sk, err := s.Get(ctx, r.Slug); err != nil || sk.TreeHash != r.ToTree {
		return Skill{}, ErrChanged
	}
	stored, err := s.store(ctx, r.Slug, files, meta, fns, "Revert the change "+r.Caller+" applied", "Owner")
	if err != nil {
		return Skill{}, err
	}
	if err := s.q.DeleteSkillApprovals(ctx, r.Slug); err != nil {
		return Skill{}, ErrStorage
	}
	for _, a := range prev {
		a.Slug = r.Slug
		if added && a.TreeHash == r.FromTree {
			i := slices.IndexFunc(fromFns, func(f scripthost.FnSpec) bool { return f.Name == a.Name })
			if i < 0 || !slices.Contains(runApps(fromMeta, fromFns[i].Needs), meta.App) {
				continue
			}
			a.TreeHash = stored.TreeHash
		}
		if err := s.q.RestoreSkillApproval(ctx, db.RestoreSkillApprovalParams(a)); err != nil {
			return Skill{}, ErrStorage
		}
	}
	if err := s.resolve(ctx, id, ApplyApplied, ApplyReverted); err != nil {
		return Skill{}, err
	}
	return s.Get(ctx, r.Slug)
}

// TakeDraft puts a proposed draft on main for the owner's usual review: its functions wait for approval.
func (s *Service) TakeDraft(ctx context.Context, id string) (Skill, error) {
	r, err := s.apply(ctx, id, ApplyProposal, ApplyPending)
	if err != nil {
		return Skill{}, err
	}
	d, files, err := s.repo.Draft(r.Actor, r.Slug)
	if err != nil || d.Tree != r.ToTree {
		return Skill{}, ErrChanged
	}
	meta, fns, err := s.Check(ctx, files)
	if err != nil {
		return Skill{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sk, err := s.store(ctx, r.Slug, files, meta, fns, d.Message, d.Author)
	if err != nil {
		return Skill{}, err
	}
	if err := s.resolve(ctx, id, ApplyPending, ApplyTaken); err != nil {
		return Skill{}, err
	}
	_ = s.repo.DeleteDraft(r.Actor, r.Slug)
	return sk, nil
}

func (s *Service) DiscardProposal(ctx context.Context, id string) error {
	r, err := s.apply(ctx, id, ApplyProposal, ApplyPending)
	if err != nil {
		return err
	}
	if err := s.resolve(ctx, id, ApplyPending, ApplyDiscarded); err != nil {
		return err
	}
	if d, _, err := s.repo.Draft(r.Actor, r.Slug); err == nil && d.Tree == r.ToTree {
		return s.repo.DeleteDraft(r.Actor, r.Slug)
	}
	return nil
}
