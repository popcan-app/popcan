package shelf_test

import (
	"errors"
	"maps"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/serverapps/compose"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/serverapps/shelf/shelftest"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func TestTheShelf(t *testing.T) {
	t.Parallel()
	real, err := shelf.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range append(real.Apps(), shelftest.New(t).Apps()...) {
		answers := map[string]string{}
		read := func() (spec.Plan, []spec.Line) {
			return compose.Read(compose.Files{Compose: []byte(a.Compose)}, compose.Vars{PUID: "1000", PGID: "1000", TZ: "UTC", Answers: answers})
		}
		_, lines := read()
		open := spec.Unanswered(lines)
		for _, name := range open {
			answers[name] = "x"
		}
		p, lines := read()
		if spec.Blocked(lines) || p.App != a.Name || p.Web == nil {
			t.Errorf("%s: %q %v", a.Name, p.App, lines)
			continue
		}
		for _, s := range p.Services {
			if !s.Image.Fixed() || s.Image.Tag == "" || s.Image.Tag == "latest" {
				t.Errorf("%s: %s names no version and digest", a.Name, s.Image)
			}
		}
		asks := len(open)
		for _, s := range p.Secrets {
			if s.Ask != "" {
				asks++
			}
		}
		if asks > shelf.MaxAsks {
			t.Errorf("%s asks %d things", a.Name, asks)
		}
	}
}

func TestTheNightTestsEveryProcessorTheAppsName(t *testing.T) {
	t.Parallel()
	real, err := shelf.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	night, err := os.ReadFile("../../../.github/workflows/shelf.yml")
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range real.Apps() {
		if line := "arch: [" + strings.Join(a.Processors, ", ") + "]"; !strings.Contains(string(night), line) {
			t.Errorf("%s names the processors %v, and the workflow Shelf tests others", a.Name, a.Processors)
		}
	}
}

// TestWhatTheTrialsTaughtTheFiles holds what a file lost would bring back only on a slow or busy server.
func TestWhatTheTrialsTaughtTheFiles(t *testing.T) {
	t.Parallel()
	real, err := shelf.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	for name, has := range map[string]string{
		"paperless": "init_command=PRAGMA journal_mode=WAL;PRAGMA synchronous=NORMAL;PRAGMA busy_timeout=60000;",
		"jellyfin":  "curl -fsS localhost:8096/System/Info/Public && curl -fsS localhost:8096/web/",
	} {
		if a, ok := real.App(name); !ok || !strings.Contains(a.Compose, has) {
			t.Errorf("%s has no %q", name, has)
		}
	}
	for _, a := range real.Apps() {
		p, _ := compose.Read(compose.Files{Compose: []byte(a.Compose)}, compose.Vars{PUID: "1000", PGID: "1000", TZ: "UTC"})
		if p.Admin == nil {
			continue
		}
		steps := real.Test(a.Name).SignIn
		if !slices.ContainsFunc(steps, func(q shelf.Request) bool { return q.Holds("login") }) || !slices.ContainsFunc(steps, func(q shelf.Request) bool { return q.Holds("password") }) {
			t.Errorf("%s: nothing says how Popcan tries the sign-in it makes", a.Name)
		}
	}
}

// TestTheMakersAppsAreNotPromised is about phone apps and extensions: the door asks for the sign-in of Popcan, which only a
// browser can pass.
func TestTheMakersAppsAreNotPromised(t *testing.T) {
	t.Parallel()
	real, err := shelf.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	promises := regexp.MustCompile(`(?i)extensions?\b|(music|news|bitwarden) apps|your phones|every device\b|your devices\b|every screen|computer and phone|with one press|with a link`)
	for _, a := range real.Apps() {
		p, _ := compose.Read(compose.Files{Compose: []byte(a.Compose)}, compose.Vars{PUID: "1000", PGID: "1000", TZ: "UTC"})
		if p.Web == nil || p.Web.SignIn == spec.SignInApp || len(p.Web.Open) > 0 {
			continue
		}
		for _, says := range append([]string{a.Text}, a.About.Does...) {
			if promises.MatchString(says) {
				t.Errorf("%s: %q", a.Name, says)
			}
		}
		if says := a.About.Phones; says != "" && (!strings.Contains(says, "cannot sign in here yet") || !strings.Contains(says, "in the browser")) {
			t.Errorf("%s: %q", a.Name, says)
		}
	}
}

func TestTheJobsOfNextcloudRunBesideItsPage(t *testing.T) {
	t.Parallel()
	real, err := shelf.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	a, _ := real.App("nextcloud")
	p, _ := compose.Read(compose.Files{Compose: []byte(a.Compose)}, compose.Vars{PUID: "1000", PGID: "1000", TZ: "UTC"})
	at := func(name string) spec.Service {
		i := slices.IndexFunc(p.Services, func(s spec.Service) bool { return s.Name == name })
		if i < 0 {
			t.Fatalf("no service %s", name)
		}
		return p.Services[i]
	}
	web, jobs := at("web"), at("jobs")
	if web.Image != jobs.Image || !slices.Equal(web.Mounts, jobs.Mounts) || !reflect.DeepEqual(jobs.Entrypoint, []spec.Text{spec.Plain("/cron.sh")}) {
		t.Errorf("%+v", jobs)
	}
	if !slices.ContainsFunc(jobs.Needs, func(n spec.Need) bool { return n.Service == "web" && n.Until == spec.Healthy }) {
		t.Error("the jobs begin before Nextcloud is installed")
	}
}

func TestARequestIsFilledAndItsAnswerRead(t *testing.T) {
	t.Parallel()
	q := shelf.Request{Method: "POST", Path: "/in?as={login}", Heads: map[string]string{"X-Key": "{password}"}, Form: map[string]string{"p": "{password}&"}, Status: 200, Has: []string{"hello"}, Keep: map[string]string{"token": `t=(\w+)`}}
	words := map[string]string{"login": "me", "password": "{login}"}
	path, heads, body := q.Filled(words)
	if path != "/in?as=me" || heads["X-Key"] != "{login}" || body != "p=%7Blogin%7D%26" || heads["Content-Type"] != "application/x-www-form-urlencoded" {
		t.Error(path, heads, body)
	}
	if !q.Holds("password") || q.Holds("address") {
		t.Error("which words it holds")
	}
	for _, x := range []struct {
		status int
		body   string
		ok     bool
	}{{200, "hello t=abc", true}, {401, "hello t=abc", false}, {200, "t=abc", false}, {200, "hello", false}} {
		if err := q.Takes(x.status, x.body, words); (err == nil) != x.ok || err != nil && strings.Contains(err.Error(), "abc") {
			t.Errorf("%d %q: %v", x.status, x.body, err)
		}
	}
	if words["token"] != "abc" {
		t.Error(words)
	}
}

func TestOnlyTheBytesSayWhatWasChecked(t *testing.T) {
	t.Parallel()
	s := shelftest.New(t)
	demo, ok := s.App("demo")
	if !ok || len(s.Apps()) != 1 || len(s.Others()) != 2 || len(s.Test("demo").Read) == 0 || s.Source().Commit == "" {
		t.Fatal(demo, ok)
	}
	if a, newest, ok := s.Of(demo.Compose); !ok || !newest || a.Name != "demo" {
		t.Error(a.Name, newest, ok)
	}
	for _, other := range []string{"", demo.Compose + "\n", strings.Replace(demo.Compose, "owner", "Owner", 1)} {
		if _, _, ok := s.Of(other); ok {
			t.Errorf("%q counts as checked", other)
		}
	}
	if _, _, ok := s.Mend(shelftest.Album + "\n"); ok {
		t.Error("a mend for another file")
	}
	var none shelf.Shelf
	if _, _, ok := none.Of(""); ok || len(none.Apps()) != 0 {
		t.Error("an empty shelf has an app")
	}
}

func TestAnEarlierFileIsKnown(t *testing.T) {
	t.Parallel()
	const before = "name: demo\n"
	from := fstest.MapFS{
		"apps/demo/compose.yaml": {Data: []byte("name: demo\nservices: {}\n")},
		"apps/demo/test.json":    {Data: []byte(`{"signIn":[{"method":"GET","path":"/","status":200}],"write":[{"method":"GET","path":"/","status":200}],"read":[{"method":"GET","path":"/","status":200}]}`)},
		"apps/demo/app.json":     {Data: []byte(`{"purpose":"notes","text":"Notes.","download":1,"disk":1,"processors":["amd64"],"earlier":["` + shelf.Sum(before) + `"]}`)},
		"mends/README.md":        {},
		"more.json":              {Data: []byte(`{"source":{"name":"","page":"","files":"","commit":"","licence":""},"apps":[]}`)},
		"categories.json":        {Data: []byte(`[{"id":"notes","of":["notes"],"words":["wiki"]}]`)},
		"icons.json":             {Data: []byte(`{}`)},
		"facts.json":             {Data: []byte(`{}`)},
		"shop.json":              {Data: []byte(`{"featured":"demo","start":[]}`)},
	}
	s, err := shelf.Load(from)
	if err != nil {
		t.Fatal(err)
	}
	if a, newest, ok := s.Of(before); !ok || newest || a.Name != "demo" {
		t.Error(a.Name, newest, ok)
	}
	for file, text := range map[string]string{
		"apps/demo/app.json":     `{"purpose":"other","text":"Notes.","download":1,"disk":1,"processors":["amd64"],"earlier":[]}`,
		"apps/demo/test.json":    `{"run":"sh"}`,
		"apps/demo/compose.yaml": "",
		"mends/nobody.yaml":      "services: {}",
		"more.json":              `{"apps":[{"name":"x"}]}`,
		"categories.json":        `[{"id":"notes","of":["news"],"words":[]}]`,
		"icons.json":             `{"../x":{}}`,
		"facts.json":             `{"demo":{"site":"http://notes.example"}}`,
		"shop.json":              `{"featured":"nobody","start":[]}`,
	} {
		broken := fstest.MapFS{}
		maps.Copy(broken, from)
		broken[file] = &fstest.MapFile{Data: []byte(text)}
		if _, err := shelf.Load(broken); !errors.Is(err, shelf.ErrShelf) || !strings.Contains(err.Error(), file) {
			t.Errorf("%s: %v", file, err)
		}
	}
	for about, want := range map[string]bool{
		`{"site":"https://notes.example","reach":{"own":"Notes.","shared:Media":"Films."}}`: true,
		`{"site":"http://notes.example"}`: false, `{"code":"https://me@notes.example"}`: false, `{"code":"javascript:alert(1)"}`: false,
		`{"does":[""]}`: false, `{"does":["a","b","c","d","e"]}`: false, `{"reach":{"phone":"x"}}`: false, `{"reach":{"own":""}}`: false,
		`{"phones":"` + strings.Repeat("x", 201) + `"}`: false,
	} {
		other := maps.Clone(from)
		other["apps/demo/app.json"] = &fstest.MapFile{Data: []byte(strings.Replace(string(from["apps/demo/app.json"].Data), "{", `{"about":`+about+",", 1))}
		if _, err := shelf.Load(other); (err == nil) != want {
			t.Errorf("%s: %v", about, err)
		}
	}
	if slices.Contains(shelf.Purposes, "") {
		t.Error("a purpose without a name")
	}
	for _, p := range shelf.Purposes {
		if !strings.Contains(string(packfile.Schema()), string(p)) {
			t.Errorf("people who write a pack are not told of the purpose %s", p)
		}
	}
}

func TestASignInNamesWhoseItIs(t *testing.T) {
	t.Parallel()
	const one = `[{"method":"GET","path":"/","status":200}]`
	for steps, want := range map[string]bool{
		`{"path":"/in","body":"{login} {password}","status":200}`:           true,
		`{"path":"/in","body":"owner {password}","status":200}`:             false,
		`{"path":"/in?u={login}","body":"{password}","status":200}`:         true,
		`{"path":"@evil.example/{login}","body":"{password}","status":200}`: false,
		`{"path":"/in","status":200,"keep":{"login":"(.*)"}}`:               false,
		`{"path":"/in","status":200,"keep":{"password":"(.*)"}}`:            false,
	} {
		from := fstest.MapFS{
			"apps/demo/compose.yaml": {Data: []byte("name: demo\nservices: {}\n")},
			"apps/demo/test.json":    {Data: []byte(`{"signIn":` + one + `,"write":` + one + `,"read":` + one + `,"enter":{"steps":[` + steps + `]}}`)},
			"apps/demo/app.json":     {Data: []byte(`{"purpose":"notes","text":"Notes.","download":1,"disk":1,"processors":["amd64"],"earlier":[]}`)},
			"mends/README.md":        {},
			"more.json":              {Data: []byte(`{"source":{"name":"","page":"","files":"","commit":"","licence":""},"apps":[]}`)},
			"categories.json":        {Data: []byte(`[{"id":"notes","of":["notes"],"words":[]}]`)},
			"icons.json":             {Data: []byte(`{}`)},
			"facts.json":             {Data: []byte(`{}`)},
			"shop.json":              {Data: []byte(`{"featured":"demo","start":[]}`)},
		}
		if _, err := shelf.Load(from); (err == nil) != want {
			t.Errorf("%s: %v", steps, err)
		}
	}
}
