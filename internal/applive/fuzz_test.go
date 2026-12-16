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
		again, err := scan(out)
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

func TestBindKeepsLiteralsApart(t *testing.T) {
	for _, c := range []struct {
		q    string
		args []any
		want string
	}{
		{"select 1 -?, 2", []any{-5.0}, "select 1 - -5, 2"},
		{"select ?? from t", []any{"a", "b"}, "select 'a' 'b' from t"},
		{"select x? from t", []any{"00"}, "select x '00' from t"},
		{"select 1?", []any{5.0}, "select 1 5"},
		{"select ?.5", []any{5.0}, "select 5 .5"},
		{"select 'a'?", []any{"b"}, "select 'a' 'b'"},
		{"select * from t where a in (?,?) and b = ?", []any{1.0, "x", nil}, "select * from t where a in (1,'x') and b = NULL"},
	} {
		got, err := BindReadSQL(c.q, c.args)
		if err != nil || got != c.want {
			t.Errorf("%q: got %q %v, want %q", c.q, got, err, c.want)
		}
	}
}
