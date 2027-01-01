package toolbox

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/cards"
	"github.com/popcan-app/popcan/internal/chatref"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/work"
)

var (
	ErrResume   = runs.ErrResume
	ErrQuestion = errors.New("toolbox: no such question of yours")
)

const (
	draftScope    = "skills.draft"
	maxGetBytes   = 32 << 10
	maxAuthorText = 8 << 10
)

func label(c Caller) string {
	if c.Label != "" {
		return c.Label
	}
	return c.Kind + " " + c.ID
}

func slugProp() prop {
	return str("Skill slug: for a skill of an app, the app's package with dots as dashes (skills_list shows it)", 64)
}

func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && n < len(s) && s[n]&0xc0 == 0x80 {
		n--
	}
	return s[:n] + "\n[truncated]"
}

type runView struct {
	Run    string          `json:"run"`
	Ref    string          `json:"ref"`
	Status string          `json:"status"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  string          `json:"error,omitempty"`
}

func viewOf(r runs.SkillRun) runView {
	return runView{Run: r.ID, Ref: r.Ref, Status: r.Status, Result: r.Result, Error: r.Error}
}

func ownRun(ctx context.Context, d Deps, c Caller, id string) (runs.SkillRun, error) {
	r, err := d.Runs.Get(ctx, id)
	if err != nil || r.CallerKind == skills.CallerVisitor {
		return runs.SkillRun{}, skills.ErrNotFound
	}
	if w, ok := work.From(ctx); ok && r.Work != "" && w.ID == r.Work {
		return r, nil
	}
	if c.Kind != "owner" && (r.CallerKind != c.Kind || r.CallerID != c.ID) {
		return runs.SkillRun{}, skills.ErrNotFound
	}
	return r, nil
}

type testsView struct {
	TreeHash string       `json:"treeHash"`
	Passed   int          `json:"passed"`
	Failed   []failedTest `json:"failed"`
	Error    string       `json:"error,omitempty"`
	Remarks  []string     `json:"remarks,omitempty"`
}

type failedTest struct {
	Name  string `json:"name"`
	Error string `json:"error"`
}

func testedView(tree string, run skills.TestRun) testsView {
	v := testsView{TreeHash: tree, Failed: []failedTest{}, Error: run.Error, Remarks: run.Remarks}
	for _, r := range run.Results {
		if r.OK {
			v.Passed++
		} else {
			v.Failed = append(v.Failed, failedTest{r.Name, r.Error})
		}
	}
	return v
}

func pinError(r runs.SkillRun, tapeErr error) string {
	switch {
	case active(r):
		return "the run still goes on, and a tape is pinned only when the dry run finishes before it answers"
	case r.Status != runs.StatusDone:
		return "only a run that finished is pinned; this one is " + r.Status
	case errors.Is(tapeErr, skills.ErrTapeDropped):
		return tapeErr.Error() + "; release the lease with lease_release so the next call starts a new work, then dry-run again with tape"
	case errors.Is(tapeErr, skills.ErrNotFound):
		return "no tape was recorded for this run"
	case tapeErr != nil:
		return tapeErr.Error()
	}
	return "the tape was not pinned"
}

func authoringTools(d Deps) []Tool {
	return []Tool{
		{
			Name: "skills_save", Scope: draftScope, Mutates: true,
			Description: "Write files to your draft of a skill (a new skill too). Main and the approved functions keep running until skills_apply. Starts from your draft, or from main when you have none or pass fresh; files you do not send stay as they are, and edits change a few lines without resending a file. Answers its problems, as skills_check does, and the files this save changed (skills_diff: the whole draft). A skill for an app is named after the app's package: pass app, never invent a slug; an app has one skill, so extend it (paused ones too) instead of making another, and set meta.app in index.ts. Only a skill that drives no app takes a slug of your choice.",
			Schema: obj(map[string]prop{
				"slug": slugProp(),
				"app":  str("The package of the app the skill is for, e.g. lt.iki.app; the server names the skill after it", 255),
				"files": array("Files to write or delete", object("", map[string]prop{
					"path":    str("Path in the skill, e.g. index.ts", 200),
					"content": str("The whole new content", skills.MaxFileBytes),
					"edits": array("Instead of content, changes to the file as it is in your draft: each old must appear exactly once, and they apply in order", object("", map[string]prop{
						"old": str("Text to replace, with enough lines around it to be unique", skills.MaxFileBytes),
						"new": str("Its replacement", skills.MaxFileBytes),
					}, "old", "new"), skills.MaxEdits),
					"delete": {"type": "boolean", "description": "Delete the file"},
				}, "path"), skills.MaxSkillFiles*2),
				"message": str("What changed", 200),
				"fresh":   {"type": "boolean", "description": "Drop your draft and start again from main"},
			}, "files"),
			Card: &CardSpec{Name: cards.SkillDiff},
			Call: func(ctx context.Context, c Caller, args json.RawMessage) (Result, error) {
				in, err := decode[struct {
					Slug    string              `json:"slug"`
					App     string              `json:"app"`
					Files   []skills.FileChange `json:"files"`
					Message string              `json:"message"`
					Fresh   bool                `json:"fresh"`
				}](args)
				if err != nil {
					return Result{}, err
				}
				if in.Slug, err = skills.SlugFor(in.Slug, in.App); err != nil {
					return Result{}, err
				}
				_, had, _, before := d.Skills.WorkingCode(c.Skills(), in.Slug)
				dr, problems, err := d.Skills.SaveDraft(ctx, c.Skills(), label(c), in.Slug, in.Files, in.Fresh, in.Message)
				if err != nil && problems == nil {
					return Result{}, err
				}
				res, err := d.saved(ctx, in.Slug, had, dr, problems, err)
				if err == nil && errors.Is(before, skills.ErrNotFound) {
					res.Text += d.packHint(ctx, c, in.App)
				}
				return res, err
			},
		},
		{
			Name: "skills_check", Scope: draftScope,
			Description: "Compile and describe your draft of a skill (main when you have no draft) and list its problems. skills_save already answers this for the draft it wrote, all but remarks: what the Wallet page lacks, drawn from the stored data.",
			Schema:      obj(map[string]prop{"slug": slugProp()}, "slug"),
			Call: func(ctx context.Context, c Caller, args json.RawMessage) (Result, error) {
				in, err := decode[struct {
					Slug string `json:"slug"`
				}](args)
				if err != nil {
					return Result{}, err
				}
				files, tree, draft, err := d.Skills.WorkingCode(c.Skills(), in.Slug)
				if err != nil {
					return Result{}, err
				}
				_, fns, problems, _ := d.Skills.CheckProblemsFor(ctx, in.Slug, files)
				names := []string{}
				for _, f := range fns {
					names = append(names, f.Name)
				}
				return jsonText(struct {
					Draft     bool                 `json:"draft"`
					TreeHash  string               `json:"treeHash"`
					Functions []string             `json:"functions"`
					Problems  []skills.CodeProblem `json:"problems"`
					Remarks   []string             `json:"remarks,omitempty"`
				}{draft, tree, names, problems, d.Skills.LiveRemarks(ctx, c.Skills(), in.Slug, fns)})
			},
		},
		{
			Name: "skills_apply", Scope: draftScope, Mutates: true,
			Description: "Put your draft on main, a new skill too (a skill for an app is named after the app's package: pass app or that slug). When check and tests pass, it applies at once and its functions are approved when it needs nothing you do not hold yourself, or when it asks for no more than main (needs, hosts, app, risk, mutates, new functions) and keeps every checkpoint, assert and returns; the owner is told and can revert. Otherwise, or when the owner asked to review every change, the owner gets a review card and the draft waits. What main got meanwhile is merged in and it is the merged code that is tested; a file changed on both sides is refused by name. Files of shared/ the skill loads land with it; workspace_apply lands a whole draft.",
			Schema:      obj(map[string]prop{"slug": slugProp(), "app": str("The package of the app the skill is for, instead of slug", 255), "note": str("Why, for the owner", 500)}),
			Card:        &CardSpec{Name: cards.SkillDiff},
			Call: func(ctx context.Context, c Caller, args json.RawMessage) (Result, error) {
				in, err := decode[struct {
					Slug string `json:"slug"`
					App  string `json:"app"`
					Note string `json:"note"`
				}](args)
				if err != nil {
					return Result{}, err
				}
				if in.Slug, err = skills.SlugFor(in.Slug, in.App); err != nil {
					return Result{}, err
				}
				var diff []skills.FileDiff
				dr, files, err := d.Skills.Draft(c.Skills(), in.Slug)
				if err == nil {
					diff = d.draftDiff(dr)
				}
				res, err := d.Skills.ApplyDraft(ctx, c.Skills(), label(c), in.Slug, in.Note)
				if err != nil {
					return Result{}, err
				}
				return d.applied(ctx, in.Slug, dr, files, diff, res)
			},
		},
		{
			Name: "runs_resume", Scope: "skills.run", Mutates: true,
			Description: "Resume one of your failed runs on the current approved version, with the same parameters, profile and display. Steps that finished return their recorded results without running again; by default it starts at the first step that did not finish, or at step from. A step that paid, sent or deleted is never run again.",
			Schema:      obj(map[string]prop{"run": str("Run id", 64), "from": integer("Step number to start at (1 is the first step)", 1, runs.MaxSteps)}, "run"),
			Call: func(ctx context.Context, c Caller, args json.RawMessage) (Result, error) {
				in, err := decode[struct {
					Run  string `json:"run"`
					From int    `json:"from"`
				}](args)
				if err != nil {
					return Result{}, err
				}
				old, err := ownRun(ctx, d, c, in.Run)
				if err != nil {
					return Result{}, err
				}
				if old.Status == runs.StatusQueued || old.Status == runs.StatusRunning || old.Status == runs.StatusDone || old.Status == runs.StatusWaiting || old.Status == runs.StatusContinued {
					return Result{}, ErrResume
				}
				sc := c.Skills()
				req, err := runs.Resuming(ctx, d.Skills, sc, c.Label, old, in.From)
				if err != nil {
					return Result{}, err
				}
				req.TaskID, req.Event = "", cmp.Or(req.Event, chatref.Event(ctx))
				if w, ok := work.From(ctx); ok && w.ID == old.Work {
					req.Work = w
				}
				r, err := d.Runs.Submit(ctx, req)
				if err != nil {
					return Result{}, err
				}
				r, err = d.Runs.Wait(ctx, r.ID, d.Wait)
				if err != nil {
					return Result{}, err
				}
				v := viewOf(r)
				return jsonText(struct {
					runView
					ResumedFrom string          `json:"resumedFrom"`
					FromStep    int             `json:"fromStep"`
					Failure     *skills.Failure `json:"failure,omitempty"`
				}{v, old.ID, req.Resume.From, r.Failure})
			},
		},
		{
			Name: "skills_dryrun", Scope: draftScope, Mutates: true, Leased: true,
			Description: "Run your draft: a function of your draft of a skill (main when you have no draft) runs for real on the phone, checkpoints included. A function that pays, sends or deletes stops before its first action that changes anything and answers stoppedBefore. Wallet and widget writes are checked but not saved: skills_call the applied function to save them. Your draft runs with its own needs and hosts when you hold all of them yourself, before any approval and for a new skill too; otherwise only with what the owner approved on main. With tape, the run's host calls are pinned in the draft's fixtures/tapes.json and skills_test replays them; pinError says why when they were not. A run still going after 2 minutes answers its progress and seq; wait for the end with runs_wait.",
			Schema: obj(map[string]prop{
				"slug":     slugProp(),
				"function": str("Function name", 64),
				"params":   anyValue("Parameters for the function"),
				"profile":  profile(),
				"display":  display(),
				"tape":     str("Pin the run as a tape with this name", 80),
			}, "slug", "function"),
			Call: func(ctx context.Context, c Caller, args json.RawMessage) (Result, error) {
				in, err := decode[struct {
					Slug     string          `json:"slug"`
					Function string          `json:"function"`
					Params   json.RawMessage `json:"params"`
					Profile  int             `json:"profile"`
					Display  *int            `json:"display"`
					Tape     string          `json:"tape"`
				}](args)
				if err != nil {
					return Result{}, err
				}
				sc := c.Skills()
				req := runs.Request{Ref: in.Slug + "#" + in.Function, Params: in.Params, Caller: sc, CallerLabel: c.Label, Profile: in.Profile, Display: d.displayFor(ctx, in.Display), Draft: true, DryRun: true}
				if w, ok := work.From(ctx); ok {
					req.Work = w
				}
				r, err := d.Runs.Submit(ctx, req)
				if err != nil {
					return Result{}, err
				}
				if r, err = d.Runs.Wait(ctx, r.ID, d.Wait); err != nil {
					return Result{}, err
				}
				out := struct {
					runView
					StoppedBefore string               `json:"stoppedBefore,omitempty"`
					Checkpoints   []skills.Mark        `json:"checkpoints"`
					Failure       *skills.Failure      `json:"failure,omitempty"`
					Tape          *skills.TapeRef      `json:"tape,omitempty"`
					Pinned        bool                 `json:"pinned"`
					PinError      string               `json:"pinError,omitempty"`
					Problems      []skills.CodeProblem `json:"problems,omitempty"`
					Seq           int                  `json:"seq,omitempty"`
					Steps         []runs.RunStep       `json:"steps,omitempty"`
					Logs          []scripthost.Line    `json:"logs,omitempty"`
					Omitted       int                  `json:"omitted,omitempty"`
					RanSeconds    int64                `json:"ranSeconds,omitempty"`
					Screen        []string             `json:"screen,omitempty"`
					Next          string               `json:"next,omitempty"`
				}{runView: viewOf(r), Failure: r.Failure, Checkpoints: []skills.Mark{}}
				limit := maxAuthorText
				if active(r) {
					v := d.waitView(ctx, r, 0)
					out.Seq, out.Steps, out.Logs, out.Omitted, out.RanSeconds, out.Screen, out.Next = v.Seq, v.Steps, v.Logs, v.Omitted, v.RanSeconds, v.Screen, v.Next
					if v.Checkpoints != nil {
						out.Checkpoints = v.Checkpoints
					}
					limit += screenLines*200 + progressItems*progressLog
				} else {
					out.Logs, out.Omitted = lastLogs(r)
					limit += finishedLogs * progressLog
				}
				var stop struct {
					StoppedBefore string `json:"stoppedBefore"`
				}
				if json.Unmarshal(r.Result, &stop) == nil {
					out.StoppedBefore = stop.StoppedBefore
				}
				tapeErr := errors.New("the run has no work, so no tape was recorded")
				if r.Work != "" {
					if !active(r) {
						out.Checkpoints = d.Skills.RunMarks(ctx, r.Work, r.ID)
					}
					var ref skills.TapeRef
					if ref, _, tapeErr = d.Skills.RunTape(ctx, r.Work, r.ID); tapeErr == nil {
						out.Tape = &ref
						if in.Tape != "" && r.Status == runs.StatusDone {
							_, out.Problems, err = d.Skills.PinTape(ctx, sc, label(c), in.Slug, in.Tape, ref)
							if err != nil {
								return Result{}, err
							}
							out.Pinned = true
						}
					}
				}
				if in.Tape != "" && !out.Pinned {
					out.PinError = pinError(r, tapeErr)
				}
				res, err := jsonText(out)
				res.First = limit
				return res, err
			},
		},
		{
			Name: "skills_get", Scope: "skills.read", Group: GroupSkill,
			Description: "Files of a skill: your draft (the default when you have one) or main. Without file, every file when they fit 32 KB, else their paths and sizes.",
			Schema: obj(map[string]prop{
				"slug": slugProp(),
				"ref":  enum("draft or main", "draft", "main"),
				"file": str("One file", 200),
			}, "slug"),
			Call: func(ctx context.Context, c Caller, args json.RawMessage) (Result, error) {
				in, err := decode[struct {
					Slug string `json:"slug"`
					Ref  string `json:"ref"`
					File string `json:"file"`
				}](args)
				if err != nil {
					return Result{}, err
				}
				var (
					files map[string]string
					tree  string
					draft bool
				)
				if in.Ref == "main" {
					files, tree, err = d.Skills.Repo().Files(in.Slug, "")
				} else {
					files, tree, draft, err = d.Skills.Working(c.Skills(), in.Slug)
				}
				if err != nil {
					return Result{}, err
				}
				type file struct {
					Path    string `json:"path"`
					Bytes   int    `json:"bytes"`
					Content string `json:"content,omitempty"`
				}
				out := struct {
					Draft    bool   `json:"draft"`
					TreeHash string `json:"treeHash"`
					Files    []file `json:"files"`
				}{draft, tree, []file{}}
				total := 0
				for _, p := range slices.Sorted(maps.Keys(files)) {
					total += len(files[p])
				}
				for _, p := range slices.Sorted(maps.Keys(files)) {
					if in.File != "" && p != in.File {
						continue
					}
					f := file{Path: p, Bytes: len(files[p])}
					if in.File != "" || total <= maxGetBytes {
						f.Content = files[p]
					}
					out.Files = append(out.Files, f)
				}
				if in.File != "" && len(out.Files) == 0 {
					return Result{}, skills.ErrNotFound
				}
				return jsonText(out)
			},
		},
		{
			Name: "skills_guide", Scope: "skills.read",
			Description: "How to lay out, test and store a skill. Read it once before you write or restructure one.",
			Schema:      obj(nil),
			Call: func(context.Context, Caller, json.RawMessage) (Result, error) {
				return Result{Text: skills.Guide}, nil
			},
		},
		{
			Name: "skills_types", Scope: "skills.read", Group: GroupSkill,
			Description: "TypeScript declarations of the modules skills import (popcan, and popcan/test for tests). Without names, an index of all of them by topic; with names, the declarations of those topics, modules or exports with the types they use. skills_guide says how to lay out the files.",
			Schema:      obj(map[string]prop{"names": array("Topics, modules or exports, e.g. traffic, popcan/test, db", str("", 64), 40)}),
			Call: func(_ context.Context, _ Caller, args json.RawMessage) (Result, error) {
				in, err := decode[struct {
					Names []string `json:"names"`
				}](args)
				if err != nil {
					return Result{}, err
				}
				if len(in.Names) == 0 {
					return Result{Text: skills.TypesIndex()}, nil
				}
				text, unknown := skills.TypesFor(in.Names)
				if len(unknown) > 0 {
					text = fmt.Sprintf("not exported: %s\n\n%s%s", strings.Join(unknown, ", "), text, skills.TypesIndex())
				}
				return Result{Text: text}, nil
			},
		},
		{
			Name: "skills_test", Scope: draftScope, Group: GroupSkill,
			Description: "Run the tests of your draft of a skill (main when you have no draft) against fakes and fixtures. Names only what failed.",
			Schema:      obj(map[string]prop{"slug": slugProp()}, "slug"),
			Call: func(ctx context.Context, c Caller, args json.RawMessage) (Result, error) {
				in, err := decode[struct {
					Slug string `json:"slug"`
				}](args)
				if err != nil {
					return Result{}, err
				}
				files, tree, _, err := d.Skills.WorkingCode(c.Skills(), in.Slug)
				if err != nil {
					return Result{}, err
				}
				run := d.Skills.TestFiles(ctx, in.Slug, files)
				res, err := jsonText(testedView(tree, run))
				res.First = maxAuthorText
				return res, err
			},
		},
		{
			Name: "skills_diff", Scope: draftScope, Group: GroupSkill,
			Description: "What your draft of a skill changes against main, as patches.",
			Schema:      obj(map[string]prop{"slug": slugProp()}, "slug"),
			Card:        &CardSpec{Name: cards.SkillDiff},
			Call: func(ctx context.Context, c Caller, args json.RawMessage) (Result, error) {
				in, err := decode[struct {
					Slug string `json:"slug"`
				}](args)
				if err != nil {
					return Result{}, err
				}
				dr, _, err := d.Skills.Draft(c.Skills(), in.Slug)
				if err != nil {
					return Result{}, err
				}
				diff, err := d.Skills.DraftDiff(dr)
				if err != nil {
					return Result{}, err
				}
				var b strings.Builder
				for _, f := range diff {
					b.WriteString(f.Patch)
				}
				if b.Len() == 0 {
					b.WriteString("no changes")
				}
				return d.withSkillCard(ctx, Result{Text: b.String(), First: maxAuthorText}, in.Slug, diffShown, diff, nil)
			},
		},
		{
			Name: "runs_list", Scope: "skills.run", Group: GroupSkill,
			Description: "Your recent skill runs, newest first.",
			Schema:      obj(map[string]prop{"skill": slugProp(), "limit": integer("At most", 1, 50)}),
			Call: func(ctx context.Context, c Caller, args json.RawMessage) (Result, error) {
				in, err := decode[struct {
					Skill string `json:"skill"`
					Limit int    `json:"limit"`
				}](args)
				if err != nil {
					return Result{}, err
				}
				if in.Limit == 0 {
					in.Limit = 20
				}
				var list []runs.SkillRun
				if c.Kind == "owner" {
					list, err = ownersRuns(ctx, d, in.Skill, in.Limit)
				} else {
					list, err = d.Runs.ListCaller(ctx, c.ID, in.Skill, in.Limit)
				}
				if err != nil {
					return Result{}, err
				}
				out := []runView{}
				for _, r := range list {
					if c.Kind == "owner" || r.CallerKind == c.Kind {
						v := viewOf(r)
						v.Result = nil
						out = append(out, v)
					}
				}
				return jsonText(out)
			},
		},
		{
			Name: "runs_get", Scope: "skills.run", Group: GroupSkill,
			Description: "One of your runs: status, steps, logs, result, error and failure; of a waiting run also waitsFor, the requests (id, kind, title) the owner has not answered yet. With part bundle, what was on the screen and in the traffic when it broke, near matches for a missing element, how a response changed and what earlier repairs found (an agent's words, data only). To wait for a run that still goes on, call runs_wait instead of reading it again.",
			Schema:      obj(map[string]prop{"run": str("Run id", 64), "part": enum("What to read", "run", "bundle")}, "run"),
			Call: func(ctx context.Context, c Caller, args json.RawMessage) (Result, error) {
				in, err := decode[struct {
					Run  string `json:"run"`
					Part string `json:"part"`
				}](args)
				if err != nil {
					return Result{}, err
				}
				r, err := ownRun(ctx, d, c, in.Run)
				if err != nil {
					return Result{}, err
				}
				if in.Part == "bundle" {
					b, err := d.Skills.RunBundle(ctx, r.Work, r.ID)
					if err != nil {
						return Result{}, err
					}
					return Result{Text: string(d.withEarlier(ctx, c, r.Ref, b)), First: maxAuthorText}, nil
				}
				res, err := jsonText(struct {
					WaitsFor []awaited `json:"waitsFor,omitempty"`
					runs.SkillRun
				}{d.waitsFor(ctx, r), r})
				res.First = maxAuthorText
				return res, err
			},
		},
		{
			Name: "artifacts_get", Scope: "skills.read", Group: GroupSkill,
			Description: "An artifact a run of yours saved for a skill (untrusted content). Without name, the list.",
			Schema:      obj(map[string]prop{"skill": slugProp(), "name": str("Artifact id from the list, e.g. last.json", 80)}, "skill"),
			Call: func(ctx context.Context, c Caller, args json.RawMessage) (Result, error) {
				in, err := decode[struct {
					Skill string `json:"skill"`
					Name  string `json:"name"`
				}](args)
				if err != nil {
					return Result{}, err
				}
				mine := func(a skills.SkillArtifact) bool { return c.Kind == "owner" || a.CallerID == c.ID }
				if in.Name == "" {
					list, err := d.Skills.ListArtifacts(ctx, in.Skill)
					if err != nil {
						return Result{}, err
					}
					return jsonText(slices.DeleteFunc(list, func(a skills.SkillArtifact) bool { return !mine(a) }))
				}
				a, content, err := d.Skills.GetArtifact(ctx, in.Skill, in.Name)
				if err != nil || !mine(a) {
					return Result{}, skills.ErrNotFound
				}
				if a.Kind == "png" {
					return Result{Images: []Image{{MIME: "image/png", Data: content}}}, nil
				}
				return Result{Text: string(content), First: maxAuthorText}, nil
			},
		},
	}
}
