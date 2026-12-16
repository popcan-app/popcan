package scripthost_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/scripthost"
)

func TestProblemMessage(t *testing.T) {
	long := strings.Repeat("é", 1000)
	got := scripthost.ProblemMessage(long)
	if len(got) > scripthost.MaxProblemMessage+len("…") || !utf8.ValidString(got) {
		t.Fatalf("not truncated on a rune boundary: %d bytes", len(got))
	}
	if got := scripthost.ProblemMessage("a\x00b\nc\x1bd\xff"); got != "a b c d�" {
		t.Fatalf("control characters kept: %q", got)
	}
}

func TestProblemsOf(t *testing.T) {
	found := []scripthost.Problem{{File: "index.ts", Line: 1, Column: 14, Severity: scripthost.SeverityError, Message: "Expected identifier"}}
	err := fmt.Errorf("demo: %w", &scripthost.CompileError{File: "index.ts", Messages: []string{"Expected identifier"}, Problems: found})
	ps := scripthost.ProblemsOf(err)
	if !errors.Is(err, scripthost.ErrCompile) || !slices.Equal(ps, found) {
		t.Fatalf("%v %+v", err, ps)
	}
	if scripthost.ProblemsOf(errors.New("x")) != nil {
		t.Fatal("problems from a plain error")
	}
	ce := &scripthost.CompileError{File: "a.ts", Messages: []string{"generated code did not parse"}}
	if ps := scripthost.ProblemsOf(ce); len(ps) != 1 || ps[0].File != "a.ts" || ps[0].Severity != "error" {
		t.Fatalf("%+v", ps)
	}
}
