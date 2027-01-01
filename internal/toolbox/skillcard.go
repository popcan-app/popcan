package toolbox

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/cards"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
)

const (
	skillsPath        = "/skills/"
	maxDiffFiles      = 30
	maxListedFiles    = 60
	maxPatchLines     = 400
	maxPatchBytes     = 24 << 10
	maxPatchLine      = 1000
	maxDiffBytes      = 160 << 10
	maxCardProblems   = 20
	maxCardTests      = 20
	maxProblemMessage = 500

	diffSaved   = "saved"
	diffUnsaved = "unsaved"
	diffApplied = "applied"
	diffReview  = "review"
	diffRefused = "refused"
	diffShown   = "diff"

	testsPassed = "passed"
	testsFailed = "failed"
	testsNotRun = "not-run"
)

// fileChange is a changed file of a draft as the text answers list it; skills_diff has the lines.
type fileChange struct {
	Path    string `json:"path"`
	Status  string `json:"status"`
	Added   int    `json:"added"`
	Removed int    `json:"removed"`
}

type cardFile struct {
	fileChange
	Patch string `json:"patch"`
	Cut   bool   `json:"cut,omitempty"`
}

type cardProblem struct {
	File    string `json:"file"`
	Line    int    `json:"line"`
	Error   bool   `json:"error"`
	Message string `json:"message"`
}

type skillCardView struct {
	Slug     string        `json:"slug"`
	State    string        `json:"state"`
	Files    []cardFile    `json:"files"`
	MoreFile int           `json:"moreFiles"`
	Checked  bool          `json:"checked"`
	Problems []cardProblem `json:"problems"`
	More     int           `json:"moreProblems"`
	Tests    string        `json:"tests"`
	Failed   []string      `json:"failedTests"`
	Reasons  []string      `json:"reasons"`
	Link     string        `json:"link,omitempty"`
	ReadAt   int64         `json:"readAt"`
}

// patchBody is a one-file patch from its first hunk on.
func patchBody(patch string) string {
	if strings.HasPrefix(patch, "@@") {
		return patch
	}
	i := strings.Index(patch, "\n@@")
	if i < 0 {
		return ""
	}
	return patch[i+1:]
}

func countPatch(patch string) (added, removed int) {
	for line := range strings.Lines(patchBody(patch)) {
		switch line[0] {
		case '+':
			added++
		case '-':
			removed++
		}
	}
	return added, removed
}

// cutPatch keeps the hunks of a patch within the limits of a card, in whole lines.
func cutPatch(patch string, room int) (out string, whole bool) {
	var b strings.Builder
	room, whole = min(room, maxPatchBytes), true
	n := 0
	for line := range strings.Lines(strings.ToValidUTF8(patchBody(patch), "�")) {
		text, _ := strings.CutSuffix(line, "\n")
		if len(text) > maxPatchLine {
			text, whole = strings.ToValidUTF8(text[:maxPatchLine], "")+"…", false
		}
		if n++; n > maxPatchLines || b.Len()+len(text)+1 > room {
			return b.String(), false
		}
		b.WriteString(text)
		b.WriteByte('\n')
	}
	return b.String(), whole
}

func changesOf(diff []skills.FileDiff) []fileChange {
	out := make([]fileChange, 0, min(len(diff), maxListedFiles))
	for _, f := range diff[:min(len(diff), maxListedFiles)] {
		a, r := countPatch(f.Patch)
		out = append(out, fileChange{Path: f.Path, Status: f.Status, Added: a, Removed: r})
	}
	return out
}

func cardFiles(diff []skills.FileDiff) (files []cardFile, more int) {
	files = []cardFile{}
	// Recorded tapes and fixtures are long and say the least, so they never push the code out.
	sorted := slices.Clone(diff)
	slices.SortStableFunc(sorted, func(a, b skills.FileDiff) int { return cmp.Compare(fixture(a.Path), fixture(b.Path)) })
	room := maxDiffBytes
	for _, f := range sorted[:min(len(sorted), maxDiffFiles)] {
		a, r := countPatch(f.Patch)
		patch, whole := cutPatch(f.Patch, room)
		room -= len(patch)
		files = append(files, cardFile{Path: f.Path, Status: f.Status, Added: a, Removed: r, Patch: patch, Cut: !whole})
	}
	return files, len(diff) - len(files)
}

func fixture(path string) int {
	if strings.HasPrefix(path, "fixtures/") {
		return 1
	}
	return 0
}

func (v *skillCardView) found(ps []skills.CodeProblem) {
	v.Checked = true
	sorted := slices.Clone(ps)
	slices.SortStableFunc(sorted, func(a, b skills.CodeProblem) int { return cmp.Compare(a.Severity, b.Severity) })
	for _, p := range sorted[:min(len(sorted), maxCardProblems)] {
		v.Problems = append(v.Problems, cardProblem{File: p.File, Line: p.Line, Error: p.Severity == "error", Message: cut(p.Message, maxProblemMessage)})
	}
	v.More = len(ps) - len(v.Problems)
}

func (d Deps) withSkillCard(ctx context.Context, res Result, slug, state string, diff []skills.FileDiff, fill func(*skillCardView)) (Result, error) {
	v := skillCardView{Slug: slug, State: state, Problems: []cardProblem{}, Tests: testsNotRun, Failed: []string{}, Reasons: []string{}, ReadAt: time.Now().Unix()}
	v.Files, v.MoreFile = cardFiles(diff)
	if state == diffReview {
		origin, _ := ctx.Value(originKey{}).(string)
		v.Link = origin + skillsPath + slug
	}
	if fill != nil {
		fill(&v)
	}
	data, err := withData(res.Text, v)
	if err != nil {
		return Result{}, err
	}
	v.Files = slices.Clone(v.Files)
	for i := range v.Files {
		v.Files[i].Patch, v.Files[i].Cut = "", v.Files[i].Cut || v.Files[i].Patch != ""
	}
	brief, err := withData(res.Text, v)
	if err != nil {
		return Result{}, err
	}
	res.Card = &Card{Name: cards.SkillDiff, Data: data, Brief: brief}
	return res, nil
}

// draftDiff is what a draft changes against main, or nothing when that cannot be read: the card then shows the rest.
func (d Deps) draftDiff(dr skills.DraftRef) []skills.FileDiff {
	diff, err := d.Skills.DraftDiff(dr)
	if err != nil {
		return nil
	}
	return diff
}

func (d Deps) saved(ctx context.Context, slug, before string, dr skills.DraftRef, problems []skills.CodeProblem, saveErr error) (Result, error) {
	state, diff, now := diffUnsaved, []skills.FileDiff(nil), []skills.FileDiff(nil)
	if saveErr == nil {
		state, diff = diffSaved, d.draftDiff(dr)
		now, _ = d.Skills.SavedDiff(before, dr)
	}
	res, err := jsonText(struct {
		Saved    bool                 `json:"saved"`
		TreeHash string               `json:"treeHash,omitempty"`
		Problems []skills.CodeProblem `json:"problems"`
		Changed  []fileChange         `json:"changed,omitempty"`
		Draft    int                  `json:"draftFiles,omitempty"`
	}{saveErr == nil, dr.Tree, problems, changesOf(now), len(diff)})
	if err != nil {
		return Result{}, err
	}
	return d.withSkillCard(ctx, res, slug, state, diff, func(v *skillCardView) { v.found(problems) })
}

func tested(files scripthost.Files) bool {
	for path := range files {
		if path == skills.TapesFile || strings.HasSuffix(path, ".test.ts") {
			return true
		}
	}
	return false
}

func (d Deps) applied(ctx context.Context, slug string, dr skills.DraftRef, files scripthost.Files, diff []skills.FileDiff, r skills.ApplyResult) (Result, error) {
	if dr.Tree != r.TreeHash {
		diff = nil
	}
	res, err := jsonText(struct {
		skills.ApplyResult
		Changed []fileChange `json:"changed,omitempty"`
	}{r, changesOf(diff)})
	if err != nil {
		return Result{}, err
	}
	state := diffRefused
	switch {
	case r.Applied:
		state = diffApplied
	case r.Review:
		state = diffReview
	}
	return d.withSkillCard(ctx, res, slug, state, diff, func(v *skillCardView) {
		v.found(r.Problems)
		for _, f := range r.Failed[:min(len(r.Failed), maxCardTests)] {
			v.Failed = append(v.Failed, cut(f, maxProblemMessage))
		}
		for _, s := range r.Reasons[:min(len(r.Reasons), maxCardTests)] {
			v.Reasons = append(v.Reasons, cut(s, maxProblemMessage))
		}
		switch {
		case len(r.Failed) > 0:
			v.Tests = testsFailed
		case tested(files) && (r.Applied || r.Review || r.Regression != ""):
			v.Tests = testsPassed
		}
	})
}
