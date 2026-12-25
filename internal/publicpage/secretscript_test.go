package publicpage_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/publicpage"
)

func TestTheScriptOfAPageSaysWhatItAsksFor(t *testing.T) {
	t.Parallel()
	const field = `<input type="password" autoComplete="cc-number" />`
	plain := `export const meta = { title: "Hello", description: "A page" }
export default function Page() { return <main><h1>Hello</h1><input type="text" /></main> }
`
	for source, want := range map[string][]string{
		plain: {},
		strings.Replace(plain, `<input type="text" />`, field, 1): {publicpage.SecretPassword, publicpage.SecretCard},
	} {
		e := newEnv(t)
		e.edit(t, pollPath, source)
		if res := e.apply(t); !res.Applied {
			t.Fatalf("%+v", res)
		}
		p, err := e.pages.Get(t.Context(), "poll")
		if err != nil {
			t.Fatal(err)
		}
		got := publicpage.SecretKinds(p.Browser)
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) || p.SecretFields != (len(want) > 0) {
			t.Errorf("%v, %v, not %v", got, p.SecretFields, want)
		}
	}
}
