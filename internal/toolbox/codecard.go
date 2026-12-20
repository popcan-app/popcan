package toolbox

import (
	"encoding/json"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/cards"
	"github.com/popcan-app/popcan/internal/skills"
)

const maxCardCode = 24 << 10

type codeCardView struct {
	Path      string `json:"path"`
	Code      string `json:"code"`
	FirstLine int    `json:"firstLine"`
	NextLine  int    `json:"nextLine,omitempty"`
	Cut       bool   `json:"cut,omitempty"`
	Main      bool   `json:"main,omitempty"`
	ReadAt    int64  `json:"readAt"`
}

// withCodeCard shows a file the agent read; the text already has all of it.
func withCodeCard(res Result, path, code string, first, next int, main bool) Result {
	v := codeCardView{Path: path, FirstLine: first, NextLine: next, Main: main, ReadAt: time.Now().Unix()}
	v.Code, v.Cut = code, next > 0
	if len(code) > maxCardCode {
		var more int
		v.Code, more = lines(code, 1, maxCardCode)
		v.NextLine, v.Cut = first+more-1, true
	}
	data, err := json.Marshal(map[string]any{"card": v})
	if err != nil {
		return res
	}
	res.Card = &Card{Name: cards.Code, Data: data}
	return res
}

type diffCardView struct {
	Files        []cardFile    `json:"files"`
	MoreFiles    int           `json:"moreFiles"`
	Changed      int           `json:"changed"`
	Conflicts    []string      `json:"conflicts"`
	Problems     []cardProblem `json:"problems"`
	MoreProblems int           `json:"moreProblems"`
	ReadAt       int64         `json:"readAt"`
}

// withDiffCard shows what an edit of the workspace changed in the files it named; the text lists every changed file.
func withDiffCard(res Result, diff []skills.FileDiff, ed skills.WorkspaceEdit) (Result, error) {
	v := diffCardView{Changed: len(ed.Changed), Conflicts: ed.Conflicts, ReadAt: time.Now().Unix()}
	if v.Conflicts == nil {
		v.Conflicts = []string{}
	}
	v.Files, v.MoreFiles = cardFiles(diff)
	sv := skillCardView{}
	sv.found(ed.Problems)
	v.Problems, v.MoreProblems = sv.Problems, sv.More
	if v.Problems == nil {
		v.Problems = []cardProblem{}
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
	res.Card = &Card{Name: cards.Diff, Data: data, Brief: brief}
	return res, nil
}
