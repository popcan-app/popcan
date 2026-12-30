package skills

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/agentpolicy"
	"github.com/popcan-app/popcan/internal/chatref"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/workspace"
)

const (
	// MaxSteeringPatch is how much of a diff of instructions and dependencies one card shows whole.
	MaxSteeringPatch = 6000

	landTries = 4
)

// applyChanges is what a change of main was, kept to show it, take it and revert it exactly.
type applyChanges struct {
	Scope   string        `json:"scope"`
	From    string        `json:"from"`
	To      string        `json:"to"`
	Key     string        `json:"key"`
	Modules []applyModule `json:"modules"`
	Paths   []string      `json:"paths"`
	By      Maker         `json:"by,omitzero"`
	Offline []string      `json:"offline,omitempty"`
	Added   []SkillRight  `json:"added,omitempty"`
	Kept    []SkillRight  `json:"kept,omitempty"`
	// Undone are the published pages the owner was told go offline when they take the change back.
	Undone []string `json:"undone,omitempty"`
}

type applyModule struct {
	Slug      string             `json:"slug"`
	From      string             `json:"from"`
	To        string             `json:"to"`
	Approvals []db.SkillApproval `json:"approvals"`
}

// landedModule is a skill a landing changes, read as it will be on main.
type landedModule struct {
	ModuleChange
	files     scripthost.Files
	meta      Meta
	fns       []scripthost.FnSpec
	approvals []db.SkillApproval
	// direct is whether the change touches the skill itself and not only files of shared/ it loads.
	direct bool
}

// approved lists the functions a change its author may land leaves approved. Nobody looked at a
// skill it changes only through shared/, so what waited there still does.
func (m landedModule) approved() []string {
	names := []string{}
	for _, f := range m.fns {
		if m.direct || slices.ContainsFunc(m.approvals, func(a db.SkillApproval) bool { return a.Name == f.Name && a.TreeHash == m.From }) {
			names = append(names, f.Name)
		}
	}
	return names
}

func slugsOf(mods []landedModule) []string {
	out := make([]string, 0, len(mods))
	for _, m := range mods {
		out = append(out, m.Slug)
	}
	return out
}

// landing retries f while main keeps moving under it.
func landing(f func() error) error {
	for range landTries {
		if err := f(); !errors.Is(err, ErrMoved) {
			return err
		}
	}
	return ErrChanged
}

// modules reads every skill a landing changes; always is one that counts even when it stays the same.
func (s *Service) landedModules(ctx context.Context, l Landing, always ...string) ([]landedModule, error) {
	changes, err := s.repo.Affected(l, always...)
	if err != nil {
		return nil, err
	}
	out := make([]landedModule, 0, len(changes))
	for _, ch := range changes {
		m := landedModule{ModuleChange: ch, direct: slices.Contains(always, ch.Slug) || slices.ContainsFunc(l.Paths, func(p string) bool { return strings.HasPrefix(p, ch.Dir+"/") })}
		if m.approvals, err = s.q.ListSkillApprovals(ctx, ch.Slug); err != nil {
			return nil, ErrStorage
		}
		if ch.To != "" {
			if m.files, err = s.repo.TreeFiles(ch.To); err != nil {
				return nil, err
			}
		}
		out = append(out, m)
	}
	return out, nil
}

// put commits a landing and stores its skills. The caller holds s.mu.
func (s *Service) put(ctx context.Context, l Landing, mods []landedModule, msg, author string) error {
	for _, m := range mods {
		if m.To == "" {
			return bindErr("a change may not remove the skill %s; delete it instead", m.Slug)
		}
		if err := s.checkBinding(ctx, m.Slug, m.meta, m.fns); err != nil {
			return err
		}
		now, err := s.q.ListSkillApprovals(ctx, m.Slug)
		if err != nil {
			return ErrStorage
		}
		if !reflect.DeepEqual(now, m.approvals) {
			return ErrMoved
		}
	}
	commit, err := s.repo.Land(l, msg, author)
	if err != nil {
		return err
	}
	for _, m := range mods {
		if _, err := s.q.GetSkill(ctx, m.Slug); errors.Is(err, sql.ErrNoRows) {
			if err := s.purge(ctx, m.Slug); err != nil {
				return err
			}
		}
		if err := s.index(ctx, m.Slug, m.To, commit, m.meta, m.fns); err != nil {
			return err
		}
	}
	return nil
}

// place moves a new skill of an app to the app's folder once its code told the app.
func (s *Service) place(l Landing, mods []landedModule) (Landing, error) {
	var err error
	for _, m := range mods {
		if m.meta.App == "" || m.meta.Service != nil || AppSlug(m.meta.App) != m.Slug {
			continue
		}
		s.repo.SetApp(m.Slug, m.meta.App)
		if l, err = s.repo.Relocate(l, m.Slug); err != nil {
			return l, err
		}
	}
	return l, nil
}

// putBack lands a change the owner decided on: its skills must describe, and wait for approval
// where their code is not what was approved.
func (s *Service) putBack(ctx context.Context, l Landing, msg, author string, check func(mods []landedModule) error, after func(mods []landedModule) error) error {
	mods, err := s.landedModules(ctx, l, "")
	if err != nil {
		return err
	}
	for i := range mods {
		if mods[i].To == "" {
			continue
		}
		if mods[i].meta, mods[i].fns, err = s.Check(ctx, mods[i].files); err != nil {
			return err
		}
	}
	if l, err = s.place(l, mods); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := check(mods); err != nil {
		return err
	}
	if err := s.put(ctx, l, mods, msg, author); err != nil {
		return err
	}
	return after(mods)
}

// ApplyDraft puts the caller's draft of a skill on main, with the files of shared/ it loads. It
// applies on its own and stays approved when it widens nothing and weakens no check (workspace
// AUTOMATION-PLAN §0.2, §0.5); otherwise the owner gets a card. What main got since the draft
// started is merged in first, and it is the merged code that is checked and tested.
func (s *Service) ApplyDraft(ctx context.Context, c Caller, label, slug, note string) (ApplyResult, error) {
	if !ValidSlug(slug) {
		return ApplyResult{}, ErrInvalid
	}
	if _, _, err := s.repo.Draft(ActorOf(c), slug); err != nil {
		return ApplyResult{}, err
	}
	return s.applyDraft(ctx, c, label, slug, note)
}

// ApplyWorkspace is ApplyDraft for everything the caller's draft changes.
func (s *Service) ApplyWorkspace(ctx context.Context, c Caller, label, note string) (ApplyResult, error) {
	return s.applyDraft(ctx, c, label, "", note)
}

func (s *Service) applyDraft(ctx context.Context, c Caller, label, slug, note string) (ApplyResult, error) {
	var res ApplyResult
	err := landing(func() (err error) {
		res, err = s.tryApply(ctx, c, label, slug, truncate(strings.TrimSpace(note), 500))
		return err
	})
	if err != nil {
		return ApplyResult{}, err
	}
	return res, nil
}

func rootPath(dir, file string) string {
	if rest, ok := strings.CutPrefix(file, workspace.SharedUp); ok {
		return workspace.Shared + "/" + rest
	}
	return path.Join(dir, file)
}

func (s *Service) tryApply(ctx context.Context, c Caller, label, slug, note string) (ApplyResult, error) {
	actor := ActorOf(c)
	l, err := s.repo.DraftLanding(actor, slug)
	if err != nil {
		return ApplyResult{}, err
	}
	l.Message = s.titled(actor, l.Message)
	if slug == "" && len(l.Paths) == 0 {
		return ApplyResult{}, ErrNotFound
	}
	mods, err := s.landedModules(ctx, l, slug)
	if err != nil {
		return ApplyResult{}, err
	}
	for _, m := range mods {
		if m.direct {
			if err := s.Hold(ctx, c, label, m.Slug); err != nil {
				return ApplyResult{}, err
			}
		}
	}
	res := ApplyResult{Reasons: []string{}, TypeCheck: s.TypeCheck(), Modules: slugsOf(mods), Paths: l.Paths}
	if p := planFile(l.Paths); p != "" && !c.owner() {
		res.Reasons = []string{p + " " + keepServerFile}
		return res, nil
	}
	if slug != "" {
		res.TreeHash = mods[slices.Index(res.Modules, slug)].To
	}
	alone := len(mods) == 1 && slug != ""
	if err := s.gateLanding(ctx, l, mods, alone, &res); err != nil || len(res.Reasons) > 0 {
		return res, err
	}
	written, err := s.landedTasks(l)
	if err != nil {
		return res, err
	}
	if ps := taskLimits(written); len(ps) > 0 && !c.owner() {
		res.Problems, res.Reasons = ps, []string{"the check found errors"}
		return res, nil
	}
	reasons, forced, err := s.landingReasons(ctx, c, l, mods, alone)
	if err != nil {
		return ApplyResult{}, err
	}
	if started := hookReasons(written); len(started) > 0 && !c.owner() {
		reasons, forced = append(started, reasons...), true
	}
	offline, err := s.withdrawn(ctx, l)
	if err != nil {
		return ApplyResult{}, err
	}
	level := agentpolicy.Go
	if len(offline) > 0 && !c.owner() {
		if level = s.deletes(ctx); level == agentpolicy.Refuse {
			res.Reasons = []string{"the owner does not let agents delete, and this change " + takesOffline(offline) + "; keep the file"}
			return res, nil
		}
	}
	if level == agentpolicy.AskOwner {
		reasons, forced = append([]string{takesOffline(offline)}, reasons...), true
	}
	if l, err = s.place(l, mods); err != nil {
		return ApplyResult{}, err
	}
	res.Paths = l.Paths
	a := SkillApply{
		ID: ids.New("sap_"), Actor: actor, Caller: truncate(label, 80), Kind: ApplySelf, Status: ApplyApplied,
		Reasons: []string{}, Note: note, CreatedAt: s.now().Unix(), Modules: res.Modules, Paths: l.Paths, Offline: offline, by: makerOf(c, label),
	}
	if a.Added, a.Kept, err = s.rights(ctx, mods); err != nil {
		return ApplyResult{}, err
	}
	covered := !slices.ContainsFunc(mods, func(m landedModule) bool { return !c.covers(m.meta, m.fns) })
	if len(reasons) > 0 && (forced || s.reviewDrafts(ctx) || !covered) {
		if res.Problems, err = s.unreadable(l); err != nil || len(res.Problems) > 0 {
			res.Reasons = []string{"the owner cannot read the change on one card"}
			return res, err
		}
		a.Kind, a.Status, a.Reasons = ApplyProposal, ApplyPending, reasons
		res.Review, res.Reasons = true, reasons
		res.Apply, err = s.propose(ctx, a, l, slug, mods)
	} else {
		if !c.owner() && len(reasons) > 0 {
			a.Reasons = reasons
		}
		res.Applied = true
		res.Apply, err = s.selfApply(ctx, a, l, slug, mods)
	}
	if err == nil {
		for _, m := range mods {
			s.leases.End(m.Slug, actor)
		}
	}
	return res, err
}

// checkLanding checks and tests the skills and the other files of a landing. What stops it goes to
// res; an error says only that the checks could not run.
func (s *Service) checkLanding(ctx context.Context, l Landing, mods []landedModule, alone bool, res *ApplyResult) error {
	var problems []CodeProblem
	broken := false
	for i := range mods {
		m := &mods[i]
		if m.To == "" {
			return bindErr("a change may not remove the skill %s; only the owner deletes skills", m.Slug)
		}
		var (
			ps  []CodeProblem
			err error
		)
		if m.meta, m.fns, ps, err = s.CheckProblemsFor(ctx, m.Slug, m.files); errors.Is(err, scripthost.ErrUnavailable) {
			return err
		}
		if err == nil {
			ps = append(ps, misplaced(m.Dir, m.meta)...)
		}
		if err != nil || hasErrors(ps) {
			broken = true
			problems = append(problems, at(m.Dir, ps, alone)...)
		}
	}
	others, err := s.checkOthers(ctx, l)
	if err != nil {
		return err
	}
	lints, err := s.lintShared(ctx, l)
	if err != nil {
		return err
	}
	problems = append(problems, others...)
	problems = append(problems, lints...)
	pages, wrong, err := s.checkPrograms(ctx, l)
	if err != nil {
		return err
	}
	res.Programs = pages
	problems = append(problems, wrong...)
	if broken || len(others) > 0 || len(lints) > 0 || hasErrors(wrong) {
		for i := range problems {
			problems[i].ID = "p" + strconv.Itoa(i+1)
		}
		res.Problems, res.Reasons = problems, []string{"the check found errors"}
		return nil
	}
	failed, err := s.testShared(ctx, l)
	if err != nil {
		return err
	}
	for _, m := range mods {
		run, err := s.testFiles(ctx, m.Slug, m.files)
		if err != nil {
			return err
		}
		if m.meta.Service != nil && len(run.Results) == 0 && run.Error == "" {
			run.Error = "its test files hold no test"
		}
		for _, name := range failedTests(run) {
			if !alone {
				name = m.Dir + "/" + name
			}
			failed = append(failed, name)
		}
	}
	if len(failed) > 0 {
		res.Failed, res.Reasons = failed, []string{"tests failed"}
		return nil
	}
	return nil
}

// repeats replays the run that broke last: a mend has to follow it up to where it broke.
func (s *Service) repeats(ctx context.Context, mods []landedModule, res *ApplyResult) {
	if len(res.Reasons) > 0 {
		return
	}
	for _, m := range mods {
		t := s.failedTape(ctx, m.Slug)
		if t == nil {
			continue
		}
		r := s.Regression(ctx, m.files, t)
		res.Regression = "passed"
		if !r.OK {
			res.Regression = cmp.Or(r.Diverged, r.Error)
			res.Reasons = []string{"the new code does not replay the run that broke up to where it broke"}
			return
		}
	}
}

// gateLanding is checkLanding and, for a skill whose last run broke, a replay of that run.
func (s *Service) gateLanding(ctx context.Context, l Landing, mods []landedModule, alone bool, res *ApplyResult) error {
	if err := s.checkLanding(ctx, l, mods, alone, res); err != nil {
		return err
	}
	s.repeats(ctx, mods, res)
	return nil
}

func at(dir string, ps []CodeProblem, alone bool) []CodeProblem {
	if alone {
		return ps
	}
	ps = slices.Clone(ps)
	for i := range ps {
		ps[i].File = rootPath(dir, ps[i].File)
	}
	return ps
}

// checkOthers reads the changed files that are in no skill.
func (s *Service) checkOthers(ctx context.Context, l Landing) ([]CodeProblem, error) {
	var out []scripthost.Problem
	for _, p := range l.Paths {
		if _, _, in := workspace.Split(p); in || p == workspace.Ignore {
			continue
		}
		src, ok, err := s.repo.TreeText(l.To, p)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		if he, hidden := errors.AsType[*HiddenError](hiddenIn(scripthost.Files{p: src})); hidden && !ownServerFile(p) {
			out = append(out, he.Problems...)
		}
		bad := func(msg string) {
			out = append(out, scripthost.Problem{File: p, Line: 1, Column: 1, Severity: scripthost.SeverityError, Message: msg})
		}
		segs := strings.Split(p, "/")
		switch {
		case inServer(p):
			if why := s.checkServerFile(ctx, p, src); why != "" {
				bad(why)
			}
		case p == workspace.Manifest:
			var m map[string]json.RawMessage
			if json.Unmarshal([]byte(src), &m) != nil {
				bad("package.json must be a JSON object")
			}
		case len(segs) == 3 && segs[0] == workspace.Tasks && segs[2] == workspace.TaskFile:
			if _, err := workspace.ParseTask(src); err != nil {
				bad(strings.TrimPrefix(err.Error(), "workspace: "))
			}
		}
	}
	return numbered(out), nil
}

// landingReasons says why a landing needs the owner. forced is set for changes the rights the skills
// ask for do not cover: instructions and dependencies steer more than one skill. So are a payment that would go unseen,
// a declaration that widens and whatever an API client asked for.
func (s *Service) landingReasons(ctx context.Context, c Caller, l Landing, mods []landedModule, alone bool) (reasons []string, forced bool, err error) {
	for _, m := range mods {
		why, err := s.widens(ctx, m.Slug, m.direct, m.files, m.meta, m.fns)
		if err != nil {
			return nil, false, err
		}
		unmarked, err := s.unmarksPayments(ctx, m.Slug, m.files, m.fns)
		if err != nil {
			return nil, false, err
		}
		declared, err := s.widensDeclared(ctx, m.Slug, m.meta.declared())
		if err != nil {
			return nil, false, err
		}
		promised, err := s.service(ctx, m)
		if err != nil {
			return nil, false, err
		}
		forced = forced || promised && len(why) > 0 && !c.owner() || len(unmarked) > 0 && !s.autoPays(ctx) || len(declared) > 0 && !c.owner()
		for _, r := range slices.Concat(why, unmarked, declared) {
			if !alone {
				r = m.Slug + ": " + r
			}
			reasons = append(reasons, r)
		}
	}
	if c.owner() {
		return reasons, forced, nil
	}
	if c.Kind == restoredKind {
		reasons, forced = append(reasons, restoredReason), true
	}
	if chatref.Client(ctx) != "" {
		reasons, forced = append(reasons, "an API client asked for this change"), true
	}
	if ev := chatref.Event(ctx); ev != "" {
		reasons, forced = append(reasons, "a chat that an event ("+ev+") started asked for this change"), true
	}
	for _, p := range l.Paths {
		switch {
		case p == workspace.Manifest:
			reasons, forced = append(reasons, "changes package.json"), forced || !c.all()
		case workspace.Instructions(p):
			reasons, forced = append(reasons, "changes the instructions in "+p), forced || !c.all()
		}
	}
	if len(reasons) > 40 {
		reasons = append(reasons[:40], strconv.Itoa(len(reasons)-40)+" more")
	}
	return reasons, forced, nil
}

// unreadable refuses a proposal whose instructions and dependencies do not fit the owner's card. They
// are in force once the owner accepts them, so the owner has to see all of them there.
func (s *Service) unreadable(l Landing) ([]CodeProblem, error) {
	if !slices.ContainsFunc(l.Paths, workspace.Steers) {
		return nil, nil
	}
	diff, err := s.repo.DiffTrees(l.From, l.To)
	if err != nil {
		return nil, err
	}
	size, last := 0, ""
	for _, f := range diff {
		if workspace.Steers(f.Path) {
			size, last = size+utf8.RuneCountInString(f.Patch), f.Path
		}
	}
	if size <= MaxSteeringPatch {
		return nil, nil
	}
	return numbered([]scripthost.Problem{{File: last, Line: 1, Column: 1, Severity: scripthost.SeverityError, Message: fmt.Sprintf("the owner reads a change of instructions or package.json on a card of %d characters and this one has %d; land it in smaller parts", MaxSteeringPatch, size)}}), nil
}

// all says whether the caller holds every right a skill can ask for.
func (c Caller) all() bool {
	return c.owner() || c.Allow != nil && !slices.ContainsFunc(append([]string{"apps:*"}, Needs...), func(n string) bool { return !c.Allow(n) })
}

func (s *Service) changesOf(l Landing, scope string, mods []landedModule) applyChanges {
	ch := applyChanges{Scope: scope, From: l.From, To: l.To, Key: l.Key, Paths: l.Paths, Modules: []applyModule{}}
	for _, m := range mods {
		approvals := m.approvals
		if approvals == nil {
			approvals = []db.SkillApproval{}
		}
		ch.Modules = append(ch.Modules, applyModule{Slug: m.Slug, From: m.From, To: m.To, Approvals: approvals})
	}
	return ch
}

// name gives an apply the skill it is of, when it is of one, and the versions that stand for it.
func (a *SkillApply) name(l Landing, scope string, mods []landedModule) {
	a.FromTree, a.ToTree = l.From, l.Key
	a.Adds = slices.ContainsFunc(mods, func(m landedModule) bool { return m.From == "" })
	if scope != "" && len(mods) == 1 {
		a.Slug, a.FromTree, a.ToTree = mods[0].Slug, mods[0].From, mods[0].To
	}
}

func (s *Service) diffOf(a SkillApply, l Landing) []FileDiff {
	from, to := a.FromTree, a.ToTree
	if a.Slug == "" {
		from, to = l.From, l.To
	}
	diff, _ := s.repo.DiffTrees(from, to)
	return diff
}

func (s *Service) selfApply(ctx context.Context, a SkillApply, l Landing, scope string, mods []landedModule) (string, error) {
	a.name(l, scope, mods)
	defer s.declaredChanged(ctx)
	err := func() error {
		s.mu.Lock()
		defer s.mu.Unlock()
		if err := s.put(ctx, l, mods, l.Message, l.Author); err != nil {
			return err
		}
		for _, m := range mods {
			names := m.approved()
			hosts, _ := json.Marshal(m.meta.Hosts)
			list, _ := json.Marshal(names)
			if err := s.q.ApproveSkillFunctions(ctx, db.ApproveSkillFunctionsParams{Slug: m.Slug, Names: string(list), TreeHash: m.To, Hosts: string(hosts), ApprovedAt: s.now().Unix(), Declared: m.meta.declared().Encode()}); err != nil {
				return ErrStorage
			}
		}
		return s.insertApply(ctx, a, s.changesOf(l, scope, mods))
	}()
	if err != nil {
		return "", err
	}
	_ = s.repo.LandedDraft(a.Actor, scope, l.Paths)
	s.overtake(ctx, a, scope)
	s.outdate(ctx, nil, nil)
	s.landed(ctx, a.by, a.by.Kind == "owner", l.Paths)
	if s.notices != nil {
		s.notices.SelfApplied(context.WithoutCancel(ctx), a, s.diffOf(a, l))
		s.outdate(ctx, nil, nil)
	}
	return a.ID, nil
}

func (s *Service) propose(ctx context.Context, a SkillApply, l Landing, scope string, mods []landedModule) (string, error) {
	a.name(l, scope, mods)
	if p, err := s.q.PendingSkillProposal(ctx, db.PendingSkillProposalParams{Slug: a.Slug, Actor: a.Actor, ToTree: a.ToTree}); err == nil {
		ch, err := changesIn(p)
		if err != nil {
			return "", err
		}
		since := unsaid(a.Offline, ch.Offline)
		if len(since) == 0 {
			return p.ID, nil
		}
		if a.Published, err = s.lastPublished(ctx, since); err != nil {
			return "", err
		}
		if err := s.mark(ctx, p.ID, ApplyPending, ApplyDiscarded); err != nil {
			return "", err
		}
		a.Replaces = p.ID
	}
	if err := s.insertApply(ctx, a, s.changesOf(l, scope, mods)); err != nil {
		return "", err
	}
	s.overtake(ctx, a, scope)
	if s.notices != nil {
		s.notices.Proposed(context.WithoutCancel(ctx), a, s.diffOf(a, l))
	}
	return a.ID, nil
}

func (s *Service) insertApply(ctx context.Context, a SkillApply, ch applyChanges) error {
	reasons, _ := json.Marshal(a.Reasons)
	ch.By, ch.Offline, ch.Added, ch.Kept = a.by, a.Offline, a.Added, a.Kept
	changes, _ := json.Marshal(ch)
	if err := s.q.InsertSkillApply(ctx, db.InsertSkillApplyParams{
		ID: a.ID, Slug: a.Slug, Actor: a.Actor, Caller: a.Caller, Kind: a.Kind, Status: a.Status, FromTree: a.FromTree, ToTree: a.ToTree,
		Reasons: string(reasons), Note: a.Note, CreatedAt: a.CreatedAt, Changes: string(changes),
	}); err != nil {
		return ErrStorage
	}
	_ = s.q.PruneSkillApplies(ctx, MaxApplies)
	return nil
}

func slugsIn(ch applyChanges) []string {
	out := make([]string, 0, len(ch.Modules))
	for _, m := range ch.Modules {
		out = append(out, m.Slug)
	}
	return out
}

func changesIn(r db.SkillApply) (applyChanges, error) {
	var ch applyChanges
	if json.Unmarshal([]byte(r.Changes), &ch) != nil {
		return ch, ErrStorage
	}
	return ch, nil
}

func applyOf(r db.SkillApply) SkillApply {
	a := SkillApply{ID: r.ID, Slug: r.Slug, Actor: r.Actor, Caller: r.Caller, Kind: r.Kind, Status: r.Status, FromTree: r.FromTree, ToTree: r.ToTree, Reasons: decodeList(r.Reasons), Note: r.Note, CreatedAt: r.CreatedAt, ResolvedAt: r.ResolvedAt, Modules: []string{}, Paths: []string{}, Added: []SkillRight{}, Kept: []SkillRight{}}
	ch, _ := changesIn(r)
	for _, m := range ch.Modules {
		a.Modules = append(a.Modules, m.Slug)
	}
	a.Paths = append(a.Paths, ch.Paths...)
	a.Added, a.Kept = append(a.Added, ch.Added...), append(a.Kept, ch.Kept...)
	return a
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

// overtake closes the older proposals of the same draft: their code landed with this change, or is no longer in the draft.
func (s *Service) overtake(ctx context.Context, a SkillApply, scope string) {
	ctx = context.WithoutCancel(ctx)
	rows, err := s.q.PendingSkillProposalsOf(ctx, db.PendingSkillProposalsOfParams{Slug: a.Slug, Actor: a.Actor})
	if err != nil {
		return
	}
	for _, r := range rows {
		ch, err := changesIn(r)
		if r.ID == a.ID || err != nil || ch.Scope != scope {
			continue
		}
		if a.Kind == ApplySelf && r.ToTree == a.ToTree {
			_ = s.resolve(ctx, r.ID, ApplyPending, ApplyTaken)
		} else if s.mark(ctx, r.ID, ApplyPending, ApplyDiscarded) == nil && s.notices != nil {
			s.notices.Settled(ctx, r.ID, "")
		}
	}
}

// cardLife is how long a card about a change can be open.
const cardLife = 8 * 24 * time.Hour

// outdate closes the owner's cards about older changes of the same files or skills: Revert would undo the newer one, so it
// is refused. The newest change has the card, whichever of two that land together comes here first. paths and slugs are
// what a landing without a card of its own changed.
func (s *Service) outdate(ctx context.Context, paths, slugs []string) {
	if s.notices == nil {
		return
	}
	ctx = context.WithoutCancel(ctx)
	rows, err := s.q.OpenSkillApplies(ctx, s.now().Add(-cardLife).Unix())
	if err != nil {
		s.repo.log.Warn("skills: cards about older changes stay open")
		return
	}
	shares := func(a, b []string) bool {
		return slices.ContainsFunc(a, func(x string) bool { return slices.Contains(b, x) })
	}
	for _, r := range rows {
		a := applyOf(r)
		if a.Kind != ApplySelf {
			continue
		}
		if shares(a.Paths, paths) || shares(a.Modules, slugs) {
			s.notices.Settled(ctx, a.ID, "")
		}
		paths, slugs = append(paths, a.Paths...), append(slugs, a.Modules...)
	}
}

// orphan closes the cards about changes of a skill that is deleted.
func (s *Service) orphan(ctx context.Context, slug string) {
	if s.notices == nil {
		return
	}
	rows, err := s.q.OpenSkillApplies(ctx, s.now().Add(-cardLife).Unix())
	if err != nil {
		return
	}
	for _, r := range rows {
		if a := applyOf(r); r.Slug == slug || a.Kind == ApplySelf && slices.Contains(a.Modules, slug) {
			s.notices.Settled(context.WithoutCancel(ctx), a.ID, ApplyGone)
		}
	}
}

// Lapse gives up a proposal nobody answered in time. The agent's draft stays, so applying it again asks again.
func (s *Service) Lapse(ctx context.Context, id string) error {
	r, err := s.apply(ctx, id, ApplyProposal, ApplyPending)
	if err != nil {
		return err
	}
	return s.mark(ctx, r.ID, ApplyPending, ApplyDiscarded)
}

// resolve settles a change and takes the owner's card about it with it.
func (s *Service) resolve(ctx context.Context, id, was, status string) error {
	if err := s.mark(ctx, id, was, status); err != nil {
		return err
	}
	if s.notices != nil {
		s.notices.Settled(context.WithoutCancel(ctx), id, status)
	}
	return nil
}

func (s *Service) mark(ctx context.Context, id, was, status string) error {
	n, err := s.q.ResolveSkillApply(ctx, db.ResolveSkillApplyParams{Status: status, ResolvedAt: s.now().Unix(), ID: id, Was: was})
	if err != nil {
		return ErrStorage
	}
	if n != 1 {
		return ErrChanged
	}
	return nil
}

// about is the skill an apply is shown as: its own, or the first it changes, or none.
func (s *Service) about(ctx context.Context, r db.SkillApply) (Skill, error) {
	slug := r.Slug
	if a := applyOf(r); slug == "" && len(a.Modules) > 0 {
		slug = a.Modules[0]
	}
	if slug == "" {
		return Skill{Functions: []Function{}, Meta: Meta{Hosts: []string{}, Needs: []string{}}, State: StateActive, Kind: string(workspace.Workflow)}, nil
	}
	return s.Get(ctx, slug)
}

// Revert takes a self-applied change back from main, approvals included, while every skill it
// changed is still the version it made.
func (s *Service) Revert(ctx context.Context, id string) (Skill, error) {
	defer s.declaredChanged(ctx)
	r, err := s.apply(ctx, id, ApplySelf, ApplyApplied)
	if err != nil {
		return Skill{}, err
	}
	ch, err := changesIn(r)
	if err != nil {
		return Skill{}, err
	}
	var l Landing
	var offline []string
	err = landing(func() error {
		for _, m := range ch.Modules {
			if m.From == "" {
				return bindErr("this change added the skill %s; delete the skill instead", m.Slug)
			}
		}
		var err error
		l, err = s.repo.MergeLanding(ch.To, ch.From)
		if errors.Is(err, ErrStale) {
			return ErrChanged
		}
		if err != nil {
			return err
		}
		return s.putBack(ctx, l, "Revert the change "+r.Caller+" applied", "Owner", func([]landedModule) error {
			for _, m := range ch.Modules {
				if sk, err := s.Get(ctx, m.Slug); err != nil || sk.TreeHash != m.To {
					return ErrChanged
				}
			}
			if offline, err = s.withdrawn(ctx, l); err != nil {
				return err
			}
			if len(unsaid(offline, ch.Undone)) > 0 {
				return ErrPublished
			}
			return nil
		}, func([]landedModule) error {
			for _, m := range ch.Modules {
				prev, err := s.unrevoked(ctx, m.Slug, m.Approvals)
				if err != nil {
					return err
				}
				if err := s.restoreApprovals(ctx, m.Slug, prev); err != nil {
					return err
				}
			}
			return s.resolve(ctx, id, ApplyApplied, ApplyReverted)
		})
	})
	if errors.Is(err, ErrPublished) {
		return Skill{}, cmp.Or(s.askRevert(ctx, r, ch, l, offline), ErrPublished)
	}
	if err != nil {
		return Skill{}, err
	}
	s.outdate(ctx, slices.Clone(ch.Paths), slugsIn(ch))
	s.landed(ctx, Maker{}, false, ch.Paths)
	return s.about(ctx, r)
}

// askRevert puts a card before the owner that says which published pages go offline with the change they take back.
func (s *Service) askRevert(ctx context.Context, r db.SkillApply, ch applyChanges, l Landing, offline []string) error {
	at, err := s.lastPublished(ctx, unsaid(offline, ch.Undone))
	if err != nil {
		return err
	}
	a := applyOf(r)
	a.Offline, a.Published = offline, at
	if s.notices != nil {
		if err := s.notices.RevertAsks(context.WithoutCancel(ctx), a, s.diffOf(SkillApply{}, l)); err != nil {
			return err
		}
	}
	ch.Undone = offline
	changes, _ := json.Marshal(ch)
	if err := s.q.SetSkillApplyChanges(ctx, db.SetSkillApplyChangesParams{Changes: string(changes), ID: r.ID}); err != nil {
		return ErrStorage
	}
	return nil
}

// unrevoked leaves out the approvals from before a change that the owner revoked after it: the change
// itself keeps a row for every approval it found.
func (s *Service) unrevoked(ctx context.Context, slug string, prev []db.SkillApproval) ([]db.SkillApproval, error) {
	now, err := s.q.ListSkillApprovals(ctx, slug)
	if err != nil {
		return nil, ErrStorage
	}
	return slices.DeleteFunc(slices.Clone(prev), func(a db.SkillApproval) bool {
		_, kept := approvalOf(now, a.Name)
		return !kept
	}), nil
}

func (s *Service) restoreApprovals(ctx context.Context, slug string, prev []db.SkillApproval) error {
	if err := s.q.DeleteSkillApprovals(ctx, slug); err != nil {
		return ErrStorage
	}
	for _, a := range prev {
		a.Slug = slug
		if err := s.q.RestoreSkillApproval(ctx, db.RestoreSkillApprovalParams(a)); err != nil {
			return ErrStorage
		}
	}
	return nil
}

// proposed finds a proposal's draft again: it must still be, on main as it is now, what the owner was shown.
func (s *Service) proposed(r db.SkillApply) (Landing, string, error) {
	ch, err := changesIn(r)
	if err != nil {
		return Landing{}, "", err
	}
	l, err := s.repo.DraftLanding(r.Actor, ch.Scope)
	if errors.Is(err, ErrStale) {
		return Landing{}, "", err
	}
	if err != nil {
		return Landing{}, "", ErrChanged
	}
	if l.Key != ch.Key {
		return Landing{}, "", ErrChanged
	}
	return l, ch.Scope, nil
}

// TakeDraft puts a proposed draft on main for the owner's usual review: its functions wait for approval.
func (s *Service) TakeDraft(ctx context.Context, id string) (Skill, error) {
	r, err := s.apply(ctx, id, ApplyProposal, ApplyPending)
	if err != nil {
		return Skill{}, err
	}
	ch, err := changesIn(r)
	if err != nil {
		return Skill{}, err
	}
	var l Landing
	var offline []string
	err = landing(func() error {
		var scope string
		var err error
		if l, scope, err = s.proposed(r); err != nil {
			return err
		}
		return s.putBack(ctx, l, l.Message, l.Author, func([]landedModule) error {
			if offline, err = s.withdrawn(ctx, l); err != nil {
				return err
			}
			if len(unsaid(offline, ch.Offline)) > 0 {
				return ErrPublished
			}
			return nil
		}, func([]landedModule) error {
			if err := s.resolve(ctx, id, ApplyPending, ApplyTaken); err != nil {
				return err
			}
			_ = s.repo.LandedDraft(r.Actor, scope, l.Paths)
			return nil
		})
	})
	if errors.Is(err, ErrPublished) {
		return Skill{}, cmp.Or(s.askAgain(ctx, r, ch, l, offline), ErrPublished)
	}
	if err != nil {
		return Skill{}, err
	}
	s.outdate(ctx, slices.Clone(l.Paths), slugsIn(ch))
	s.landed(ctx, ch.By, true, l.Paths)
	return s.about(ctx, r)
}

// askAgain replaces a proposal whose card did not say that it takes published pages offline, or drops it while the owner
// lets no agent delete. The agent's draft stays.
func (s *Service) askAgain(ctx context.Context, r db.SkillApply, ch applyChanges, l Landing, offline []string) error {
	at, err := s.lastPublished(ctx, unsaid(offline, ch.Offline))
	if err != nil {
		return err
	}
	if err := s.mark(ctx, r.ID, ApplyPending, ApplyDiscarded); err != nil {
		return err
	}
	a := applyOf(r)
	a.ID, a.Status, a.CreatedAt, a.by = ids.New("sap_"), ApplyPending, s.now().Unix(), ch.By
	a.Offline, a.Replaces, a.Published = offline, r.ID, at
	said := takesOffline(ch.Offline)
	a.Reasons = append([]string{takesOffline(offline)}, slices.DeleteFunc(a.Reasons, func(r string) bool { return r == said })...)
	ctx = context.WithoutCancel(ctx)
	if s.deletes(ctx) == agentpolicy.Refuse {
		if s.notices != nil {
			s.notices.Refused(ctx, a)
		}
		return nil
	}
	if err := s.insertApply(ctx, a, ch); err != nil {
		return err
	}
	if s.notices != nil {
		s.notices.Proposed(ctx, a, s.diffOf(a, l))
	}
	return nil
}

func (s *Service) DiscardProposal(ctx context.Context, id string) error {
	r, err := s.apply(ctx, id, ApplyProposal, ApplyPending)
	if err != nil {
		return err
	}
	if err := s.resolve(ctx, id, ApplyPending, ApplyDiscarded); err != nil {
		return err
	}
	if l, scope, err := s.proposed(r); err == nil {
		return s.repo.LandedDraft(r.Actor, scope, l.Paths)
	}
	return nil
}
