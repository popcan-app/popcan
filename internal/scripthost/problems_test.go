package scripthost_test

import (
	"errors"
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
	h := scripthost.New(nil, nil)
	_, err := h.Describe(t.Context(), scripthost.Files{"index.ts": "export const = 1"}, "index.ts", scripthost.Env{})
	ps := scripthost.ProblemsOf(err)
	if !errors.Is(err, scripthost.ErrCompile) || len(ps) != 1 || ps[0].Line != 1 || ps[0].Column != 14 {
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

func FuzzLint(f *testing.F) {
	f.Add("export const = 1")
	f.Add("const s = \"😀\"; const = 1\n")
	f.Add("export const o = { a: 1, a: 2 }")
	f.Add("\xff\xfe")
	h := scripthost.New(nil, nil)
	f.Fuzz(func(t *testing.T, src string) {
		ps := h.Lint(t.Context(), scripthost.Files{"index.ts": src})
		if len(ps) > scripthost.MaxProblems {
			t.Fatal("cap exceeded")
		}
		for _, p := range ps {
			if p.Line < 1 || p.Column < 1 || len(p.Message) > scripthost.MaxProblemMessage+len("…") || !utf8.ValidString(p.Message) {
				t.Fatalf("bad problem %+v", p)
			}
		}
	})
}
