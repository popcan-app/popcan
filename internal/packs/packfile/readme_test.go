package packfile

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	townYAML = `format: 1
version: 3
name: Town library
text: Finds books & lends them out.
news: Films are new.
authors:
  - github: ada-example
popcan: 0.1.0
steps:
  - Open Shelves and add your first book.
  - "2. Then lend it."
know:
  - You answer for what you lend.
goes_with:
  notes-example: Keeps what you thought of a book.
  unknown-example: Is not here.
similar:
  notes-example: Town library counts books; Notes example only *writes* about them.
server:
  purpose: documents
  download:
    shelves: 850
    loans: 151
    films: 0
    jobs: 3
  disk: 2048
  processors:
    - arm64
    - amd64
  does:
    - Every book gets a number.
  phones: Its page works on a phone.
  made_by:
    - name: Shelves
      site: https://example.com/shelves_(app)
      code: https://example.com/code
      maker: Ada | Bob
      licence: MIT
    - name: Lender
      service: loans
      code: https://example.com/lender
      maker: Bob
      licence: GPL-3.0
    - name: Reels
      service: films
      code: https://example.com/reels
      maker: Bob
      licence: GPL-3.0
    - name: Clock
      service: jobs
      code: https://example.com/clock
      maker: Bob
      licence: GPL-3.0
  reach:
    shared:Media/Films: It plays them.
    shared:.: It shows all of them.
    own: The list of books.
    internet: It gets covers.
`
	townCompose = `name: town-library
services:
  shelves:
    image: example/shelves:1
  loans:
    profiles: [lending]
    image: example/loans:1
  films:
    profiles: [films]
    image: example/loans:1
  jobs:
    image: example/jobs:1
x-popcan:
  version: 1
  parts:
    lending: {name: Lending, text: Keeps who has which book., default: true}
    films: {name: Films, text: Lends <b>films</b> too., needs: [lending, other]}
    other: {name: Other things, text: Lends the rest.}
  web: {service: shelves, port: 80, title: Shelves}
  pages:
    loans: {port: 80, title: Loans}
  first: none
`
)

func town() files {
	return files{File: []byte(townYAML), ComposeFile: []byte(townCompose), SetupFile: []byte("settings: []\n"), TestFile: []byte("{}"), IconFile: []byte("RIFF"), "files/a.conf": nil}
}

func headOf(t *testing.T, id string, f files) Header {
	t.Helper()
	h, problems := Parse(id, f[File])
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	return h
}

func TestTheMadeReadme(t *testing.T) {
	t.Parallel()
	example := example(t)
	for file, got := range map[string][]byte{
		"readme-solution.md": Readme(headOf(t, "town-library", town()), town(), map[string]string{server: "Notes example"}),
		"readme-app.md":      Readme(headOf(t, server, serverPack()), serverPack(), nil),
		filepath.Join("example", Folder, phone, ReadmeFile): Readme(headOf(t, phone, example), example, nil),
	} {
		at := filepath.Join("testdata", file)
		if *update {
			if err := os.WriteFile(at, got, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if want, err := os.ReadFile(at); err != nil || string(want) != string(got) {
			t.Errorf("%s is another one: go test ./internal/packs/packfile -run Readme -update\n%s", at, got)
		}
	}
}

func TestWordsOfAReadmeStayWords(t *testing.T) {
	t.Parallel()
	f := town()
	h := headOf(t, "town-library", f)
	h.Name = "# a | [b](https://evil.example)"
	h.Text = "<img src=x> `code` *bold* &lt; ![x](y)"
	h.Server.MadeBy = append(h.Server.MadeBy, MadeBy{Name: "Nowhere"})
	edit(f, ComposeFile, "text: Keeps who has which book.", `text: "Keeps\r\r# books\n\n# too"`)
	h.Know = []string{"- a list", "1. a number", "a\\b"}
	got := string(Readme(h, f, map[string]string{server: "](x)"}))
	for _, want := range []string{
		"\n# \\# a \\| \\[b\\](https://evil.example)\n", "\n\\<img src=x\\> \\`code\\` \\*bold\\* \\&lt; !\\[x\\](y)\n", "\n- \\- a list\n", "\n- 1\\. a number\n", "\n- a\\\\b\n", "| Keeps  # books  # too |", "\nAlways there: Shelves, Clock.\n", "- [\\](x)](../notes-example/README.md)",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("%q is not in\n%s", want, got)
		}
	}
}

func TestLists(t *testing.T) {
	t.Parallel()
	pack := func(id string, f files) Pack { return Pack{Header: headOf(t, id, f), Files: f} }
	f := town()
	edit(f, File, "popcan: 0.1.0\n", "popcan: 0.1.0\nfrom:\n  - {address: https://example.com/icon.png, licence: MIT, what: The picture icon.webp.}\n")
	packs := []Pack{pack("town-library", f), pack(small, smallPack()), pack(phone, phonePack()), pack(server, serverPack())}
	readme, notice := "# A\n\n"+listBegin+"\nold\n"+listEnd+"\n\nB\n", "A\n"+iconsBegin+"\n"+iconsEnd+"\n"
	r, n, err := Lists([]byte(readme), []byte(notice), packs)
	if err != nil {
		t.Fatal(err)
	}
	want := "# A\n\n" + listBegin + `

### Documents

- [Town library](packs/town-library/README.md): Finds books & lends them out. With parts: Lending, Films, Other things.

### Notes

- [Notes example](packs/notes-example/README.md): Keeps short notes on your server.

### Apps on the phone

- [Greenleaf promos](packs/com-greenleaf-example/README.md): Lists the current promos of the Greenleaf grocery app.

### Other

- [Weather note](packs/weather-note/README.md): Writes the weather of tomorrow into a note each evening.

` + listEnd + "\n\nB\n"
	if string(r) != want {
		t.Errorf("%s", r)
	}
	if want := "A\n" + iconsBegin + "\npacks/town-library/icon.webp\n  https://example.com/icon.png\n" + iconsEnd + "\n"; string(n) != want {
		t.Errorf("%s", n)
	}
	if again, _, err := Lists(r, n, packs); err != nil || string(again) != want {
		t.Errorf("%v %s", err, again)
	}
	if _, _, err := Lists([]byte("# A\n"), []byte(notice), packs); !errors.Is(err, ErrMarks) {
		t.Error(err)
	}
}
