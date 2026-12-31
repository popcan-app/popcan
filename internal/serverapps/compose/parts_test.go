package compose

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

const films = `name: films
services:
  search:
    image: example.org/search:1
    environment: {KEY: $search_key, SERIES: $PopcanPart_series}
    volumes: ["./search:/config"]
    depends_on: {torrents: {condition: service_started, required: false}}
  series:
    image: example.org/series:1
    profiles: [series]
    environment: {KEY: $series_key}
    volumes: ["./series:/config", "/DATA/Media:/data"]
  torrents:
    image: example.org/torrents:1
    profiles: [torrents]
    volumes: ["./torrents:/config", "/DATA/Media/Downloads:/downloads"]
    configs: [limits]
  usenet:
    image: example.org/usenet:1
    profiles: [usenet]
    environment: {WHERE: $UNKNOWN}
    volumes: ["./usenet:/config"]
configs: {limits: {content: "key = $torrents_key"}}
x-popcan:
  version: 1
  parts:
    series: {name: Series, text: Looks for new episodes., default: true, needs: [torrents, usenet]}
    torrents: {name: Torrents, text: Downloads from other people.}
    usenet: {name: Usenet, text: Downloads from file servers.}
  web: {service: search, port: 9696, title: Search sources}
  pages:
    series: {port: 8989, title: Series}
    torrents: {port: 8080, title: Torrents, host: torrents}
  first: none
  folders: [/DATA/Media/Series]
  takes: torrents
  secrets:
    search_key: {make: key}
    series_key: {make: key}
    torrents_key: {make: key}
    usenet_key: {make: key}
    relay: {ask: Password of the mail server}
  start:
    - {from: ./files/torrents.conf, to: ./torrents/torrents.conf}
    - {from: ./files/usenet.ini, to: ./usenet/usenet.ini}
  fill: [./files/usenet.ini]
  copies:
    databases:
      - {service: search, kind: sqlite}
      - {service: series, kind: sqlite}
    stop: [torrents]
    folders: {torrents: skip}
  connect: [{from: usenet, app: wiki, service: db}]
  storage:
    pictures:
      ask: Pictures
      set: {search: {A: b}, series: {A: b}}
x-popcan-pack:
  title: Films and series
  setup:
    settings:
      - name: folder
        says: The folder Series
        at: series
        heads: {X-Key: "{series_key}"}
        do: [{path: /api/folder, body: '{"path":"/data/Series"}', status: 201}]
        check: {path: /api/folder, has: ["/data/Series"]}
      - name: torrents
        says: Series fetches with Torrents
        at: series
        with: [torrents]
        heads: {X-Key: "{series_key}"}
        do:
          - {path: /api/client, body: '{"key":"{torrents_key}"}', heads: {x-key: other}}
        check: {path: /api/client}
      - name: search
        says: The search is used for Series
        with: [series]
        heads: {X-Key: "{search_key}"}
        do: [{method: PUT, path: /api/app, form: {key: "{series_key}"}}]
        check: {path: /api/app}
`

func filmsOwn() map[string]Own {
	own := map[string]Own{}
	for name, text := range map[string]string{"torrents.conf": "a=b", "usenet.ini": "key=$usenet_key"} {
		own[name] = Own{Sum: strings.Repeat("a", 64), Size: int64(len(text)), Text: text}
	}
	return own
}

func on(parts ...string) []byte {
	uses := map[string]bool{}
	for _, id := range parts {
		uses[id] = true
	}
	b, err := SetChoices(nil, uses, nil)
	if err != nil {
		panic(err)
	}
	return b
}

func filmsWith(t *testing.T, answers map[string]string, parts ...string) (spec.Plan, []spec.Line) {
	t.Helper()
	vars := berlin
	vars.Answers = answers
	return Read(Files{Compose: []byte(films), Override: on(parts...), Own: filmsOwn()}, vars)
}

func namesOf[T any](all []T, name func(T) string) string {
	out := []string{}
	for _, x := range all {
		out = append(out, name(x))
	}
	return strings.Join(out, " ")
}

func shape(p spec.Plan) map[string]string {
	return map[string]string{
		"services":  namesOf(p.Services, func(s spec.Service) string { return s.Name }),
		"pages":     namesOf(p.Pages, func(x spec.Page) string { return x.Service }),
		"secrets":   namesOf(p.Secrets, func(s spec.Secret) string { return s.Name }),
		"databases": namesOf(p.Copies.Databases, func(d spec.Database) string { return d.Service }),
		"stop":      strings.Join(p.Copies.Stop, " "),
		"skipped":   namesOf(p.Copies.Folders, func(f spec.FolderCopy) string { return f.Folder }),
		"connect":   namesOf(p.Connect, func(c spec.Connection) string { return c.From }),
		"start":     namesOf(p.Start, func(s spec.StartCopy) string { return s.To }),
		"files":     namesOf(p.Files, func(f spec.File) string { return f.Path }),
		"configs":   namesOf(p.Configs, func(c spec.Config) string { return c.Name }),
		"settings":  namesOf(p.Settings, func(s spec.Setting) string { return s.Name }),
		"set":       strings.Join(slices.Sorted(maps.Keys(p.Storage[0].Set)), " "),
		"wanted":    strings.Join(p.Wanted, " "),
		"takes":     p.Takes,
		"lacking":   strings.Join(spec.PartsLacking(p), " "),
	}
}

func TestWhatNamesAPartThatIsOffGoesWithIt(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		on      []string
		answers map[string]string
		want    map[string]string
	}{
		{nil, nil, map[string]string{
			"services": "search", "secrets": "relay search_key", "databases": "search", "skipped": "torrents", "set": "search",
		}},
		{[]string{"series"}, nil, map[string]string{
			"services": "search series", "pages": "series", "secrets": "relay search_key series_key", "databases": "search series",
			"skipped": "torrents", "settings": "folder search", "set": "search series", "wanted": "Media/Series", "lacking": "series",
		}},
		{[]string{"torrents"}, nil, map[string]string{
			"services": "search torrents", "pages": "torrents", "secrets": "relay search_key torrents_key", "databases": "search", "stop": "torrents",
			"skipped": "torrents", "start": "torrents/torrents.conf", "files": "torrents.conf", "configs": "limits", "set": "search", "takes": "torrents",
		}},
		{[]string{"series", "torrents", "usenet"}, map[string]string{"UNKNOWN": "x"}, map[string]string{
			"services": "search series torrents usenet", "pages": "series torrents", "secrets": "relay search_key series_key torrents_key usenet_key",
			"databases": "search series", "stop": "torrents", "skipped": "torrents", "connect": "usenet", "start": "torrents/torrents.conf usenet/usenet.ini",
			"files": "torrents.conf usenet.ini", "configs": "limits", "settings": "folder torrents search", "set": "search series",
			"wanted": "Media/Series", "takes": "torrents",
		}},
	} {
		p, lines := filmsWith(t, c.answers, c.on...)
		if spec.Blocked(lines) || p.App == "" {
			t.Errorf("%v: %+v", c.on, lines)
			continue
		}
		for name, got := range shape(p) {
			if got != c.want[name] {
				t.Errorf("%v: %s are %q, want %q", c.on, name, got, c.want[name])
			}
		}
		for _, l := range lines {
			if l.Code == spec.OnlyOnRequest || l.Code == spec.UnknownService || l.Code == spec.FileUnused {
				t.Errorf("%v: %+v", c.on, l)
			}
		}
		if got := env(t, p, "search"); !strings.HasSuffix(got, fmt.Sprintf("SERIES=%t", slices.Contains(c.on, "series"))) {
			t.Errorf("%v: %s", c.on, got)
		}
		if len(p.Parts) != 3 || p.Parts[0].ID != "series" || p.Parts[1].Use != slices.Contains(c.on, "torrents") || !slices.Equal(p.Parts[2].Services, []string{"usenet"}) {
			t.Errorf("%v: %+v", c.on, p.Parts)
		}
		b, err := spec.Encode(p)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := spec.Decode(b); err != nil {
			t.Errorf("%v: the plan does not come back", c.on)
		}
		for i := range p.Services {
			p.Services[i].Image.Digest = "sha256:" + strings.Repeat("0", 64)
		}
		if err := spec.Check(p); err != nil {
			t.Errorf("%v: no machine runs it", c.on)
		}
	}
}

func TestAPartThatIsOffAsksForNothing(t *testing.T) {
	t.Parallel()
	file := strings.NewReplacer(
		"\"./usenet:/config\"", "\"${USENET_AT}:/config\"", "{torrents: skip}", "{usenet: skip}", "takes: torrents", "takes: usenet",
		"[/DATA/Media/Series]", "[/DATA/News/Series]").Replace(films)
	vars := berlin
	for _, answers := range []map[string]string{nil, {"USENET_AT": "./usenet", "UNKNOWN": "x"}} {
		vars.Answers = answers
		p, lines := Read(Files{Compose: []byte(file), Own: filmsOwn()}, vars)
		if answers == nil && (spec.Blocked(lines) || len(p.Services) != 1 || p.Copies.Folders[0].Folder != "usenet" || len(p.Start) != 0 || p.Takes != "") {
			t.Errorf("%+v", lines)
		}
		if answers != nil && !slices.Contains(codes(lines), spec.FolderOutside) {
			t.Errorf("%+v", lines)
		}
	}
}

func TestThePageOfAnotherStoreIsInNoPartEither(t *testing.T) {
	t.Parallel()
	file := `name: demo
services:
  web: {image: "example.org/web:1", profiles: [page], ports: ["80:80"]}
  db: {image: "example.org/db:1"}
x-popcan: {version: 1, parts: {page: {name: Page, text: The page.}}}
x-casaos: {main: web, port_map: "80"}
`
	if _, lines := Read(Files{Compose: []byte(file), Override: on("page")}, berlin); !slices.Contains(codes(lines), spec.PageInPart) {
		t.Errorf("%+v", lines)
	}
}

func TestNoLineMeansOff(t *testing.T) {
	t.Parallel()
	for _, over := range []string{"", "x-popcan: {parts: {series: }}\n", "x-popcan: {parts: {series: {use: false}}}\n", "x-popcan: {parts: }\n"} {
		p, lines := Read(Files{Compose: []byte(films), Override: []byte(over), Own: filmsOwn()}, berlin)
		if spec.Blocked(lines) || len(p.Services) != 1 {
			t.Errorf("%q: %+v", over, lines)
		}
	}
	p, lines := Read(Files{Compose: []byte(films), Override: []byte("x-popcan: {parts: {serial: {use: true}}}\n"), Own: filmsOwn()}, berlin)
	if len(p.Services) != 1 || !slices.ContainsFunc(lines, func(l spec.Line) bool {
		return l.Answer == spec.Dropped && l.Code == spec.UnknownPart && l.Detail == "serial"
	}) {
		t.Errorf("a line for a part nobody has: %+v", lines)
	}
	if got := Defaults([]byte(films)); len(got) != 3 || !got["series"] || got["torrents"] {
		t.Error(got)
	}
}

func TestATypingErrorIsNeverAPartThatIsOff(t *testing.T) {
	t.Parallel()
	for name, x := range map[string]struct {
		old, now string
		code     spec.Code
	}{
		"a page":              {"    torrents: {port", "    torents: {port", spec.UnknownService},
		"a database":          {"{service: series, kind", "{service: serie, kind", spec.UnknownService},
		"a stop":              {"stop: [torrents]", "stop: [torents]", spec.UnknownService},
		"a connection":        {"from: usenet", "from: usnet", spec.UnknownService},
		"a slot":              {"series: {A: b}", "serie: {A: b}", spec.UnknownService},
		"a place to copy to":  {"./usenet/usenet.ini}", "./usnet/usenet.ini}", spec.StartFolder},
		"a folder of copies":  {"{torrents: skip}", "{torents: skip}", spec.UnknownFolder},
		"a folder to take":    {"takes: torrents", "takes: torents", spec.UnknownFolder},
		"a wanted folder":     {"[/DATA/Media/Series]", "[/DATA/Medai/Series]", spec.FolderOutside},
		"a page of a setting": {"at: series\n        heads", "at: serie\n        heads", spec.UnknownService},
		"a part of a setting": {"with: [torrents]", "with: [torents]", spec.UnknownPart},
		"a need":              {"needs: [torrents, usenet]", "needs: [torents, usenet]", spec.UnknownPart},
		"a profile":           {"profiles: [torrents]", "profiles: [torents]", spec.EmptyPart},
		"a service to wait":   {"{torrents: {condition", "{torents: {condition", ""},
	} {
		file := strings.Replace(films, x.old, x.now, 1)
		if file == films {
			t.Fatal(name, "changes nothing")
		}
		_, lines := Read(Files{Compose: []byte(file), Own: filmsOwn()}, berlin)
		if x.code != "" && !slices.Contains(codes(lines), x.code) || x.code == "" && !slices.ContainsFunc(lines, func(l spec.Line) bool { return l.Code == spec.UnknownService && l.Answer == spec.Dropped }) {
			t.Errorf("%s: %+v", name, lines)
		}
	}
}

func TestEachRuleOfPartsIsHeld(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("a", spec.MaxPartText+1)
	var nine strings.Builder
	nine.WriteString("  parts:\n")
	for i := range spec.MaxParts + 1 {
		fmt.Fprintf(&nine, "    p%d: {name: A, text: B}\n", i)
	}
	for name, x := range map[string]struct {
		old, now, over string
		code           spec.Code
		at             string
	}{
		"a part no program belongs to": {"  web: {service: search", "    empty: {name: A, text: B}\n  web: {service: search", "", spec.EmptyPart, "x-popcan.parts.empty"},
		"a program of two parts":       {"profiles: [torrents]", "profiles: [torrents, usenet]", "", spec.TwoParts, "services.torrents.profiles"},
		"a part and an old profile":    {"profiles: [torrents]", "profiles: [torrents, debug]", "", spec.TwoParts, "services.torrents.profiles"},
		"two by the owner's file":      {"", "", "services: {torrents: {profiles: [usenet]}}\n", spec.TwoParts, "services.torrents.profiles"},
		"nothing that stays":           {"    image: example.org/search:1\n", "    image: example.org/search:1\n    profiles: [series]\n", "", spec.NothingFixed, "x-popcan.parts"},
		"the main page in a part":      {"service: search, port: 9696", "service: series, port: 9696", "", spec.PageInPart, "x-popcan.web.service"},
		"a need that cannot be met":    {"required: false", "required: true", "", spec.HardNeed, "services.search.depends_on"},
		"a need of the short form":     {"depends_on: {torrents: {condition: service_started, required: false}}", "depends_on: [torrents]", "", spec.HardNeed, "services.search.depends_on"},
		"a need across parts":          {"    environment: {KEY: $series_key}\n", "    environment: {KEY: $series_key}\n    depends_on: [torrents]\n", "", spec.HardNeed, "services.series.depends_on"},
		"needs itself":                 {"needs: [torrents, usenet]", "needs: [series]", "", spec.NeedsItself, "x-popcan.parts.series.needs"},
		"nine parts":                   {"  parts:\n", nine.String(), "", spec.TooMuch, "x-popcan.parts"},
		"no name":                      {"name: Torrents, ", "", "", spec.Missing, "x-popcan.parts.torrents"},
		"no text":                      {", text: Downloads from other people.", "", "", spec.Missing, "x-popcan.parts.torrents"},
		"a long name":                  {"name: Torrents,", "name: " + long[:spec.MaxPartName+1] + ",", "", spec.AboveLimit, "x-popcan.parts.torrents.name"},
		"a long text":                  {"Downloads from other people.", long, "", spec.AboveLimit, "x-popcan.parts.torrents.text"},
		"a name for no value":          {"    torrents: {name", "    Torrents: {name", "", spec.BadName, "x-popcan.parts.Torrents"},
		"another field":                {"{name: Torrents,", "{group: a, name: Torrents,", "", spec.UnknownLine, "x-popcan.parts.torrents.group"},
		"the choice in the file":       {"{name: Torrents,", "{use: true, name: Torrents,", "", spec.WrongPlace, "x-popcan.parts.torrents.use"},
		"another name by the owner":    {"", "", "x-popcan: {parts: {torrents: {name: Mine}}}\n", spec.WrongPlace, "x-popcan.parts.torrents.name"},
		"a part taken out":             {"", "", "x-popcan: {parts: {torrents: !reset }}\n", spec.WrongPlace, "x-popcan.parts.torrents"},
		"all parts taken out":          {"", "", "x-popcan: {parts: !reset }\n", spec.WrongPlace, "x-popcan.parts"},
		"a choice of no kind":          {"", "", "x-popcan: {parts: {torrents: {use: maybe}}}\n", spec.BadValue, "x-popcan.parts.torrents.use"},
	} {
		if name == "nine parts" {
			x.old, x.now = films[strings.Index(films, "  parts:\n"):strings.Index(films, "  web: {service")], nine.String()
		}
		file := strings.Replace(films, x.old, x.now, 1)
		if file == films && x.over == "" {
			t.Fatal(name, "changes nothing")
		}
		p, lines := Read(Files{Compose: []byte(file), Override: []byte(x.over), Own: filmsOwn()}, berlin)
		if p.App != "" || !slices.ContainsFunc(lines, func(l spec.Line) bool { return l.Answer == spec.Refused && l.Code == x.code && l.Path == x.at }) {
			t.Errorf("%s: %+v", name, lines)
		}
	}
}

func TestAFaultOfAPartStandsInTheFileOfTheApp(t *testing.T) {
	t.Parallel()
	file := strings.Replace(films, "  web: {service: search", "    empty: {name: A, text: B}\n  web: {service: search", 1)
	before, _, _ := strings.Cut(file, "    empty:")
	at := strings.Count(before, "\n") + 1
	_, lines := Read(Files{Compose: []byte(file), Override: []byte("x-popcan: {parts: {empty: {use: true}}}\n"), Own: filmsOwn()}, berlin)
	if !slices.ContainsFunc(lines, func(l spec.Line) bool { return l.Code == spec.EmptyPart && l.File == File && l.Line == at }) {
		t.Errorf("%+v", lines)
	}
}

func TestPagesAndFoldersAndNoAccounts(t *testing.T) {
	t.Parallel()
	var many strings.Builder
	for i := range spec.MaxWanted + 1 {
		fmt.Fprintf(&many, ", /DATA/Media/Series/%d", i)
	}
	for name, x := range map[string]struct {
		old, now string
		code     spec.Code
		at       string
	}{
		"pages beside accounts":       {"  first: none\n", "", spec.Missing, "x-popcan.pages"},
		"pages without a main one":    {"  web: {service: search, port: 9696, title: Search sources}\n", "", spec.Missing, "x-popcan.pages"},
		"a main page without a title": {", title: Search sources", "", spec.Missing, "x-popcan.web"},
		"a page without a title":      {"series: {port: 8989, title: Series}", "series: {port: 8989}", spec.Missing, "x-popcan.pages.series"},
		"a page without a port":       {"series: {port: 8989, title: Series}", "series: {title: Series}", spec.Missing, "x-popcan.pages.series"},
		"a long title":                {"title: Series}", "title: " + strings.Repeat("a", spec.MaxPageTitle+1) + "}", spec.AboveLimit, "x-popcan.pages.series.title"},
		"the main page again":         {"    series: {port: 8989", "    search: {port: 8989", spec.NameTaken, "x-popcan.pages.search"},
		"a name for no address":       {"    series: {port: 8989", "    My_Series: {port: 8989", spec.BadName, "x-popcan.pages.My_Series"},
		"another field":               {"title: Series}", "title: Series, outside: true}", spec.UnknownLine, "x-popcan.pages.series.outside"},
		"an account":                  {"  first: none\n", "  first: none\n  admin: {login: a, password: \"stash:films/relay\"}\n", spec.NoAccounts, "x-popcan.admin"},
		"a sign-in":                   {"  setup:\n", "  setup:\n    signin: {way: oidc}\n", spec.NoAccounts, "x-popcan-pack.setup.signin"},
		"the app's own sign-in":       {"title: Search sources", "title: Search sources, signin: app", spec.NoAccounts, "x-popcan.web.signin"},
		"open outside":                {"title: Search sources", "title: Search sources, outside: true", spec.NoAccounts, "x-popcan.web.outside"},
		"an open path":                {"title: Search sources", "title: Search sources, open: [/api]", spec.NoAccounts, "x-popcan.web.open"},
		"a folder that is mounted":    {"[/DATA/Media/Series]", "[/DATA/Media/Downloads]", spec.AlreadySo, "x-popcan.folders[0]"},
		"a folder of nobody":          {"[/DATA/Media/Series]", "[/DATA/Photos/Series]", spec.FolderOutside, "x-popcan.folders[0]"},
		"a folder that is only read":  {"/DATA/Media:/data", "/DATA/Media:/data:ro", spec.FolderOutside, "x-popcan.folders[0]"},
		"a folder of another app":     {"[/DATA/Media/Series]", "[/DATA/AppData/x]", spec.BadValue, "x-popcan.folders[0]"},
		"a folder of the machine":     {"[/DATA/Media/Series]", "[/etc/x]", spec.BadValue, "x-popcan.folders[0]"},
		"a folder that climbs":        {"[/DATA/Media/Series]", "[/DATA/Media/../Series]", spec.PathUp, "x-popcan.folders[0]"},
		"thirteen folders":            {"[/DATA/Media/Series]", "[/DATA/Media/Series" + many.String() + "]", spec.TooMuch, "x-popcan.folders[12]"},
	} {
		file := strings.Replace(films, x.old, x.now, 1)
		if file == films {
			t.Fatal(name, "changes nothing")
		}
		_, lines := Read(Files{Compose: []byte(file), Override: on("series", "torrents"), Own: filmsOwn()}, berlin)
		if !slices.ContainsFunc(lines, func(l spec.Line) bool { return l.Answer == spec.Refused && l.Code == x.code && l.Path == x.at }) {
			t.Errorf("%s: %+v", name, lines)
		}
	}
}

func TestTheBlockOfAPackIsRead(t *testing.T) {
	t.Parallel()
	_, setup, _ := strings.Cut(films, "  setup:\n")
	p, lines := filmsWith(t, nil, "series", "torrents")
	if spec.Blocked(lines) || p.Title != "Films and series" || len(p.Settings) != 3 {
		t.Fatalf("%+v", lines)
	}
	folder, client, search := p.Settings[0], p.Settings[1], p.Settings[2]
	if folder.At != "series" || folder.Do[0].Method != http.MethodPost || folder.Do[0].Status != 201 || folder.Do[0].Heads["X-Key"] != "{series_key}" ||
		folder.Check.Method != http.MethodGet || folder.Check.Status != 200 || folder.Check.Heads["X-Key"] != "{series_key}" {
		t.Errorf("%+v %+v", folder, folder.Check)
	}
	if h := client.Do[0].Heads; len(h) != 1 || h["x-key"] != "other" || !slices.Equal(client.With, []string{"torrents"}) {
		t.Errorf("a step cannot set the head again: %v", h)
	}
	if search.At != "" || search.Do[0].Method != http.MethodPut {
		t.Errorf("%+v", search)
	}
	if w := p.SecretWords(); !slices.Equal(w, []string{"search_key", "series_key", "torrents_key"}) {
		t.Error(w)
	}
	casa := strings.Replace(films, "x-popcan-pack:\n  title: Films and series", "x-casaos: {title: Other}\nx-popcan-pack:\n  title: Mine", 1)
	if p, _ := Read(Files{Compose: []byte(casa), Own: filmsOwn()}, berlin); p.Title != "Mine" {
		t.Error(p.Title)
	}
	for name, x := range map[string]struct {
		old, now string
		code     spec.Code
		at       string
	}{
		"a program without a page":  {"    torrents: {port: 8080, title: Torrents, host: torrents}\n", "", spec.NoPage, "x-popcan-pack.setup.settings[2].at"},
		"a secret in a path":        {"path: /api/app, form", "path: \"/api/{search_key}\", form", spec.SecretHere, "x-popcan-pack.setup.settings[2].do[0].path"},
		"a secret in an answer":     {"has: [\"/data/Series\"]", "has: [\"{series_key}\"]", spec.SecretHere, "x-popcan-pack.setup.settings[0].check.has[0]"},
		"a secret for people":       {"says: The folder Series", "says: \"The key {series_key}\"", spec.BadValue, "x-popcan-pack.setup.settings[0].says"},
		"a secret named as a word":  {"    relay: {ask", "    password: {make: key}\n    who: {ask", spec.NameTaken, "x-popcan.secrets.password"},
		"a misspelt secret":         {"heads: {X-Key: \"{search_key}\"}", "heads: {X-Key: \"{serch_key}\"}", spec.UnknownVariable, "x-popcan-pack.setup.settings[2].heads.X-Key"},
		"the owner without one":     {"body: '{\"path\":\"/data/Series\"}'", "body: '{password}'", spec.UnknownVariable, "x-popcan-pack.setup.settings[0].do[0].body"},
		"a step that keeps one":     {"check: {path: /api/app}", "check: {path: /api/app, keep: {search_key: \"(a)\"}}", spec.BadName, "x-popcan-pack.setup.settings[2].check.keep.search_key"},
		"another line in the block": {"  title: Films and series\n", "  name: Films\n", spec.UnknownLine, "x-popcan-pack.name"},
		"nothing to do":             {"  setup:\n" + setup, "  setup: {}\n", spec.WrongForm, "x-popcan-pack.setup"},
	} {
		file := strings.Replace(films, x.old, x.now, 1)
		if name == "a program without a page" {
			file = strings.Replace(file, "        with: [series]\n", "        at: torrents\n", 1)
		}
		if file == films {
			t.Fatal(name, "changes nothing")
		}
		_, lines := Read(Files{Compose: []byte(file), Override: on("series", "torrents"), Own: filmsOwn()}, berlin)
		if !slices.ContainsFunc(lines, func(l spec.Line) bool { return l.Answer == spec.Refused && l.Code == x.code && l.Path == x.at }) {
			t.Errorf("%s: %+v", name, lines)
		}
	}
}

func TestARefusalOfAPartNamesItsOwnLine(t *testing.T) {
	t.Parallel()
	var many strings.Builder
	for i := range MaxServices {
		fmt.Fprintf(&many, "  s%d: {image: \"example.org/s:1\", profiles: [usenet]}\n", i)
	}
	for name, x := range map[string]struct {
		old, now, over string
		on             []string
		code           spec.Code
		line           string
	}{
		"a sign-in without accounts": {"  setup:\n", "  setup:\n    signin:\n      way: oidc\n", "", nil, spec.NoAccounts, "    signin:"},
		"open paths without them":    {"title: Search sources}", "title: Search sources,\n    open:\n      [/api]}", "", nil, spec.NoAccounts, "    open:"},
		"more programs than allowed": {"configs: {limits", many.String() + "configs: {limits", "", nil, spec.TooMuch, "  search:"},
		"a need behind another file": {
			"depends_on: {torrents: {condition: service_started, required: false}}", "depends_on: [torrents]",
			"services: {search: {depends_on: {series: {required: false}}}}\n", nil, spec.HardNeed, "    depends_on: [torrents]",
		},
		"a part of a later setting": {"with: [series]", "with: [series, torents]", "", []string{"series"}, spec.UnknownPart, "        with: [series, torents]"},
		"a secret that is no word": {
			"      - name: search\n", "      - name: long\n        says: Long\n        do: [{path: /a, body: \"{Relay_Key}\"}]\n        check: {path: /a}\n      - name: search\n",
			"x-popcan: {secrets: {Relay_Key: {make: key}}}\n", nil, spec.BadName, "        do: [{path: /a, body: \"{Relay_Key}\"}]",
		},
	} {
		file := strings.Replace(films, x.old, x.now, 1)
		over := x.over
		if x.on != nil {
			over = string(on(x.on...))
		}
		_, lines := Read(Files{Compose: []byte(file), Override: []byte(over), Own: filmsOwn()}, berlin)
		var got []spec.Line
		for _, l := range lines {
			if l.Answer == spec.Refused && l.Code != spec.Missing {
				got = append(got, l)
			}
		}
		if len(got) != 1 || got[0].Code != x.code || !strings.HasPrefix(strings.Split(file, "\n")[got[0].Line-1], x.line) {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestAPartThatIsOffLeavesNothingBehind(t *testing.T) {
	t.Parallel()
	file := strings.NewReplacer(
		"set: {search: {A: b}, series: {A: b}}", "needed: true\n      set: {series: {A: b}}",
		"    configs: [limits]\n", "    configs: [limits]\n    secrets: [token]\n", "configs: {limits", "secrets: {token: {file: ./files/torrents.conf}}\nconfigs: {limits",
		"needs: [torrents, usenet]", "needs: [torrents, usenet, torrents]").Replace(films)
	has := func(lines []spec.Line, code spec.Code) bool {
		return slices.ContainsFunc(lines, func(l spec.Line) bool { return l.Code == code })
	}
	for over, slots := range map[string]int{"": 0, "x-popcan: {storage: {pictures: {use: false}}}\n": 0, "x-popcan: {storage: {pictures: {use: true}}}\n": 1} {
		p, lines := Read(Files{Compose: []byte(file), Override: []byte(over), Own: filmsOwn()}, berlin)
		if spec.Blocked(lines) || len(p.Storage) != slots || has(lines, spec.LooksSecret) || has(lines, spec.OwnBucket) != (slots > 0) {
			t.Errorf("%q: %+v %+v", over, p.Storage, lines)
		} else if len(p.Parts[0].Needs) != 2 {
			t.Errorf("%v", p.Parts[0].Needs)
		}
	}
	casa := `name: demo
services:
  web: {image: "example.org/web:1", profiles: [page], ports: ["80:80"]}
  db: {image: "example.org/db:1"}
x-popcan: {version: 1, parts: {page: {name: Page, text: The page.}}}
x-casaos: {main: web, port_map: "80"}
`
	if _, lines := Read(Files{Compose: []byte(casa)}, berlin); !slices.Contains(codes(lines), spec.PageInPart) {
		t.Errorf("the page is gone and nobody says so: %+v", lines)
	}
}

func TestTheOldPlaceOfTheSettingsHidesNothing(t *testing.T) {
	t.Parallel()
	const old = "  settings: [{name: old, says: Old, do: [{path: /a, body: x}], check: {path: /b}}]\n"
	twice := strings.Replace(films, "x-popcan-pack:\n", old+"x-popcan-pack:\n", 1)
	if _, lines := Read(Files{Compose: []byte(twice), Own: filmsOwn()}, berlin); !slices.ContainsFunc(lines, func(l spec.Line) bool {
		return l.Answer == spec.Refused && l.Code == spec.UnknownLine && l.Path == "x-popcan.settings"
	}) {
		t.Errorf("both places count: %+v", lines)
	}
	before, _, _ := strings.Cut(films, "x-popcan-pack:\n")
	if p, lines := Read(Files{Compose: []byte(before + old + "x-popcan-pack:\n"), Own: filmsOwn()}, berlin); len(p.Settings) != 1 {
		t.Errorf("an empty block takes the settings: %+v", lines)
	}
}

func TestTheChoicesLeaveWhatTheOwnerWrote(t *testing.T) {
	t.Parallel()
	series := map[string]bool{"series": true}
	for _, x := range []struct {
		was     string
		parts   map[string]bool
		storage map[string]bool
		want    string
	}{
		{"# only a note\n", series, nil, "# only a note\nx-popcan:\n  parts:\n    series:\n      use: true\n"},
		{"# only a note\n", map[string]bool{}, nil, "# only a note\n"},
		{"", map[string]bool{}, nil, ""},
		{"x-popcan:\n  parts:\n    series:\n      use: false # too much\n", series, nil, "x-popcan:\n  parts:\n    series:\n      use: true # too much\n"},
		{"x-popcan: # mine\n", series, nil, "x-popcan: # mine\n  parts:\n    series:\n      use: true\n"},
		{"a: 1\nx-popcan: {parts: {old: {use: true}}}\n", map[string]bool{}, nil, "a: 1\n"},
		{"x-popcan: {parts: {series: {use: true}}}\n", nil, map[string]bool{"files": true}, "x-popcan: {parts: {series: {use: true}}, storage: {files: {use: true}}}\n"},
		{"{\"a\": 1E400}", map[string]bool{}, nil, "{\n  \"a\": 1E400\n}\n"},
	} {
		if got, err := SetChoices([]byte(x.was), x.parts, x.storage); err != nil || string(got) != x.want {
			t.Errorf("%q: %v\n%s", x.was, err, got)
		}
	}
	plain := "name: demo\nservices: {web: {image: \"example.org/web:1\"}}\n"
	over, err := SetChoices([]byte("x-popcan: {parts: {old: {use: true}}}\n"), map[string]bool{}, nil)
	if _, lines := Read(Files{Compose: []byte(plain), Override: over}, berlin); err != nil || spec.Blocked(lines) {
		t.Errorf("a file without parts is refused for the block that was left: %+v", lines)
	}
}

func TestTheChoicesKeepTheFormOfTheOverride(t *testing.T) {
	t.Parallel()
	was := "{\n  \"services\": {\n    \"web\": {\n      \"mem_limit\": \"5b\",\n      \"cpus\": 1.50\n    }\n  },\n  \"name\": \"a<b\",\n  \"x-popcan\": {\n    \"parts\": {\n      \"old\": {\n        \"use\": true\n      }\n    }\n  }\n}\n"
	got, err := SetChoices([]byte(was), map[string]bool{"series": true, "films": false}, map[string]bool{"files": true})
	want := "{\n  \"services\": {\n    \"web\": {\n      \"mem_limit\": \"5b\",\n      \"cpus\": 1.50\n    }\n  },\n  \"name\": \"a<b\",\n  \"x-popcan\": {\n    \"parts\": {\n      \"films\": {\n        \"use\": false\n      },\n      \"series\": {\n        \"use\": true\n      }\n    },\n    \"storage\": {\n      \"files\": {\n        \"use\": true\n      }\n    }\n  }\n}\n"
	if err != nil || string(got) != want {
		t.Errorf("%v\n%s", err, got)
	}
	if again, err := SetChoices(got, map[string]bool{"series": true, "films": false}, nil); err != nil || string(again) != string(got) {
		t.Errorf("%v\n%s", err, again)
	}
	if c := Choices(got); len(c) != 2 || !c["series"] || c["films"] {
		t.Error(c)
	}
	for _, empty := range []string{"", " \n"} {
		if got, err := SetChoices([]byte(empty), map[string]bool{"true": true}, nil); err != nil || !json.Valid(got) || !Choices(got)["true"] {
			t.Errorf("%v %s", err, got)
		}
	}
	byHand := "# mine\nservices:\n  web:\n    mem_limit: 5m # enough\nx-popcan:\n  parts:\n    old: {use: true}\n"
	got, err = SetChoices([]byte(byHand), map[string]bool{"series": true}, nil)
	if err != nil || !strings.HasPrefix(string(got), "# mine\n") || !strings.Contains(string(got), "# enough") || strings.Contains(string(got), "old") || !Choices(got)["series"] {
		t.Errorf("%v\n%s", err, got)
	}
	if got, err = SetChoices([]byte(byHand), map[string]bool{}, nil); err != nil || len(Choices(got)) != 0 || strings.Contains(string(got), "parts") {
		t.Errorf("%v\n%s", err, got)
	}
	if got, err := SetChoices([]byte(byHand), nil, nil); err != nil || string(got) != byHand {
		t.Errorf("%v\n%s", err, got)
	}
	for _, bad := range []string{"[]", "{\"x-popcan\": 3}", "- a\n", "x-popcan: {parts: [a]}\n"} {
		if got, err := SetChoices([]byte(bad), map[string]bool{"a": true}, nil); err == nil {
			t.Errorf("%q: %s", bad, got)
		}
	}
}
