package shelf

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/serverapps/compose"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

const iconFile = "icon.webp"

// FromPack is the server app of a pack that packfile.Read took. The error says what the author has to change.
func FromPack(p packfile.Pack) (App, Test, error) {
	h := p.Server
	if h == nil {
		return App{}, Test{}, wrong("it has no server app")
	}
	folder := packfile.FilesFolder + "/server/" + p.ID + "/"
	a := App{
		Name: p.ID, Title: p.Name, Compose: string(p.Files[folder+composeFile]), Purpose: Purpose(h.Purpose), Text: p.Text, Words: h.Words, Replaces: h.Replaces,
		Download: h.Download, Disk: h.Disk, Processors: h.Processors, Person: h.Person, Broken: p.Broken != nil, Icon: p.Files[iconFile],
		About: About{Does: h.Does, Phones: h.Phones, Site: h.Site, Code: h.Code, Maker: h.Maker, Licence: h.Licence, Reach: h.Reach},
	}
	for _, x := range h.Pictures {
		a.Pictures = append(a.Pictures, Picture{From: x.Address, Width: x.Width, Height: x.Height, Sum: x.SHA256})
	}
	for at := range p.Files {
		if strings.HasPrefix(at, folder) && at != folder+composeFile {
			return App{}, Test{}, wrong("files beside " + composeFile + " cannot be installed yet: " + at)
		}
	}
	switch {
	case !slices.Contains(Purposes, a.Purpose):
		return App{}, Test{}, wrong(fmt.Sprintf("the purpose %q is not one of %v", h.Purpose, Purposes))
	case a.Compose == "" || len(a.Compose) > maxFile:
		return App{}, Test{}, wrong(composeFile + " is missing, empty or too long")
	case !a.ok():
		return App{}, Test{}, wrong("a field of server in " + packfile.File + " is missing or has a value that no server app can have")
	}
	t := Test{}
	d := json.NewDecoder(strings.NewReader(string(p.Files[testFile])))
	d.DisallowUnknownFields()
	if err := d.Decode(&t); err != nil {
		return App{}, Test{}, wrong(testFile + " cannot be read: " + err.Error())
	}
	if len(t.SignIn) == 0 || len(t.Write) == 0 || len(t.Read) == 0 {
		return App{}, Test{}, wrong(testFile + " needs signIn, write and read")
	}
	if !t.Enter.ok(t.SignIn) {
		return App{}, Test{}, wrong("enter in " + testFile + " leaves its app, or sends a password without saying whose it is")
	}
	return a, t, a.reads()
}

// reads wants a file whose plan holds whatever the owner answers, and which asks them little.
func (a App) reads() error {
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
	for _, l := range lines {
		if spec.Blocked([]spec.Line{l}) {
			return wrong(fmt.Sprintf("%s:%d is refused: %s %s", composeFile, l.Line, l.Code, l.Detail))
		}
	}
	if p.App != a.Name {
		return wrong(composeFile + " has the name " + p.App + ", and the pack is " + a.Name)
	}
	asks := len(open)
	for _, s := range p.Secrets {
		if s.Ask != "" {
			asks++
		}
	}
	if asks > MaxAsks {
		return wrong(fmt.Sprintf("it asks the owner %d things, and %d are the most", asks, MaxAsks))
	}
	return nil
}

func wrong(says string) error { return errors.Join(ErrShelf, errors.New(says)) }

// Packed is a server app with its test and the version of its pack.
type Packed struct {
	App     App
	Test    Test
	Version int
}

// FromPacks reads the server apps below packs/ in the order of Purposes. One that is wrong is left out and named in the error.
func FromPacks(from fs.FS) ([]Packed, error) {
	dirs, err := fs.ReadDir(from, packfile.Folder)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Packed
	var bad error
	for _, d := range dirs {
		p, err := packOf(from, d.Name())
		if err == nil && p.Kind() != packfile.Server {
			continue
		}
		x := Packed{Version: p.Version}
		if err == nil {
			x.App, x.Test, err = FromPack(p)
		}
		if err != nil {
			bad = errors.Join(bad, fmt.Errorf("%s: %w", d.Name(), err))
			continue
		}
		out = append(out, x)
	}
	slices.SortStableFunc(out, func(a, b Packed) int {
		return slices.Index(Purposes, a.App.Purpose) - slices.Index(Purposes, b.App.Purpose)
	})
	return out, bad
}

func packOf(from fs.FS, id string) (packfile.Pack, error) {
	at, files := path.Join(packfile.Folder, id), map[string][]byte{}
	err := fs.WalkDir(from, at, func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		files[strings.TrimPrefix(name, at+"/")], err = fs.ReadFile(from, name)
		return err
	})
	if err != nil {
		return packfile.Pack{}, err
	}
	p, problems := packfile.Read(id, files, true)
	for _, x := range problems {
		err = errors.Join(err, fmt.Errorf("%s:%d: %s", x.File, x.Line, x.Text))
	}
	return p, err
}
