package packfile

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func example(t *testing.T) files {
	t.Helper()
	return readFiles(t, filepath.Join("testdata", "example", Folder, phone))
}

func TestTheExampleIsAPack(t *testing.T) {
	t.Parallel()
	f := example(t)
	p, problems := Read(phone, f, true)
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	if p.Kind() != Phone || p.Version != 7 || p.App.From != 81400 || len(p.App.Tried) != 2 || p.Setup.Home[0] != phone+"#today" {
		t.Errorf("%+v", p.Header)
	}
	if installed := p.Installed(); len(installed) != 10 || installed["apps/com.greenleaf.example/index.ts"] == nil {
		t.Errorf("%d installed files", len(installed))
	}
	if takes := p.Takes(); len(takes) != 2 || takes[phone+"/promos.81500.json"] == nil {
		t.Errorf("%d takes", len(takes))
	}
	if p.Digest != Digest(f) || len(p.Digest) != 64 {
		t.Errorf("digest %q", p.Digest)
	}
}

func TestWriteThenParseIsTheSame(t *testing.T) {
	t.Parallel()
	for _, src := range []string{smallYAML, phoneYAML, serverYAML + "  reach:\n    shared:Media/Films: \"It says: no.\"\n    own: \"yes\"\n  person: true\nbroken:\n  since: 2026-12-30\n  why: \"# not a comment\"\n", string(example(t)[File])} {
		h, problems := Parse("", []byte(src))
		if len(problems) > 0 {
			t.Fatal(problems)
		}
		b, err := Write(h)
		if err != nil {
			t.Fatal(err)
		}
		again, problems := Parse("", b)
		if len(problems) > 0 || !reflect.DeepEqual(h, again) {
			t.Errorf("%v\n%+v\n%+v", problems, h, again)
		}
		if second, _ := Write(again); !bytes.Equal(b, second) {
			t.Error("written twice, two files")
		}
	}
}

func TestWriteKeepsAnUnfinishedHeaderAndRefusesAHiddenOne(t *testing.T) {
	t.Parallel()
	b, err := Write(Header{Format: 1, Version: 1, Name: "Half"})
	if err != nil {
		t.Fatal(err)
	}
	if h, problems := Parse("", b); h.Name != "Half" || len(problems) == 0 {
		t.Errorf("%+v %v", h, problems)
	}
	for _, name := range []string{"a\u202eb", strings.Repeat("a", MaxHeader)} {
		if _, err := Write(Header{Name: name}); err == nil {
			t.Error("written")
		}
	}
}

func TestAFieldThatBreaksARuleIsEmpty(t *testing.T) {
	t.Parallel()
	h, problems := Parse(small, []byte(strings.Replace(smallYAML, "0.1.0", "newest", 1)))
	if h.Popcan != "" || h.Name != "Weather note" || len(problems) != 1 || problems[0].Line != 9 {
		t.Errorf("%+v %v", h, problems)
	}
}

func TestRulesOfOtherSources(t *testing.T) {
	t.Parallel()
	f := without(smallPack(), ReadmeFile)
	edit(f, File, "  - github: ada-example\n    name: Ada Example", "  - name: Ada Example")
	if _, problems := Read(small, f, false); len(problems) != 0 {
		t.Errorf("%v", problems)
	}
	edit(f, File, "popcan: 0.1.0", "popcan: 0.1.0\nlicence: GPL-3.0")
	if _, problems := Read(small, f, false); len(problems) != 0 {
		t.Errorf("%v", problems)
	}
}

func TestARepositoryThatIsOnePackGetsItsID(t *testing.T) {
	t.Parallel()
	for want, f := range map[string]files{small: smallPack(), phone: phonePack(), server: serverPack()} {
		add(add(f, "LICENSE", "x"), ".github/workflows/ci.yml", "x")
		p, problems := Read("", f, true)
		if len(problems) > 0 || p.ID != want {
			t.Errorf("%s: %q %v", want, p.ID, problems)
		}
		if _, there := p.Files["LICENSE"]; there || f["LICENSE"] == nil {
			t.Error("the files beside the pack belong to it, or were taken from the caller")
		}
	}
}

func codesOf(problems []Problem) []string {
	out := []string{}
	for _, p := range problems {
		out = append(out, p.Code)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func TestLimits(t *testing.T) {
	t.Parallel()
	many := smallPack()
	for i := range MaxFiles {
		add(many, "workflows/weather-note/a"+strconv.Itoa(i)+".ts", "export {}\n")
	}
	skill := smallPack()
	for i := range MaxModuleFiles {
		add(skill, "workflows/weather-note/a"+strconv.Itoa(i)+".ts", "export {}\n")
	}
	heavy := smallPack()
	for i := range 5 {
		add(heavy, "workflows/weather-note/a"+strconv.Itoa(i)+".ts", strings.Repeat(" ", MaxFile-1))
	}
	whole := smallPack()
	for i := range 9 {
		add(whole, "workflows/weather-note/a"+strconv.Itoa(i)+".ts", strings.Repeat(" ", MaxFile-1))
	}
	for want, f := range map[string]files{
		"too-many-files": many, "skill-too-big": skill, "too-big": whole,
		"file-too-big": add(smallPack(), "workflows/weather-note/big.ts", strings.Repeat(" ", MaxFile+1)),
	} {
		if _, problems := Read(small, f, true); !slices.Equal(codesOf(problems), []string{want}) {
			t.Errorf("%s: %v", want, problems)
		}
	}
	if _, problems := Read(small, heavy, true); !slices.Equal(codesOf(problems), []string{"skill-too-big"}) {
		t.Errorf("%v", problems)
	}
	icon := add(serverPack(), IconFile, "RIFF1234WEBPVP8 "+strings.Repeat("a", MaxIcon))
	if _, problems := Read(server, icon, true); !slices.Equal(codesOf(problems), []string{"file-too-big"}) {
		t.Errorf("%v", problems)
	}
}

func TestNamesThatSomeComputersCannotTellApart(t *testing.T) {
	t.Parallel()
	for _, at := range []string{"workflows/weather-note/INDEX.ts", "workflows/weather-note/index.ts/more.ts", "workflows/Weather-note/a.ts"} {
		if _, problems := Read(small, add(smallPack(), at, "export {}\n"), true); !slices.Contains(codesOf(problems), "clash") {
			t.Errorf("%s: %v", at, problems)
		}
	}
}

func TestAServerAppMayBringBinaryFiles(t *testing.T) {
	t.Parallel()
	f := add(serverPack(), "files/seed.bin", "\x00\x01")
	edit(f, ComposeFile, "      - ./data:/data", "      - ./data:/data\n      - ./files/seed.bin:/seed.bin:ro")
	if _, problems := Read(server, f, true); len(problems) > 0 {
		t.Error(problems)
	}
	add(f, "files/seed.bin", strings.Repeat("\x00", MaxOwnFile+1))
	if _, problems := Read(server, f, true); !slices.Contains(codesOf(problems), "file-too-big") {
		t.Error(problems)
	}
}

func TestAnImageCannotHideBehindAnAnchor(t *testing.T) {
	t.Parallel()
	f := serverPack()
	f[ComposeFile] = []byte("name: notes-example\nx-base: &base\n  image: registry.example.com/notes:latest\nservices:\n  notes:\n    <<: *base\nx-popcan: { version: 1, web: { service: notes, port: 80 } }\n")
	if _, problems := Read(server, f, true); !slices.Contains(codesOf(problems), "image") {
		t.Error(problems)
	}
	f[ComposeFile] = []byte("name: notes-example\nservices:\n  notes:\n    image: registry.example.com/notes:${TAG}@sha256:5f1c0d2b7a9e4c83b6f05d1e2a7c9b40d3e8f6a1c5b2970e4d8f3a6b1c7e9052\nx-popcan: { version: 1, web: { service: notes, port: 80 } }\n")
	if _, problems := Read(server, f, true); len(problems) == 0 {
		t.Error("an image with a variable was taken")
	}
}

func TestDigestTellsPathsFromContents(t *testing.T) {
	t.Parallel()
	seen := map[string]bool{}
	for _, f := range []files{{}, {"a": []byte("b")}, {"ab": nil}, {"a": nil, "b": nil}, {"a": []byte("c"), "b": nil}, {"a": nil, "b": []byte("c")}} {
		d := Digest(f)
		if seen[d] || d != Digest(maps.Clone(f)) {
			t.Errorf("%v: %s", f, d)
		}
		seen[d] = true
	}
}

func TestCompare(t *testing.T) {
	t.Parallel()
	read := func(f files) Pack { p, _ := Read(small, f, true); return p }
	before := read(smallPack())
	next := edit(smallPack(), File, "version: 2", "version: 3")
	if problems := Compare(nil, read(smallPack())); len(problems) > 0 {
		t.Error("new:", problems)
	}
	if problems := Compare(&before, read(smallPack())); len(problems) > 0 {
		t.Error("the same:", problems)
	}
	if problems := Compare(&before, read(next)); len(problems) > 0 {
		t.Error("one higher:", problems)
	}
	other, _ := Read(phone, edit(phonePack(), File, "version: 1\n", "version: 3\nnews: Another app.\n"), true)
	if problems := Compare(&before, other); !slices.Equal(codesOf(problems), []string{"other-app"}) {
		t.Error("another kind:", problems)
	}
}

func TestFits(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		need, have string
		want       bool
	}{
		{"1.4.0", "1.4.0", true},
		{"1.4.0", "v1.4.1", true},
		{"1.4.0", "1.3.9", false},
		{"1.4.0", "1.10.0", true},
		{"2.0.0", "1.99.99", false},
		{"1.4.0", "1.4.0-rc1", true},
		{"9.0.0", "dev", true},
		{"9.0.0", "main-0123abc", true},
		{"", "1.0.0", false},
	} {
		if got := Fits(Header{Popcan: tt.need}, tt.have); got != tt.want {
			t.Errorf("%q on %q: %v", tt.need, tt.have, got)
		}
	}
}

func TestAlikeAndNear(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		a, b        string
		alike, near bool
	}{
		{"Immich", "immich", true, true},
		{"Immich", "lmmich", true, true},
		{"immich", "1mmich", true, true},
		{"FreshRSS", "Fresh RSS", true, true},
		{"FreshRSS", "FreshR\u0405\u0405", true, true},
		{"memos", "mem0s", true, true},
		{"memos", "rnemos", true, true},
		{"Café notes", "Cafe notes", true, true},
		{"mail", "mall", false, true},
		{"Clock", "Dock", false, false},
		{"jellyfin", "jelyfin", false, true},
		{"jellyfin", "navidrome", false, false},
		{"Memos", "Mealie", false, false},
	} {
		if got := Alike(tt.a, tt.b); got != tt.alike || Alike(tt.b, tt.a) != got {
			t.Errorf("alike %q %q: %v", tt.a, tt.b, got)
		}
		if got := Near(tt.a, tt.b); got != tt.near || Near(tt.b, tt.a) != got {
			t.Errorf("near %q %q: %v", tt.a, tt.b, got)
		}
	}
}

func TestReadWithdrawn(t *testing.T) {
	t.Parallel()
	good := "# taken back\n- pack: com-greenleaf-example\n  versions: [6, 7]\n  why: It sent the shopping list to an address nobody named.\n  on: 2026-12-30\n"
	list, problems := ReadWithdrawn([]byte(good))
	if len(problems) > 0 || len(list) != 1 || list[0].Versions[1] != 7 {
		t.Fatalf("%+v %v", list, problems)
	}
	if w, ok := Withdrawn(list, phone, 6); !ok || w.Why == "" {
		t.Error("version 6 is not withdrawn")
	}
	if _, ok := Withdrawn(list, phone, 8); ok {
		t.Error("version 8 is withdrawn")
	}
	if list, problems := ReadWithdrawn([]byte("[]\n")); list == nil || len(list)+len(problems) > 0 {
		t.Errorf("%v %v", list, problems)
	}
	for _, src := range []string{"", "{}", "- pack: a", strings.Replace(good, "[6, 7]", "[]", 1), strings.Replace(good, "[6, 7]", "[6, 6]", 1), strings.Replace(good, "12-30", "02-30", 1), good + "- pack: ../a\n  versions: [1]\n  why: b\n  on: 2026-12-30\n", strings.Replace(good, "why:", "warn:", 1)} {
		if list, problems := ReadWithdrawn([]byte(src)); len(problems) == 0 || list != nil {
			t.Errorf("%q was read: %v", src, list)
		}
	}
}

func TestEveryFieldHasARule(t *testing.T) {
	t.Parallel()
	used := map[string]bool{}
	var walk func(v any, form string)
	walk = func(v any, form string) {
		s, _ := v.(map[string]any)
		if form != "" {
			used[form] = true
			if s["description"] == nil && !strings.HasSuffix(form, "[]") {
				t.Errorf("%s says nothing", form)
			}
		}
		for name, f := range asMap(s["properties"]) {
			walk(f, at(form, name))
		}
		if s["items"] != nil {
			if s["maxItems"] == float64(0) {
				t.Errorf("%s has no limit", form)
			}
			walk(s["items"], form+"[]")
		}
		if more := asMap(s["additionalProperties"]); more != nil {
			walk(more, form+".*")
		}
	}
	var s any
	if err := json.Unmarshal(Schema(), &s); err != nil {
		t.Fatal(err)
	}
	walk(s, "")
	for form := range headerRules {
		if !used[form] {
			t.Errorf("the rule %s belongs to no field", form)
		}
	}
	if !bytes.Equal(Schema(), Schema()) {
		t.Error("two schemas")
	}
}

func asMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func FuzzParse(f *testing.F) {
	for _, src := range []string{smallYAML, phoneYAML, serverYAML, "", "a: &a [*a]", "- 1", "format: 9"} {
		f.Add([]byte(src))
	}
	f.Fuzz(func(t *testing.T, src []byte) {
		h, problems := Parse("", src)
		if len(problems) > 0 {
			return
		}
		b, err := Write(h)
		if err != nil {
			t.Fatalf("read and not written: %v", err)
		}
		again, problems := Parse("", b)
		if len(problems) > 0 || !reflect.DeepEqual(h, again) {
			t.Fatalf("%v\n%+v\n%+v", problems, h, again)
		}
	})
}

func FuzzRead(f *testing.F) {
	f.Add(noteFile, []byte("export {}\n"), []byte(smallYAML))
	f.Add(takeFile, []byte(takeJSON), []byte(phoneYAML))
	f.Add(ComposeFile, []byte(composeYAML), []byte(serverYAML))
	f.Add("files/../../etc/passwd", []byte("a"), []byte(smallYAML))
	f.Fuzz(func(t *testing.T, at string, b, head []byte) {
		for _, base := range []files{smallPack(), phonePack(), serverPack()} {
			base[File], base[at] = head, b
			p, problems := Read("", base, true)
			_, _ = p.Installed(), p.Takes()
			for _, x := range problems {
				if x.Code == "" || x.Text == "" {
					t.Fatalf("%+v", x)
				}
			}
			for at := range p.Installed() {
				if len(problems) == 0 && strings.Contains("/"+at+"/", "/../") {
					t.Fatalf("%q was taken", at)
				}
			}
		}
	})
}

func FuzzReadWithdrawn(f *testing.F) {
	f.Add([]byte("- pack: a\n  versions: [1]\n  why: b\n  on: 2026-12-30\n"))
	f.Add([]byte("[]"))
	f.Fuzz(func(t *testing.T, src []byte) {
		if list, problems := ReadWithdrawn(src); (len(problems) > 0) != (list == nil) {
			t.Fatal("nil stands for a list with problems, and for nothing else")
		}
	})
}

func TestEscapesHideNothing(t *testing.T) {
	t.Parallel()
	const server = "\nserver:\n  purpose: news\n  download: {a: 1}\n  disk: 1\n  processors: [amd64]\n  made_by: [{name: A, code: https://example.com, maker: A, licence: MIT}]\n  reach:\n    "
	for text, code := range map[string]string{
		strings.Replace(smallYAML, "name: Weather note", `name: "\u3164"`, 1):        "one-line",
		strings.Replace(smallYAML, "name: Weather note", `name: "Wea\u2800ther"`, 1): "one-line",
		strings.Replace(smallYAML, "name: Weather note", `name: "Wea\u202ether"`, 1): "one-line",
		strings.Replace(smallYAML, "name: Weather note", `name: "می\u200cخواهم"`, 1): "",
		smallYAML + server + `"app:\e[31m\u202enotes": ok`:                           "unknown-field",
		smallYAML + server + "app:" + strings.Repeat("a", 100) + ": ok":              "unknown-field",
		smallYAML + server + "app:notes: ok":                                         "",
	} {
		_, problems := Parse(small, []byte(text))
		if code == "" && len(problems) > 0 || code != "" && (len(problems) != 1 || problems[0].Code != code) {
			t.Errorf("%s: %+v", text, problems)
		}
		for _, p := range problems {
			if strings.ContainsFunc(p.Text, func(r rune) bool { return r < ' ' || r == '\u202e' }) {
				t.Errorf("%+q", p.Text)
			}
		}
	}
	if s := plainOr(languageForm, "\x1b[31m\n::e::"); strings.ContainsAny(s, "\x1b\n") {
		t.Errorf("%+q", s)
	}
}

func TestManyKeysAreReadInTime(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	for i := range 40000 {
		fmt.Fprintf(&b, "%x,", i)
	}
	best := time.Hour
	for try := 0; try < 5 && best > 15*time.Second; try++ {
		began := time.Now()
		if _, problems := ReadWithdrawn([]byte("{" + b.String() + "}")); len(problems) == 0 {
			t.Fatal("a list that is none")
		}
		best = min(best, time.Since(began))
	}
	if best > 15*time.Second {
		t.Fatal(best)
	}
}
