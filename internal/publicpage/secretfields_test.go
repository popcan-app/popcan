package publicpage

import (
	"slices"
	"strings"
	"testing"
)

const maker = "const x = make();\n"

func TestWhatAPageAsksForIsToldApart(t *testing.T) {
	t.Parallel()
	for code, want := range map[string][]string{
		`x("input",{type:"password",autoComplete:"current-password"})`: {SecretPassword},
		`x("input",{autoComplete:"cc-csc"})`:                           {SecretCard},
		`x("a",{type:"password"}),x("a",{autoComplete:"CC-Number"})`:   {SecretPassword, SecretCard},
		`x("input",{autoComplete:"section-a new-password"})`:           {SecretPassword},
		`x("input",{type:"text",placeholder:"password"})`:              {},
		`x("p",{children:"Your password stays with you"})`:             {},
		`x("i",{html:"<input type=\"password\">"})`:                    {SecretPassword},
		`x("input",{type:"\u0070assword"})`:                            {SecretPassword},
		`x("input",{type:"PassWord "})`:                                {SecretPassword},
		`x("in" + "put",{type:t}),x("p",{})`:                           {SecretPassword},
		`x(tag(),{type:t}),x("p",{})`:                                  {SecretPassword},
		`e.setAttribute("type", "pass" + "word")`:                      {SecretPassword},
		`r.current.type = on ? "text" : "password"`:                    {SecretPassword},
		`let t = "text"; t = "password"; x("input",{type:t})`:          {SecretPassword},
		`const p = {type:"text"}; p.type = f(); x("input",{...p})`:     {SecretPassword, SecretCard},
		`this is no script`:                                            {SecretPassword, SecretCard},
	} {
		if got := SecretKinds(maker + code); !slices.Equal(got, want) {
			t.Errorf("%s: %v", code, got)
		}
	}
}

func TestAScriptThatGoesRoundIsNotKnown(t *testing.T) {
	t.Parallel()
	for _, code := range []string{
		`const a = b, b = a; x("input",{type:a})`,
		`function F(p){return x(F,{...p})} function G(p){return x("input",{...p})} x(G,{...q}),x("p",{})`,
		`const a0 = c ? "a" : "b"; ` + strings.Repeat("a0 = a0 + a0;", 200) + `x("input",{type:a0})`,
		strings.Repeat("[", 3000) + strings.Repeat("]", 3000) + `;x("input",{type:z})`,
	} {
		if got := SecretKinds(maker + code); !slices.Contains(got, SecretPassword) {
			t.Errorf("%.60s: %v", code, got)
		}
	}
}

func FuzzSecretKinds(f *testing.F) {
	for _, s := range []string{
		`x("input",{type:"password"})`, `for (const [a,{b=1,...c}] of [[1,{b:"x"}]]) x("input",{type:b,...c})`,
		`const F=memo(({type:t="text",...r})=>x("input",{type:t,...r}));x(F,{type:"tel"})`, "`a${b}c`", `class A extends B { #x = 1; static { y } get z() { return 1 } }`,
		`try { a } catch { b } finally { c }`, `switch (a) { case 1: default: b }`, `[a, b.c] = d; ({ e } = f); a ||= 1`, `a?.b?.["c"]?.(d)`,
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, code string) {
		if len(code) > 1<<12 {
			return
		}
		for _, k := range SecretKinds(code) {
			if k != SecretPassword && k != SecretCard {
				t.Fatal(k)
			}
		}
	})
}
