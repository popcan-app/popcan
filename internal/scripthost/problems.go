package scripthost

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"path"
	"slices"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/evanw/esbuild/pkg/api"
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

func toProblems(file, severity string, msgs []api.Message) []Problem {
	out := make([]Problem, 0, min(len(msgs), MaxProblems))
	for _, m := range msgs {
		if len(out) >= MaxProblems {
			break
		}
		p := Problem{File: file, Line: 1, Column: 1, Severity: severity, Message: ProblemMessage(m.Text)}
		if l := m.Location; l != nil {
			p.Line = max(l.Line, 1)
			p.Column = utf16Column(l.LineText, l.Column) + 1
		}
		out = append(out, p)
	}
	return out
}

func utf16Column(line string, byteCol int) int {
	if byteCol <= 0 {
		return 0
	}
	if byteCol > len(line) {
		return byteCol
	}
	n := 0
	for _, r := range line[:byteCol] {
		n += max(utf16.RuneLen(r), 1)
	}
	return n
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
	case ".ts", ".js", ".mjs", ".cjs", ".json":
	default:
		return false
	}
	_, err := CleanPath(name)
	return err == nil && len(src) <= DefaultLimits().MaxSourceBytes
}

func (h *Host) Lint(ctx context.Context, files Files) []Problem {
	var out []Problem
	for _, name := range slices.Sorted(maps.Keys(files)) {
		if len(out) >= MaxProblems || ctx.Err() != nil {
			break
		}
		if !Lintable(name, files[name]) {
			continue
		}
		_, warnings, err := h.compiler.compile(name, files[name])
		out = append(out, ProblemsOf(err)...)
		out = append(out, warnings...)
	}
	return SortProblems(out)
}
