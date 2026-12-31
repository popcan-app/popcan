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

	"github.com/popcan-app/popcan/internal/packs/first"
	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/serverapps/compose"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/serverapps/shelf/shelftest"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func realPacks(t *testing.T) []shelf.Packed {
	t.Helper()
	return did[[]shelf.Packed](t)(shelf.FromPacks(first.Packs()))
}

func appOf(t *testing.T, name string) shelf.App {
	t.Helper()
	for _, k := range realPacks(t) {
		if k.App.Name == name {
			return k.App
		}
	}
	t.Fatalf("no pack has %s", name)
	return shelf.App{}
}

func TestTheAppsOfThePacks(t *testing.T) {
	t.Parallel()
	real := did[*shelf.Shelf](t)(shelf.Embedded())
	names := []string{}
	for _, k := range realPacks(t) {
		a := k.App
		names = append(names, a.Name)
		p, _ := compose.Read(compose.Files{Compose: []byte(a.Compose)}, compose.Vars{PUID: "1000", PGID: "1000", TZ: "UTC"})
		if p.Web == nil || p.Title != a.Title || len(a.Icon) == 0 || len(a.Pictures) == 0 || len(a.About.MadeBy) == 0 || a.About.MadeBy[0].Maker == "" || a.About.MadeBy[0].Licence == "" || real.Category(string(a.Purpose)) == "" {
			t.Errorf("%s: %+v", a.Name, a.About)
		}
		for _, x := range a.Pictures {
			if x.Address(shelf.Source{}) == "" {
				t.Errorf("%s: %+v", a.Name, x)
			}
		}
	}
	if front := real.Front(); len(front.Start) == 0 || slices.ContainsFunc(append(front.Start, front.Featured), func(name string) bool { return !slices.Contains(names, name) }) {
		t.Errorf("the shop begins with %+v, and there are %v", front, names)
	}
	for _, p := range shelf.Purposes {
		if real.Category(string(p)) == "" {
			t.Errorf("no part of the shop has %s", p)
		}
	}
	for _, o := range real.Others() {
		if slices.Contains(names, o.Name) {
			t.Errorf("%s is in the list and in a pack", o.Name)
		}
	}
}

func TestTheNightTestsEveryProcessorTheAppsName(t *testing.T) {
	t.Parallel()
	night, err := os.ReadFile("../../../.github/workflows/shelf.yml")
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range realPacks(t) {
		a := k.App
		if line := "arch: [" + strings.Join(a.Processors, ", ") + "]"; !strings.Contains(string(night), line) {
			t.Errorf("%s names the processors %v, and the workflow Shelf tests others", a.Name, a.Processors)
		}
	}
}

// TestWhatTheTrialsTaughtTheFiles holds what a file lost would bring back only on a slow or busy server.
func TestWhatTheTrialsTaughtTheFiles(t *testing.T) {
	t.Parallel()
	for name, has := range map[string]string{
		"paperless": "init_command=PRAGMA journal_mode=WAL;PRAGMA synchronous=NORMAL;PRAGMA busy_timeout=60000;",
		"jellyfin":  "curl -fsS localhost:8096/System/Info/Public && curl -fsS localhost:8096/web/",
	} {
		if a := appOf(t, name); !strings.Contains(a.Compose, has) {
			t.Errorf("%s has no %q", name, has)
		}
	}
	for _, k := range realPacks(t) {
		a := k.App
		p, _ := compose.Read(compose.Files{Compose: []byte(a.Compose)}, compose.Vars{PUID: "1000", PGID: "1000", TZ: "UTC"})
		if p.Admin == nil {
			continue
		}
		steps := k.Test.SignIn
		if !slices.ContainsFunc(steps, func(q shelf.Request) bool { return q.Holds("login") }) || !slices.ContainsFunc(steps, func(q shelf.Request) bool { return q.Holds("password") }) {
			t.Errorf("%s: nothing says how Popcan tries the sign-in it makes", a.Name)
		}
	}
}

// TestTheMakersAppsAreNotPromised is about phone apps and extensions: the door asks for the sign-in of Popcan, which only a
// browser can pass, or for a key, which only an app with heads of its own can send.
func TestTheMakersAppsAreNotPromised(t *testing.T) {
	t.Parallel()
	promises := regexp.MustCompile(`(?i)extensions?\b|(music|news|bitwarden) apps|your phones|every device\b|your devices\b|every screen|computer and phone|with one press|with a link`)
	for _, k := range realPacks(t) {
		a := k.App
		p, _ := compose.Read(compose.Files{Compose: []byte(a.Compose)}, compose.Vars{PUID: "1000", PGID: "1000", TZ: "UTC"})
		if p.Web == nil || p.Web.SignIn == spec.SignInApp || len(p.Web.Open) > 0 {
			continue
		}
		for _, says := range append([]string{a.Text}, a.About.Does...) {
			if promises.MatchString(says) {
				t.Errorf("%s: %q", a.Name, says)
			}
		}
		if a.Name == "immich" {
			if says := a.About.Phones; !strings.Contains(says, "with a key") || !strings.Contains(says, "Custom proxy headers") {
				t.Errorf("%s: %q", a.Name, says)
			}
			continue
		}
		if says := a.About.Phones; says != "" && (!strings.Contains(says, "cannot sign in here yet") || !strings.Contains(says, "in the browser")) {
			t.Errorf("%s: %q", a.Name, says)
		}
	}
}

func TestTheJobsOfNextcloudRunBesideItsPage(t *testing.T) {
	t.Parallel()
	a := appOf(t, "nextcloud")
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

func TestAWrongListIsRefused(t *testing.T) {
	t.Parallel()
	from := fstest.MapFS{
		"mends/README.md": {},
		"more.json":       {Data: []byte(`{"source":{"name":"","page":"","files":"","commit":"","licence":""},"apps":[]}`)},
		"categories.json": {Data: []byte(`[{"id":"notes","of":["notes"],"words":["wiki"]}]`)},
		"icons.json":      {Data: []byte(`{}`)},
		"facts.json":      {Data: []byte(`{}`)},
		"shop.json":       {Data: []byte(`{"featured":"demo","start":[]}`)},
	}
	if _, err := shelf.Load(from); err != nil {
		t.Fatal(err)
	}
	for file, text := range map[string]string{
		"mends/nobody.yaml": "services: {}",
		"more.json":         `{"apps":[{"name":"x"}]}`,
		"categories.json":   `[{"id":"notes","of":[],"words":[]}]`,
		"icons.json":        `{"../x":{}}`,
		"facts.json":        `{"demo":{"site":"https://notes.example"}}`,
		"shop.json":         `{"featured":"../x","start":[]}`,
	} {
		broken := maps.Clone(from)
		broken[file] = &fstest.MapFile{Data: []byte(text)}
		if _, err := shelf.Load(broken); !errors.Is(err, shelf.ErrShelf) || !strings.Contains(err.Error(), file) {
			t.Errorf("%s: %v", file, err)
		}
	}
	if s := shelftest.New(t); len(s.Others()) != 2 || s.Source().Commit == "" {
		t.Error(s.Others())
	}
	if _, _, ok := shelftest.New(t).Mend(shelftest.Album + "\n"); ok {
		t.Error("a mend for another file")
	}
}

func TestThePurposesAreInTheFormOfAPack(t *testing.T) {
	t.Parallel()
	var told []shelf.Purpose
	for _, p := range packfile.Purposes {
		told = append(told, shelf.Purpose(p))
	}
	if !slices.Equal(told, shelf.Purposes) {
		t.Errorf("a pack knows %v, the shop %v", told, shelf.Purposes)
	}
}
