package runner_test

import (
	"errors"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
)

func FuzzDescribe(f *testing.F) {
	f.Add(`import { fn } from "popcan"; export const spin = fn({ why: "Loop", needs: ["net"] }, () => { for (;;) {} })`)
	f.Add("export const x = fn(")
	f.Add(`import {fn} from "popcan"; export const a = fn({needs: [1, {}]}, () => 1)`)
	h := runnertest.New(f)
	f.Fuzz(func(t *testing.T, src string) {
		if _, err := h.Describe(t.Context(), scripthost.Files{"index.ts": src}, "index.ts", scripthost.Env{Limits: scripthost.Limits{Timeout: time.Second}}); errors.Is(err, scripthost.ErrPanic) {
			t.Fatal(err)
		}
	})
}

func FuzzLint(f *testing.F) {
	f.Add("export const = 1")
	f.Add("const s = \"😀\"; const = 1\n")
	f.Add("export const o = { a: 1, a: 2 }")
	f.Add("\xff\xfe")
	h := runnertest.New(f)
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
