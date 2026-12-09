package applive

import (
	"strings"
	"testing"
)

func FuzzCheckAndBind(f *testing.F) {
	for _, s := range []string{
		"select * from session", "select token from s where id = ?", "with q(a) as (select * from s) select a from q",
		"select 'it''s', \"a\"\"b\", [c], `d` from t -- x", "select x'00', 1e5, .5, ?, :a from t /* c */", "select '",
	} {
		f.Add(s, "it's")
	}
	sens := func(n string) bool { return strings.EqualFold(n, "token") }
	f.Fuzz(func(t *testing.T, q, arg string) {
		toks, err := tokenize(q)
		if err != nil {
			return
		}
		for _, tk := range toks {
			if tk.start < 0 || tk.end > len(q) || tk.start >= tk.end {
				t.Fatalf("token %+v of %q", tk, q)
			}
		}
		_ = checkSQL(toks, sens)
		if checkSQL(toks, sens) == nil {
			for _, tk := range toks {
				if (tk.kind == tIdent || tk.kind == tString) && strings.EqualFold(tk.text, "token") {
					t.Fatalf("credential name passed: %q", q)
				}
			}
		}
		n := 0
		for _, tk := range toks {
			if tk.kind == tParam {
				n++
			}
		}
		args := make([]any, n)
		for i := range args {
			args[i] = arg
		}
		out, err := bind(q, toks, args)
		if err != nil {
			return
		}
		again, err := tokenize(out)
		if err != nil {
			t.Fatalf("bound statement does not parse: %q", out)
		}
		for _, tk := range again {
			if tk.kind == tParam {
				t.Fatalf("parameter left in %q", out)
			}
		}
	})
}
