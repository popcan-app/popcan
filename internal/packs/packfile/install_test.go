package packfile

import (
	"bytes"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

func solution() files {
	f := add(serverPack(), SetupFile, "# what Popcan does\n\n"+setupYAML)
	add(add(f, "files/app.conf", "a=1\n"), "widgets/notes-now/index.tsx", "export default {}\n")
	return add(f, "takes/notes-now/list.json", "{}")
}

func same(a, b files) bool {
	return maps.EqualFunc(a, b, bytes.Equal)
}

func TestWhatIsInstalled(t *testing.T) {
	t.Parallel()
	f := solution()
	got, err := Installed(Header{ID: server, Name: `Notes "and" <more> 📝`}, f)
	if err != nil {
		t.Fatal(err)
	}
	want := composeYAML + `
x-popcan-pack:
  title: "Notes \"and\" <more> 📝"
  setup:
    # what Popcan does

    settings:
      - name: start
        says: A first note
        do:
          - path: /notes
            body: '{"text":"Hello"}'
        check: {path: /notes, has: [Hello]}
`
	if text := string(got["server/notes-example/compose.yaml"]); text != want {
		t.Errorf("%s", text)
	}
	if names := slices.Sorted(maps.Keys(got)); !slices.Equal(names, []string{"server/notes-example/compose.yaml", "server/notes-example/files/app.conf", "widgets/notes-now/index.tsx"}) {
		t.Error(names)
	}
	var doc struct {
		Block struct {
			Title string    `yaml:"title"`
			Setup yaml.Node `yaml:"setup"`
		} `yaml:"x-popcan-pack"`
	}
	if err := yaml.Unmarshal([]byte(want), &doc); err != nil || doc.Block.Title != `Notes "and" <more> 📝` || !sameNode(&doc.Block.Setup, yamlRoot([]byte(setupYAML))) {
		t.Errorf("%v %+v", err, doc)
	}
	got, err = Installed(Header{ID: server, Name: "Notes"}, without(f, SetupFile))
	if text := string(got["server/notes-example/compose.yaml"]); err != nil || text != composeYAML+"\nx-popcan-pack:\n  title: \"Notes\"\n" {
		t.Errorf("%v %s", err, text)
	}
}

func TestPackedBringsBackWhatWasInstalled(t *testing.T) {
	t.Parallel()
	for name, f := range map[string]files{small: smallPack(), phone: phonePack(), server: serverPack(), "solution": solution(), "example": example(t)} {
		h := Header{ID: server, Name: "Notes"}
		got, err := Installed(h, f)
		if err != nil {
			t.Fatal(name, err)
		}
		back, err := Packed(server, got)
		want := maps.Clone(f)
		maps.DeleteFunc(want, func(at string, _ []byte) bool {
			return slices.Contains([]string{File, ReadmeFile, TestFile, IconFile}, at) || strings.HasPrefix(at, "takes/")
		})
		if err != nil || !same(back, want) {
			t.Errorf("%s: %v %s", name, err, slices.Sorted(maps.Keys(back)))
		}
	}
}

func TestPackedTakesTheBlockOutOfAChangedFile(t *testing.T) {
	t.Parallel()
	const at = "server/notes-example/compose.yaml"
	h := Header{ID: server, Name: "Notes"}
	got, err := Installed(h, solution())
	if err != nil {
		t.Fatal(err)
	}
	back, err := Packed(server, files{at: append(got[at], "x-mine: 1\n# mine\n"...)})
	if err != nil || string(back[ComposeFile]) != composeYAML+"x-mine: 1\n# mine\n" || !bytes.Equal(back[SetupFile], solution()[SetupFile]) {
		t.Errorf("%v %q %q", err, back[ComposeFile], back[SetupFile])
	}
	if back, err := Packed(server, files{at: []byte(composeYAML)}); err != nil || string(back[ComposeFile]) != composeYAML || back[SetupFile] != nil {
		t.Errorf("%v %q", err, back)
	}
	for _, block := range []string{"x-popcan-pack: {title: Notes}\n", "x-popcan-pack:\n    title: Notes\n", "x-popcan-pack:\n  title: Notes\n  setup:\n   settings: []\n", "x-popcan-pack:\n  title: Notes\n  more: 1\n"} {
		if _, err := Packed(server, files{at: []byte(composeYAML + block)}); err == nil {
			t.Errorf("%q was taken apart", block)
		}
	}
	for _, x := range [][2]string{{"    settings:\n", "# mine\n    settings:\n"}, {"      - name: start\n", "      - name: start\n\n# mine\n"}} {
		if back, err := Packed(server, files{at: edit(files{at: got[at]}, at, x[0], x[1])[at]}); err == nil {
			t.Errorf("a part of the setup was left in the compose file:\n%s", back[ComposeFile])
		}
	}
	_, err = Packed(server, files{"server/other/compose.yaml": nil, "server/notes-example/GUIDE.md": nil, "pack.yaml": nil})
	if err == nil || strings.Count(err.Error(), "no place in a pack") != 3 {
		t.Error(err)
	}
}

func TestAnAppWithABadSeamIsNotInstalledAndItsCodeIs(t *testing.T) {
	t.Parallel()
	for name, f := range map[string]files{
		"document": edit(solution(), SetupFile, "settings:", "---\nsettings:"), "mark": add(solution(), SetupFile, "\ufeffsettings: []\n"),
		"directive": edit(solution(), ComposeFile, "services:", "%YAML 1.2\nservices:"), "windows": edit(solution(), ComposeFile, "services:", "services:\r"),
	} {
		got, err := Installed(Header{ID: server, Name: "Notes"}, f)
		if err == nil || len(got) != 1 || got["widgets/notes-now/index.tsx"] == nil {
			t.Errorf("%s: %v %s", name, err, slices.Sorted(maps.Keys(got)))
		}
	}
	for _, id := range []string{"", "../x", "popcan"} {
		if got, err := Installed(Header{ID: id}, serverPack()); err == nil || len(got) != 0 {
			t.Errorf("%q: %v", id, err)
		}
	}
}

func TestPlaceNamesTheFileOfThePack(t *testing.T) {
	t.Parallel()
	const at = "server/notes-example/compose.yaml"
	f := solution()
	got, err := Installed(Header{ID: server, Name: "Notes example"}, f)
	if err != nil {
		t.Fatal(err)
	}
	lines, head := strings.Split(string(got[at]), "\n"), strings.Split(string(f[File]), "\n")
	for i, l := range lines[:len(lines)-1] {
		file, line := Place(f, at, i+1)
		if file == File {
			if !strings.HasPrefix(head[line-1], "name:") {
				t.Errorf("line %d is %s:%d", i+1, file, line)
			}
			continue
		}
		in := strings.Split(string(f[file]), "\n")[line-1]
		if strings.TrimSpace(in) != strings.TrimSpace(l) && l != "  setup:" {
			t.Errorf("line %d %q is %s:%d %q", i+1, l, file, line, in)
		}
	}
	for _, x := range [][2]string{{"server/notes-example/files/app.conf", "files/app.conf"}, {"apps/com.example/index.ts", "apps/com.example/index.ts"}} {
		if file, line := Place(f, x[0], 3); file != x[1] || line != 3 {
			t.Errorf("%s: %s:%d", x[0], file, line)
		}
	}
}

func TestTheReadmeIsNoPartOfTheDigest(t *testing.T) {
	t.Parallel()
	before, _ := Read(small, smallPack(), true)
	after, _ := Read(small, add(smallPack(), ReadmeFile, "# Other words\n"), true)
	if before.Digest != after.Digest || len(Compare(&before, after)) > 0 {
		t.Error("new words in README.md ask for a new version")
	}
	if other, _ := Read(small, edit(smallPack(), noteFile, "invented", "other"), true); other.Digest == before.Digest {
		t.Error("the code does not count")
	}
}

func TestTheReaderSeesWhatIsInstalled(t *testing.T) {
	t.Parallel()
	f := edit(solution(), ComposeFile, "x-popcan:\n", "x-popcan:\n  nothing: 1\n")
	_, problems := Read(server, f, false)
	if !slices.ContainsFunc(problems, func(p Problem) bool { return p.Code == "compose" && p.File == ComposeFile && p.Line == 8 }) {
		t.Error(problems)
	}
	p, problems := Read("", without(serverPack(), "none"), true)
	if len(problems) > 0 || !reflect.DeepEqual(slices.Sorted(maps.Keys(p.Installed())), []string{"server/notes-example/compose.yaml"}) {
		t.Error(problems)
	}
}

func TestFoldersInsideTheAgreedOnesAreTaken(t *testing.T) {
	t.Parallel()
	const more = "/DATA/Media/Downloads/usenet/complete"
	f := edit(edit(serverPack(), ComposeFile, "./data:/data", "/DATA/Media:/data"), ComposeFile, "  version: 1\n", "  version: 1\n  folders: [/DATA/Media/Films, "+more+"]\n")
	if _, problems := Read(server, f, true); len(problems) > 0 {
		t.Error(problems)
	}
	if _, problems := Read(server, edit(f, ComposeFile, more, "/DATA/Media/Downloads2"), true); len(problems) != 1 || problems[0].Code != "folder" {
		t.Error(problems)
	}
}

func FuzzInstalled(f *testing.F) {
	f.Add([]byte(composeYAML), []byte(setupYAML), true)
	f.Add([]byte("a: |+\n b\n\n"), []byte("settings:\n  - |2\n      a\n\n\n"), true)
	f.Add([]byte("{a: b}"), []byte("# x"), false)
	f.Fuzz(func(t *testing.T, text, setup []byte, set bool) {
		if yamlRoot(text) == nil || len(plainYAML("", text)) > 0 || set && (yamlRoot(setup) == nil || len(plainYAML("", setup)) > 0) || !whole("A", text, setup, set) {
			return
		}
		for i, n := 0, yamlRoot(text); i < len(n.Content); i += 2 {
			if n.Content[i].Value == Block {
				return
			}
		}
		back, again, had, err := apart(together("A", text, setup, set))
		if err != nil || had != set || !bytes.Equal(back, ended(text)) || set && !bytes.Equal(again, ended(setup)) {
			t.Fatalf("%v\n%q\n%q\n%q\n%q", err, text, back, setup, again)
		}
	})
}
