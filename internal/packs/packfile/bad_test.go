package packfile

import (
	"flag"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "write testdata/bad again")

const (
	small  = "weather-note"
	phone  = "com-greenleaf-example"
	server = "notes-example"

	smallYAML = `format: 1
version: 2
name: Weather note
text: Writes the weather of tomorrow into a note each evening.
news: Says when it will rain.
authors:
  - github: ada-example
    name: Ada Example
popcan: 0.1.0
`
	phoneYAML = `format: 1
version: 1
name: Greenleaf promos
text: Lists the current promos of the Greenleaf grocery app.
authors:
  - github: ada-example
popcan: 0.1.0
app:
  package: com.greenleaf.example
  signers:
    - 5f1c0d2b7a9e4c83b6f05d1e2a7c9b40d3e8f6a1c5b2970e4d8f3a6b1c7e9052
  from: 81400
  tried:
    - version: 8.15.0
      code: 81500
      language: en
      on: 2026-12-30
setup:
  first: com-greenleaf-example#promos
`
	serverYAML = `format: 1
version: 1
name: Notes example
text: Keeps short notes on your server.
authors:
  - github: ada-example
popcan: 0.1.0
server:
  purpose: notes
  download:
    notes: 1
  disk: 2
  processors:
    - amd64
  made_by:
    - name: Notes
      code: https://example.com/notes
      maker: Example
      licence: MIT
`
	composeYAML = `name: notes-example
services:
  notes:
    image: registry.example.com/notes:1.2.3@sha256:5f1c0d2b7a9e4c83b6f05d1e2a7c9b40d3e8f6a1c5b2970e4d8f3a6b1c7e9052
    volumes:
      - ./data:/data
x-popcan:
  version: 1
  web:
    service: notes
    port: 8080
`
	setupYAML = `settings:
  - name: start
    says: A first note
    do:
      - path: /notes
        body: '{"text":"Hello"}'
    check: {path: /notes, has: [Hello]}
`
	takeJSON = `{
  "format": 1,
  "ref": "com-greenleaf-example#promos",
  "app": { "version": "8.15.0", "code": 81500, "language": "en" },
  "on": "2026-12-30",
  "params": {},
  "calls": [],
  "returns": []
}
`
	promosFile = "apps/com.greenleaf.example/index.ts"
	noteFile   = "workflows/weather-note/index.ts"
	takeFile   = "takes/com-greenleaf-example/promos.81500.json"
)

func smallPack() map[string][]byte {
	return map[string][]byte{
		File: []byte(smallYAML), ReadmeFile: []byte("# Weather note\n\nWrites the weather of tomorrow into a note.\n"),
		noteFile: []byte("import type { Meta } from \"popcan\"\n\nexport const meta: Meta = { name: \"Weather note\", description: \"An invented example\", needs: [] }\n"),
	}
}

func phonePack() map[string][]byte {
	return map[string][]byte{
		File: []byte(phoneYAML), ReadmeFile: []byte("# Greenleaf promos\n\nLists promos. You need the app and an account.\n"),
		promosFile: []byte("import type { Meta } from \"popcan\"\n\nexport const meta: Meta = { name: \"Greenleaf\", app: \"com.greenleaf.example\", description: \"An invented example\", needs: [] }\n"),
		takeFile:   []byte(takeJSON),
	}
}

func serverPack() map[string][]byte {
	return map[string][]byte{
		File: []byte(serverYAML), ReadmeFile: []byte("# Notes example\n\nKeeps short notes.\n"), ComposeFile: []byte(composeYAML), TestFile: []byte("{ \"signIn\": [], \"write\": [], \"read\": [] }\n"),
	}
}

type files = map[string][]byte

// edit replaces a text of a file, which must be there.
func edit(f files, at, from, to string) files {
	if !strings.Contains(string(f[at]), from) {
		panic(at + " has no " + from)
	}
	f[at] = []byte(strings.Replace(string(f[at]), from, to, 1))
	return f
}

func add(f files, at, text string) files {
	f[at] = []byte(text)
	return f
}

func without(f files, at string) files {
	delete(f, at)
	return f
}

// bad is one pack for each refusal. Its folder is the code, with what is special about it after a dot.
type bad struct {
	id   string
	pack files
	// main are the packs of the same source before this change.
	main map[string]files
}

func badPacks() map[string]bad {
	s := func(f files) bad { return bad{id: small, pack: f} }
	p := func(f files) bad { return bad{id: phone, pack: f} }
	a := func(f files) bad { return bad{id: server, pack: f} }
	head := func(from, to string) bad { return s(edit(smallPack(), File, from, to)) }
	app := func(from, to string) bad { return p(edit(phonePack(), File, from, to)) }
	srv := func(from, to string) bad { return a(edit(serverPack(), File, from, to)) }
	comp := func(pairs ...string) bad {
		f := serverPack()
		for i := 0; i < len(pairs); i += 2 {
			edit(f, ComposeFile, pairs[i], pairs[i+1])
		}
		var loads strings.Builder
		for _, name := range stackOf(f[ComposeFile]).Services.names {
			if name != "notes" {
				loads.WriteString("\n    " + name + ": 0")
			}
		}
		return a(edit(f, File, "    notes: 1", "    notes: 1"+loads.String()))
	}
	long := strings.Repeat("long-", 10) + "name"
	const second = "  more:\n    image: registry.example.com/notes:1.2.3@sha256:5f1c0d2b7a9e4c83b6f05d1e2a7c9b40d3e8f6a1c5b2970e4d8f3a6b1c7e9052\n"
	parts := func(id, profiles, another string, more ...string) bad {
		list := "    " + id + ": {name: A, text: One.}\n"
		if another != "" {
			list += "    " + another + ": {name: B, text: Two.}\n"
		}
		return comp(append([]string{"x-popcan:\n", second + profiles + "x-popcan:\n  parts:\n" + list}, more...)...)
	}
	nine := func() bad {
		var services, list strings.Builder
		for i := range 9 {
			n := string(rune('a' + i))
			services.WriteString(strings.Replace(second, "more:", n+":", 1) + "    profiles: [" + n + "]\n")
			list.WriteString("    " + n + ": {name: " + n + ", text: One.}\n")
		}
		return comp("x-popcan:\n", services.String()+"x-popcan:\n  parts:\n"+list.String())
	}
	note := func(at string) bad { return s(add(smallPack(), at, "An invented file.\n")) }
	before := func(f files, version string) bad {
		return bad{id: small, pack: f, main: map[string]files{small: edit(smallPack(), File, "version: 2", "version: "+version)}}
	}
	return map[string]bad{
		"not-yaml":                head("name: Weather note", "name: \"Weather note"),
		"not-text":                s(add(smallPack(), "workflows/weather-note/data.txt", "a\x00b")),
		"empty-file":              s(add(smallPack(), File, "# nothing\n")),
		"file-too-big":            head("news: Says when it will rain.", "news: Says when it will rain.\n#"+strings.Repeat(" more", MaxHeader/5)),
		"second-document":         head("popcan: 0.1.0", "popcan: 0.1.0\n---\nname: Another"),
		"anchor":                  head("name: Weather note", "name: &name Weather note"),
		"tag":                     head("name: Weather note", "name: !!str Weather note"),
		"bad-key":                 head("popcan: 0.1.0", "popcan: 0.1.0\n<<: { licence: MIT }"),
		"key-twice":               head("name: Weather note", "name: Weather note\nname: Another note"),
		"too-deep":                head("news: Says when it will rain.", "news: "+strings.Repeat("[", 20)+strings.Repeat("]", 20)),
		"unknown-field":           head("popcan: 0.1.0", "popcan: 0.1.0\nrights: all"),
		"unknown-field.reach":     srv("  disk: 2", "  disk: 2\n  reach:\n    everything: Yes, all of it."),
		"wrong-form":              head("version: 2", "version: two"),
		"wrong-form.number":       head("name: Weather note", "name: 1984"),
		"wrong-form.list":         head("authors:\n  - github: ada-example\n    name: Ada Example", "authors: ada-example"),
		"newer-format":            head("format: 1", "format: 2\nsigned: later"),
		"missing":                 head("text: Writes the weather of tomorrow into a note each evening.\n", ""),
		"missing.news":            head("news: Says when it will rain.\n", ""),
		"missing.author":          head("  - github: ada-example\n    name: Ada Example", "  - {}"),
		"missing.login":           head("  - github: ada-example\n    name: Ada Example", "  - name: Ada Example"),
		"too-small":               head("version: 2", "version: 0"),
		"too-long":                head("name: Weather note", "name: Weather note for everybody who goes out in the evening"),
		"too-many":                head("  - github: ada-example\n    name: Ada Example", strings.TrimSuffix(strings.Repeat("  - name: One of us\n", 11), "\n")),
		"spaces":                  head("name: Weather note", "name: \" Weather note\""),
		"one-line":                head("name: Weather note", "name: \"Weather\\nnote\""),
		"bad-value":               head("popcan: 0.1.0", "popcan: newest"),
		"bad-value.login":         head("github: ada-example", "github: \"@ada-example\""),
		"bad-value.day":           head("popcan: 0.1.0", "popcan: 0.1.0\nbroken:\n  since: 2026-02-31\n  why: The app has a new sign-in."),
		"bad-value.link":          srv("    - name: Notes", "    - name: Notes\n      site: http://notes.example.com"),
		"bad-value.picture":       srv("  disk: 2", "  disk: 2\n  pictures:\n    - address: https://example.com/a.png\n      sha256: 5f1c0d2b7a9e4c83b6f05d1e2a7c9b40d3e8f6a1c5b2970e4d8f3a6b1c7e9052\n      width: 10\n      height: 10"),
		"bad-value.signer":        app("5f1c0d2b7a9e4c83b6f05d1e2a7c9b40d3e8f6a1c5b2970e4d8f3a6b1c7e9052", "5F:1C:0D"),
		"twice":                   head("    name: Ada Example", "    name: Ada Example\n  - github: Ada-Example"),
		"two-apps":                srv("server:", "app:\n  package: com.greenleaf.example\n  signers: [5f1c0d2b7a9e4c83b6f05d1e2a7c9b40d3e8f6a1c5b2970e4d8f3a6b1c7e9052]\n  from: 1\n  tried: [{ version: \"1\", code: 1, language: en, on: 2026-12-30 }]\nserver:"),
		"wrong-folder":            {id: "greenleaf", pack: phonePack()},
		"compose.name":            comp("name: notes-example", "name: other-notes"),
		"below-from":              app("from: 81400", "from: 81501"),
		"wrong-order":             app("    - version: 8.15.0", "    - version: 8.14.0\n      code: 81400\n      language: en\n      on: 2026-11-02\n    - version: 8.15.0"),
		"tried-differs":           app("version: 8.15.0", "version: 8.16.0"),
		"licence-here":            head("popcan: 0.1.0", "popcan: 0.1.0\nlicence: MIT"),
		"bad-licence":             head("popcan: 0.1.0", "popcan: 0.1.0\nfrom:\n  - address: https://example.com/code\n    licence: GPL-3.0\n    what: The parser."),
		"hidden-character":        s(add(smallPack(), noteFile, "export const a = \"left\u202eright\"\n")),
		"hidden-character.yaml":   head("Weather note", "Weather\u200b note"),
		"hidden-character.readme": s(add(smallPack(), ReadmeFile, "# Weather note\n\nWrites a note.\U000e0041\U000e0042\n")),
		"missing-file":            s(without(smallPack(), File)),
		"missing-file.nothing":    s(without(smallPack(), noteFile)),
		"missing-file.entry":      s(add(without(smallPack(), noteFile), "workflows/weather-note/parse.ts", "export {}\n")),
		"missing-file.recipe":     a(without(serverPack(), TestFile)),
		"missing-file.compose":    a(without(serverPack(), ComposeFile)),
		"unknown-file":            note("notes.txt"),
		"wrong-file":              note("test.json"),
		"wrong-file.manifest":     s(add(smallPack(), "package.json", "{}\n")),
		"wrong-file.skill":        s(add(smallPack(), "workflows/weather-note/package.json", "{}\n")),
		"guide":                   note("workflows/weather-note/AGENTS.md"),
		"guide.folder":            note(".agents/rules/always.md"),
		"guide.server":            a(add(serverPack(), "GUIDE.md", "An invented file.\n")),
		"shared":                  note("shared/lib.ts"),
		"task":                    note("tasks/evening/prompt.md"),
		"owners-file":             a(add(serverPack(), "answers.json", "{}\n")),
		"owners-file.override":    a(add(serverPack(), "compose.override.yaml", "services: {}\n")),
		"tape":                    s(add(smallPack(), "workflows/weather-note/fixtures/tapes.json", "{}\n")),
		"unknown-file.folder":     note("pages/weather.tsx"),
		"bad-path.dot":            note("workflows/weather-note/.hidden.ts"),
		"other-app":               s(add(smallPack(), promosFile, "export {}\n")),
		"other-app.second":        p(add(phonePack(), "apps/com.example.other/index.ts", "export {}\n")),
		"other-app.server":        s(add(smallPack(), ComposeFile, composeYAML)),
		"wrong-file.old-tree":     a(add(without(serverPack(), ComposeFile), "files/server/notes-example/compose.yaml", composeYAML)),
		"wrong-file.old-skill":    s(add(without(smallPack(), noteFile), "files/"+noteFile, "export {}\n")),
		"wrong-file.setup":        s(add(smallPack(), SetupFile, setupYAML)),
		"marker":                  a(add(serverPack(), SetupFile, "---\n"+setupYAML)),
		"marker.compose":          comp("services:", "...\nservices:"),
		"tab":                     a(add(serverPack(), SetupFile, "settings:\n\t- name: a\n")),
		"line-ends":               a(add(serverPack(), SetupFile, strings.ReplaceAll(setupYAML, "\n", "\r\n"))),
		"hidden-character.setup":  a(add(serverPack(), SetupFile, "\ufeff"+setupYAML)),
		"not-yaml.setup":          a(add(serverPack(), SetupFile, "# nothing yet\n")),
		"not-here":                comp("x-popcan:", "x-popcan-pack:\n  title: Notes\nx-popcan:"),
		"not-here.casaos":         comp("x-popcan:", "x-casaos:\n  title:\n    en_us: Notes\nx-popcan:"),
		"not-alone":               a(add(serverPack(), ComposeFile, composeYAML+"x-words: |+\n  the end\n")),
		"unknown-part":            comp("    volumes:", "    profiles: [archive]\n    volumes:"),
		"unknown-part.second":     parts("a", "    profiles: [a]\n"+strings.Replace(second, "more:", "third:", 1)+"    profiles: [archive]\n", ""),
		"too-large":               srv("  disk: 2", "  disk: 9999999999999999"),
		"too-large.download":      srv("    notes: 1", "    notes: 9999999999999"),
		"not-here.steps":          comp("x-popcan:\n", "x-popcan:\n"+strings.ReplaceAll("  "+strings.TrimSuffix(setupYAML, "\n"), "\n", "\n  ")+"\n"),
		"not-here.taken":          comp("services:", "x-words: &words\n  x-popcan-pack: {title: Other}\n  x-casaos: {title: {en_us: Other}}\n<<: *words\nservices:"),
		"compose.plain":           parts("a", "    profiles: [a]\n"+strings.Replace(second, "more:", "third:", 1)+"    profiles: [archive]\n", "", "text: One.", "text: One., default: \"true\""),
		"unknown-service":         srv("    - name: Notes", "    - name: Notes\n      service: other"),
		"download":                srv("    notes: 1", "    other: 1"),
		"download.none":           srv("    notes: 1", "    notes: 0"),
		"download.twice":          a(edit(edit(serverPack(), File, "    notes: 1", "    notes: 1\n    jobs: 1"), ComposeFile, "x-popcan:", "  jobs:\n    image: registry.example.com/notes:1.2.3@sha256:5f1c0d2b7a9e4c83b6f05d1e2a7c9b40d3e8f6a1c5b2970e4d8f3a6b1c7e9052\nx-popcan:")),
		"page-name":               comp("x-popcan:\n", strings.Replace(second, "more:", long+":", 1)+"x-popcan:\n  first: none\n  pages: {"+long+": {port: 80, title: Long}}\n", "    port: 8080\n", "    port: 8080\n    title: Notes\n"),
		"folder":                  comp("./data:/data", "/DATA/Media:/data", "x-popcan:\n", "x-popcan:\n  folders: [/DATA/Media/Movies]\n"),
		"too-many.steps":          head("popcan: 0.1.0", "popcan: 0.1.0\nsteps: [a, b, c, d, e, f]"),
		"too-many.with":           head("popcan: 0.1.0", "popcan: 0.1.0\ngoes_with: {a: x, b: x, c: x, d: x, e: x}"),
		"too-many.similar":        head("popcan: 0.1.0", "popcan: 0.1.0\nsimilar: {a: x, b: x, c: x, d: x, e: x}"),
		"too-long.similar":        head("popcan: 0.1.0", "popcan: 0.1.0\nsimilar:\n  letters: "+strings.Repeat("a", maxText+1)),
		"bad-icon":                a(add(serverPack(), IconFile, "<svg xmlns=\"http://www.w3.org/2000/svg\"/>")),
		"bad-test":                a(add(serverPack(), TestFile, "[]\n")),
		"compose":                 comp("    volumes:", "    privileged: true\n    volumes:"),
		"compose.part-empty":      parts("a", "", ""),
		"compose.part-two":        parts("a", "    profiles: [a, b]\n", "b"),
		"compose.part-all":        comp("    volumes:", "    profiles: [a]\n    volumes:", "x-popcan:\n", "x-popcan:\n  parts: {a: {name: A, text: One.}}\n"),
		"compose.part-hard":       parts("a", "    profiles: [a]\n", "", "    volumes:", "    depends_on: [more]\n    volumes:"),
		"compose.part-needs":      parts("a", "    profiles: [a]\n", "", "text: One.", "text: One., needs: [other]"),
		"compose.part-itself":     parts("a", "    profiles: [a]\n", "", "text: One.", "text: One., needs: [a]"),
		"compose.part-use":        parts("a", "    profiles: [a]\n", "", "text: One.", "text: One., use: true"),
		"compose.part-nine":       nine(),
		"compose.pages":           comp("x-popcan:\n", second+"x-popcan:\n  pages: {more: {port: 80, title: More}}\n", "    port: 8080\n", "    port: 8080\n    title: Notes\n"),
		"compose.pages-unknown":   comp("x-popcan:\n", "x-popcan:\n  first: none\n  pages: {other: {port: 80, title: Other}}\n", "    port: 8080\n", "    port: 8080\n    title: Notes\n"),
		"compose.pages-name":      comp("x-popcan:\n", strings.Replace(second, "more:", "More_1:", 1)+"x-popcan:\n  first: none\n  pages: {More_1: {port: 80, title: More}}\n", "    port: 8080\n", "    port: 8080\n    title: Notes\n"),
		"compose.pages-title":     comp("x-popcan:\n", second+"x-popcan:\n  first: none\n  pages: {more: {port: 80, title: More}}\n"),
		"compose.setup-at":        a(add(serverPack(), SetupFile, strings.Replace(setupYAML, "    do:\n", "    at: other\n    do:\n", 1))),
		"compose.setup-with":      a(add(serverPack(), SetupFile, strings.Replace(setupYAML, "    do:\n", "    with: [other]\n    do:\n", 1))),
		"compose.setup-path":      a(add(edit(serverPack(), ComposeFile, "x-popcan:\n", "x-popcan:\n  secrets: {the_key: {make: password}}\n"), SetupFile, strings.Replace(setupYAML, "path: /notes\n", "path: \"/notes?key={the_key}\"\n", 1))),
		"compose.secret-word":     a(add(edit(serverPack(), ComposeFile, "x-popcan:\n", "x-popcan:\n  secrets: {login: {make: password}}\n"), SetupFile, setupYAML)),
		"compose.none-signin":     a(add(edit(serverPack(), ComposeFile, "x-popcan:\n", "x-popcan:\n  first: none\n"), SetupFile, "signin: {way: account}\n")),
		"compose.folder-outside":  comp("x-popcan:\n", "x-popcan:\n  folders: [/DATA/Media/Films]\n"),
		"compose.folder-mount":    comp("      - ./data:/data", "      - ./data:/data\n      - /DATA/Media/Films:/films", "x-popcan:\n", "x-popcan:\n  folders: [/DATA/Media/Films]\n"),
		"image":                   comp("@sha256:5f1c0d2b7a9e4c83b6f05d1e2a7c9b40d3e8f6a1c5b2970e4d8f3a6b1c7e9052", ""),
		"image.latest":            comp("notes:1.2.3@", "notes:latest@"),
		"take-name":               p(add(phonePack(), "takes/com-greenleaf-example/promos.json", takeJSON)),
		"take-of-nothing":         s(add(smallPack(), "takes/other/list.json", "{ \"ref\": \"other#list\", \"on\": \"2026-12-30\" }\n")),
		"too-many-takes": p(add(add(phonePack(), "takes/com-greenleaf-example/promos.81400.json", strings.ReplaceAll(takeJSON, "81500", "81400")),
			"takes/com-greenleaf-example/promos.81450.json", strings.ReplaceAll(takeJSON, "81500", "81450"))),
		"bad-take":        p(add(phonePack(), takeFile, "[]\n")),
		"unknown-ref":     app("first: com-greenleaf-example#promos", "first: com-greenleaf-exampel#promos"),
		"same-version":    before(edit(smallPack(), noteFile, "invented", "other"), "2"),
		"lower-version":   before(smallPack(), "3"),
		"skipped-version": before(edit(smallPack(), File, "version: 2", "version: 9"), "2"),
		"alike":           {id: small, pack: smallPack(), main: map[string]files{"weather-n0te": edit(smallPack(), File, "name: Weather note", "name: Rain")}},
		"alike.name":      {id: small, pack: smallPack(), main: map[string]files{"evening": edit(smallPack(), File, "name: Weather note", "name: W\u0435ather-N\u043ete")}},
	}
}

func writeFiles(t *testing.T, dir string, f files) {
	t.Helper()
	for at, b := range f {
		file := filepath.Join(dir, filepath.FromSlash(at))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func readFiles(t *testing.T, dir string) files {
	t.Helper()
	out := files{}
	err := filepath.WalkDir(dir, func(at string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(at)
		rel, _ := filepath.Rel(dir, at)
		out[filepath.ToSlash(rel)] = b
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func readPacks(t *testing.T, dir string) map[string]files {
	t.Helper()
	list, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	out := map[string]files{}
	for _, d := range list {
		out[d.Name()] = readFiles(t, filepath.Join(dir, d.Name()))
	}
	return out
}

func problemsOf(t *testing.T, dir string) []Problem {
	t.Helper()
	main, packs := readPacks(t, filepath.Join(dir, "main", Folder)), readPacks(t, filepath.Join(dir, Folder))
	if len(packs) != 1 {
		t.Fatalf("%s has %d packs", dir, len(packs))
	}
	var out []Problem
	for id, f := range packs {
		p, problems := Read(id, f, true)
		out = append(out, problems...)
		var others []Header
		for name, before := range main {
			b, _ := Read(name, before, true)
			others = append(others, b.Header)
			if name == id {
				out = append(out, Compare(&b, p)...)
			}
		}
		out = append(out, Clashes(p.Header, others)...)
	}
	return out
}

func TestEveryBadPackIsRefusedForItsReason(t *testing.T) {
	root := filepath.Join("testdata", "bad")
	all := badPacks()
	if *update {
		if err := os.RemoveAll(root); err != nil {
			t.Fatal(err)
		}
		for name, b := range all {
			writeFiles(t, filepath.Join(root, name, Folder, b.id), b.pack)
			for id, f := range b.main {
				writeFiles(t, filepath.Join(root, name, "main", Folder, id), f)
			}
		}
	}
	list, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != len(all) {
		t.Errorf("%d folders for %d refusals: go test ./internal/packs/packfile -run Bad -update", len(list), len(all))
	}
	var said strings.Builder
	for _, name := range slices.Sorted(maps.Keys(all)) {
		dir := filepath.Join(root, name)
		problems := problemsOf(t, dir)
		code, _, _ := strings.Cut(name, ".")
		if !slices.ContainsFunc(problems, func(p Problem) bool { return p.Code == code }) {
			t.Errorf("%s: %v", name, problems)
		}
		fmt.Fprintf(&said, "%s\n", name)
		for _, p := range problems {
			if p.File == "" || p.Text == "" || p.Code == "" || p.Line == 0 && p.File == File && !slices.Contains([]string{"alike", "missing-file", "file-too-big"}, p.Code) {
				t.Errorf("%s: %+v names no place or no way out", name, p)
			}
			fmt.Fprintf(&said, "  %s:%d %s: %s\n", p.File, p.Line, p.Code, p.Text)
		}
	}
	golden := filepath.Join("testdata", "bad.txt")
	if *update {
		if err := os.WriteFile(golden, []byte(said.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if want, err := os.ReadFile(golden); err != nil || string(want) != said.String() {
		t.Errorf("the problems are others than in %s:\n%s", golden, said.String())
	}
}

func TestTheGoodPacksOfTheseTestsAreGood(t *testing.T) {
	t.Parallel()
	for id, f := range map[string]files{small: smallPack(), phone: phonePack(), server: serverPack()} {
		if _, problems := Read(id, f, true); len(problems) > 0 {
			t.Errorf("%s: %v", id, problems)
		}
	}
}
