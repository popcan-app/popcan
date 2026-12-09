package skills

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/scripthost"
)

type CodeProblem struct {
	ID       string `json:"id"`
	File     string `json:"file"`
	Line     int    `json:"line"`
	Column   int    `json:"column"`
	Severity string `json:"severity" enum:"error,warning"`
	Message  string `json:"message"`
}

type ProblemsError struct {
	huma.ErrorModel
	Problems []CodeProblem `json:"problems"`
}

func problemText(err error) string {
	msg := err.Error()
	for {
		trimmed := strings.TrimPrefix(strings.TrimPrefix(msg, "skills: "), "scripthost: ")
		if trimmed == msg {
			break
		}
		msg = trimmed
	}
	return scripthost.ProblemMessage(msg)
}

func numbered(ps []scripthost.Problem) []CodeProblem {
	ps = scripthost.SortProblems(ps)
	out := make([]CodeProblem, 0, len(ps))
	for i, p := range ps {
		out = append(out, CodeProblem{ID: fmt.Sprintf("p%d", i+1), File: p.File, Line: p.Line, Column: p.Column, Severity: p.Severity, Message: p.Message})
	}
	return out
}

func (s *Service) Problems(ctx context.Context, files scripthost.Files, err error) []CodeProblem {
	cerr := CheckFiles(files)
	if he, ok := errors.AsType[*HiddenError](cerr); ok {
		return numbered(he.Problems)
	}
	if cerr != nil {
		return numbered([]scripthost.Problem{{File: "index.ts", Line: 1, Column: 1, Severity: scripthost.SeverityError, Message: problemText(cerr)}})
	}
	ps := s.host.Lint(ctx, files)
	if err != nil {
		hasError := false
		for _, p := range ps {
			hasError = hasError || p.Severity == scripthost.SeverityError
		}
		ae, apps := errors.AsType[*AppsError](err)
		switch {
		case apps:
			ps = append(ps, ae.Problems...)
		case errors.Is(err, scripthost.ErrCompile) && !hasError:
			ps = append(ps, scripthost.ProblemsOf(err)...)
		case !errors.Is(err, scripthost.ErrCompile):
			ps = append(ps, scripthost.Problem{File: "index.ts", Line: 1, Column: 1, Severity: scripthost.SeverityError, Message: problemText(err)})
		}
	}
	return numbered(ps)
}

func (s *Service) CheckProblems(ctx context.Context, files scripthost.Files) (Meta, []scripthost.FnSpec, []CodeProblem, error) {
	meta, fns, err := s.Check(ctx, files)
	return meta, fns, s.Problems(ctx, files, err), err
}

func (s *Service) problemsErr(ctx context.Context, files scripthost.Files, err error) error {
	herr := ErrToHTTP(err)
	var em *huma.ErrorModel
	if !errors.As(herr, &em) || em.Status != http.StatusUnprocessableEntity {
		return herr
	}
	return &ProblemsError{ErrorModel: *em, Problems: s.Problems(ctx, files, err)}
}
