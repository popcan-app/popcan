package scripthost_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/scripthost"
)

func TestLint(t *testing.T) {
	h := scripthost.New(nil, nil)
	cases := []struct {
		name  string
		files scripthost.Files
		want  []scripthost.Problem
	}{
		{"clean", scripthost.Files{"index.ts": "export const a = 1\n"}, nil},
		{"syntax", scripthost.Files{"index.ts": "export const a = 1\nexport const = 2\n"}, []scripthost.Problem{
			{File: "index.ts", Line: 2, Column: 14, Severity: "error", Message: `Expected identifier but found "="`},
		}},
		{"utf16 column", scripthost.Files{"index.ts": "const s = \"😀\"; const = 1\n"}, []scripthost.Problem{
			{File: "index.ts", Line: 1, Column: 23, Severity: "error", Message: `Expected identifier but found "="`},
		}},
		{"warning", scripthost.Files{"lib/a.ts": "export const o = { a: 1, a: 2 }\n"}, []scripthost.Problem{
			{File: "lib/a.ts", Line: 1, Column: 26, Severity: "warning", Message: `Duplicate key "a" in object literal`},
		}},
		{"errors before warnings, sorted by file", scripthost.Files{
			"b.ts":     "export const o = { a: 1, a: 2 }\n",
			"a.ts":     "export const o = { a: 1, a: 2 }\n",
			"index.ts": "export const = 1",
		}, []scripthost.Problem{
			{File: "index.ts", Line: 1, Column: 14, Severity: "error", Message: `Expected identifier but found "="`},
			{File: "a.ts", Line: 1, Column: 26, Severity: "warning", Message: `Duplicate key "a" in object literal`},
			{File: "b.ts", Line: 1, Column: 26, Severity: "warning", Message: `Duplicate key "a" in object literal`},
		}},
		{"skipped names", scripthost.Files{"../x.ts": "const =", "/abs.ts": "const =", "notes.md": "const =", ".hidden.ts": "const ="}, nil},
		{"bad json", scripthost.Files{"fixtures/http.json": "{"}, []scripthost.Problem{
			{File: "fixtures/http.json", Line: 1, Column: 2, Severity: "error", Message: `Expected string in JSON but found end of file`},
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := h.Lint(c.files)
			if len(got) != len(c.want) {
				t.Fatalf("got %+v, want %+v", got, c.want)
			}
			for i := range got {
				if got[i] != c.want[i] {
					t.Errorf("problem %d: got %+v, want %+v", i, got[i], c.want[i])
				}
			}
		})
	}
}

func TestLintCaps(t *testing.T) {
	h := scripthost.New(nil, nil)
	var b strings.Builder
	for i := range 300 {
		fmt.Fprintf(&b, "export const o%d = { a: 1, a: 2 }\n", i)
	}
	files := scripthost.Files{}
	for i := range 5 {
		files[fmt.Sprintf("f%d.ts", i)] = b.String()
	}
	if got := h.Lint(files); len(got) != scripthost.MaxProblems {
		t.Fatalf("got %d problems, want the cap %d", len(got), scripthost.MaxProblems)
	}
	huge := scripthost.Files{"index.ts": strings.Repeat("a", 600<<10)}
	if got := h.Lint(huge); len(got) != 0 {
		t.Fatalf("an oversized file was compiled: %+v", got)
	}
}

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
		ps := h.Lint(scripthost.Files{"index.ts": src})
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
