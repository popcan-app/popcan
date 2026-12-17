package scripthost

import (
	"cmp"
	"errors"
	"path"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	SeverityError   = "error"
	SeverityWarning = "warning"

	MaxProblems       = 100
	MaxProblemMessage = 500
)

type Problem struct {
	File     string `json:"file"`
	Line     int    `json:"line"`
	Column   int    `json:"column"`
	Severity string `json:"severity" enum:"error,warning"`
	Message  string `json:"message"`
}

func ProblemMessage(s string) string {
	s = strings.ToValidUTF8(s, "�")
	s = strings.Map(func(r rune) rune {
		if r < 0x20 && r != '\t' || r == 0x7f {
			return ' '
		}
		return r
	}, s)
	if len(s) <= MaxProblemMessage {
		return s
	}
	cut := MaxProblemMessage
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "…"
}

func SortProblems(ps []Problem) []Problem {
	slices.SortStableFunc(ps, func(a, b Problem) int {
		return cmp.Or(
			cmp.Compare(rank(a.Severity), rank(b.Severity)),
			strings.Compare(a.File, b.File),
			cmp.Compare(a.Line, b.Line),
			cmp.Compare(a.Column, b.Column),
			strings.Compare(a.Message, b.Message),
		)
	})
	if len(ps) > MaxProblems {
		ps = ps[:MaxProblems]
	}
	return ps
}

func rank(sev string) int {
	if sev == SeverityError {
		return 0
	}
	return 1
}

func ProblemsOf(err error) []Problem {
	if ce, ok := errors.AsType[*CompileError](err); ok {
		if len(ce.Problems) == 0 {
			return []Problem{{File: ce.File, Line: 1, Column: 1, Severity: SeverityError, Message: ProblemMessage(strings.Join(ce.Messages, "; "))}}
		}
		return slices.Clone(ce.Problems)
	}
	return nil
}

func Lintable(name, src string) bool {
	switch path.Ext(name) {
	case ".ts", ".tsx", ".mdx", ".js", ".mjs", ".cjs", ".json":
	default:
		return false
	}
	_, err := CleanPath(name)
	return err == nil && len(src) <= DefaultLimits().MaxSourceBytes
}
