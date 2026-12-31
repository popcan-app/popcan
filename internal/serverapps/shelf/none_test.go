package shelf_test

import (
	"errors"
	"maps"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/serverapps/shelf/shelftest"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func TestTheTestOfAnAppWithoutAccounts(t *testing.T) {
	t.Parallel()
	good := map[string][]byte{}
	for name, f := range shelftest.Files(t, nil) {
		if in, ok := strings.CutPrefix(name, "packs/demo/"); ok {
			good[in] = f.Data
		}
	}
	good[packfile.ComposeFile] = []byte(`name: demo
services:
  web:
    image: docker.io/example/demo:1
    environment: {A: $web_key, B: $OTHER}
  more:
    image: docker.io/example/more:1
    profiles: [more]
x-popcan:
  version: 1
  first: none
  web: {service: web, port: 80, title: Demo}
  pages:
    more: {port: 81, title: More}
  parts:
    more: {name: More, text: One more.}
  secrets:
    web_key: {make: key}
    OTHER: {make: key}
`)
	const read = `"read":[{"method":"GET","path":"/","status":200}]`
	write := func(step string) string {
		return `{"write":[{"method":"POST","status":200,` + step + `}],` + read + `}`
	}
	for name, x := range map[string]struct{ text, says string }{
		"with its key":               {write(`"path":"/a","heads":{"X-Key":"{web_key}"},"body":"{web_key} {tz}"`), ""},
		"at another page":            {write(`"at":"more","path":"/a"`), ""},
		"at the main page":           {write(`"at":"web","path":"/a"`), ""},
		"at no page":                 {write(`"at":"other","path":"/a"`), "no page"},
		"a sign-in":                  {`{"signIn":[{"method":"GET","path":"/","status":200}],` + write(`"path":"/a"`)[1:], "no accounts"},
		"an enter":                   {`{"enter":{"frame":true},` + write(`"path":"/a"`)[1:], "no accounts"},
		"nothing to write":           {`{` + read + `}`, "write and read"},
		"a login":                    {write(`"path":"/a","body":"{login}"`), "{login}"},
		"a key in the address":       {write(`"path":"/a?k={web_key}"`), "could be read"},
		"a key in what is asked for": {write(`"path":"/a","has":["{web_key}"]`), "could be read"},
		"a key with another name":    {write(`"path":"/a","body":"{OTHER}"`), "OTHER"},
		"a key that is replaced":     {write(`"path":"/a","keep":{"web_key":"(.*)"}`), "keeps a word"},
	} {
		p := packfile.Pack{Files: maps.Clone(good)}
		p.Header, _ = packfile.Parse("demo", good[packfile.File])
		p.Server.Download["more"] = 1
		p.Files[packfile.TestFile] = []byte(x.text)
		_, _, err := shelf.FromPack(p)
		if x.says == "" && err != nil || x.says != "" && (!errors.Is(err, shelf.ErrShelf) || !strings.Contains(err.Error(), x.says)) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestWhatAsksAtAPartThatIsOffIsLeftOut(t *testing.T) {
	t.Parallel()
	all := shelf.Test{Write: []shelf.Request{{Path: "/a"}, {At: "web", Path: "/b"}, {At: "more", Path: "/c"}}}
	p := spec.Plan{Web: &spec.Web{Service: "web"}}
	if got := all.With(p).Write; len(got) != 2 || len(all.Write) != 3 {
		t.Errorf("%+v", got)
	}
	p.Pages = []spec.Page{{Service: "more"}}
	if got := all.With(p).Write; len(got) != 3 {
		t.Errorf("%+v", got)
	}
}
