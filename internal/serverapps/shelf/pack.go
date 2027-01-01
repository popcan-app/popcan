package shelf

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/serverapps/compose"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// FromPack is the server app of a pack that packfile.Read took. The error says what the author has to change.
func FromPack(p packfile.Pack) (App, Test, error) {
	h := p.Server
	if h == nil {
		return App{}, Test{}, wrong("it has no server app")
	}
	files, err := packfile.Installed(p.Header, p.Files)
	if err != nil {
		return App{}, Test{}, wrong(err.Error())
	}
	a := App{
		Name: p.ID, Title: p.Name, Compose: string(files[packfile.ComposeAt(p.ID)]), Purpose: Purpose(h.Purpose), Text: p.Text, Words: h.Words, Replaces: h.Replaces,
		Download: map[string]int64{}, Files: map[string][]byte{}, Disk: megabytes(h.Disk), Processors: h.Processors, Person: h.Person, Broken: p.Broken != nil, Icon: p.Files[packfile.IconFile],
		About: About{Does: h.Does, Phones: h.Phones, Reach: h.Reach, MadeBy: h.MadeBy},
		Steps: p.Steps, Know: p.Know, GoesWith: p.GoesWith, Similar: p.Similar,
	}
	for service, mega := range h.Download {
		a.Download[service] = megabytes(mega)
	}
	for _, x := range h.Pictures {
		a.Pictures = append(a.Pictures, Picture{From: x.Address, Width: x.Width, Height: x.Height, Sum: x.SHA256})
	}
	for at := range files {
		if name, ok := strings.CutPrefix(at, path.Dir(packfile.ComposeAt(p.ID))+"/"+packfile.FilesFolder+"/"); ok {
			a.Files[name] = files[at]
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
	d := json.NewDecoder(strings.NewReader(string(p.Files[packfile.TestFile])))
	d.DisallowUnknownFields()
	if err := d.Decode(&t); err != nil {
		return App{}, Test{}, wrong(packfile.TestFile + " cannot be read: " + err.Error())
	}
	if len(t.Write) == 0 || len(t.Read) == 0 {
		return App{}, Test{}, wrong(packfile.TestFile + " needs write and read")
	}
	if !t.Enter.ok(t.SignIn) {
		return App{}, Test{}, wrong("enter in " + packfile.TestFile + " leaves its app, or sends a password without saying whose it is")
	}
	plan, err := a.reads(p.Files)
	if err == nil {
		err = errors.Join(t.fits(plan), t.serves(plan))
	}
	return a, t, err
}

// megabytes is a size a pack gives in whole MB.
func megabytes(mega int64) int64 { return mega * 1_000_000 }

var (
	stepWord = regexp.MustCompile(`\{([a-z][a-z0-9_]*)\}`)
	// stepWords are those Popcan gives to the steps of a file beside what the sign-in keeps.
	stepWords = []string{"address", "lastaddress", "issuer", "client", "secret", "sub", "login", "password", "mail", "tz", "name", "ownerpassword", spec.WordMessages, spec.WordOwnerMail}
)

// fits holds the test against the pages, the accounts and the secrets of the file.
func (t Test) fits(p spec.Plan) error {
	none := p.First == spec.FirstNone
	switch {
	case none && (len(t.First) > 0 || len(t.SignIn) > 0 || t.Enter != nil):
		return wrong("the app has no accounts, so " + packfile.TestFile + " has no first, signIn or enter")
	case !none && len(t.SignIn) == 0:
		return wrong(packfile.TestFile + " needs signIn, write and read")
	}
	secrets, others := []string{}, []string{}
	for _, s := range p.Secrets {
		if spec.IsWord(s.Name) {
			secrets = append(secrets, s.Name)
		} else {
			others = append(others, s.Name)
		}
	}
	enters := slices.Concat(t.First, t.SignIn)
	if t.Enter != nil {
		enters = append(enters, t.Enter.Steps...)
		if t.Enter.Alive != nil {
			enters = append(enters, *t.Enter.Alive)
		}
	}
	if slices.ContainsFunc(enters, func(q Request) bool { return slices.ContainsFunc(secrets, q.Holds) }) {
		return wrong("a sign-in in " + packfile.TestFile + " sends a secret of the app. Only write and read may do that")
	}
	known := append(spec.BareWords(), secrets...)
	for _, q := range slices.Concat(enters, t.Write, t.Read) {
		if q.At != "" && !slices.ContainsFunc(p.Pages, func(x spec.Page) bool { return x.Service == q.At }) && (p.Web == nil || p.Web.Service != q.At) {
			return wrong(fmt.Sprintf("%s asks at %q, which is no page of the app", packfile.TestFile, q.At))
		}
		if !strings.HasPrefix(q.Path, "/") {
			return wrong(fmt.Sprintf("%s asks for %q, which is no path", packfile.TestFile, q.Path))
		}
		for _, name := range secrets {
			if word := "{" + name + "}"; strings.Contains(q.Path, word) || strings.Contains(strings.Join(q.Has, "\n"), word) {
				return wrong(fmt.Sprintf("%s has %s where it could be read: a secret goes into heads, body and form alone", packfile.TestFile, word))
			}
			if _, takes := q.Keep[name]; takes {
				return wrong(fmt.Sprintf("%s keeps a word that is the secret %s", packfile.TestFile, name))
			}
		}
		for _, name := range others {
			if q.Holds(name) {
				return wrong(fmt.Sprintf("the secret %s is in a step of %s. Give it a name of small letters, digits and _", name, packfile.TestFile))
			}
		}
		if none {
			for _, text := range slices.Concat([]string{q.Path, q.Body}, q.Has, slices.Collect(maps.Values(q.Heads)), slices.Collect(maps.Values(q.Form))) {
				for _, w := range stepWord.FindAllStringSubmatch(text, -1) {
					if !slices.Contains(known, w[1]) {
						return wrong(fmt.Sprintf("%s has {%s}, which nothing gives", packfile.TestFile, w[1]))
					}
				}
			}
			known = slices.AppendSeq(known, maps.Keys(q.Keep))
		}
	}
	return nil
}

// With is the test of an app as it runs: what asks at a page of a part that is off is left out.
func (t Test) With(p spec.Plan) Test {
	on := func(all []Request) []Request {
		return slices.DeleteFunc(slices.Clone(all), func(q Request) bool {
			return q.At != "" && !slices.ContainsFunc(p.Pages, func(x spec.Page) bool { return x.Service == q.At }) && (p.Web == nil || p.Web.Service != q.At)
		})
	}
	t.First, t.SignIn, t.Write, t.Read = on(t.First), on(t.SignIn), on(t.Write), on(t.Read)
	return t
}

// serves wants a sign-in that keeps the words the steps of the file ask with. Only here are both files known.
func (t Test) serves(p spec.Plan) error {
	// The reader held the steps of an app without accounts against all they may know.
	if !p.SetsUp() || p.First == spec.FirstNone {
		return nil
	}
	if t.Enter == nil && (p.OneSignIn != nil || len(p.Settings) > 0 || slices.ContainsFunc(slices.Concat(p.Messages, p.Mail), func(s spec.Sending) bool { return len(s.Steps()) > 0 })) {
		return wrong(composeFile + " has steps for somebody who is signed in, and " + packfile.TestFile + " has no enter")
	}
	if t.Enter == nil {
		return nil
	}
	known := append(slices.Clone(stepWords), p.SecretWords()...)
	recipe := t.Enter.Steps
	if len(recipe) == 0 {
		recipe = t.SignIn
	}
	for _, q := range recipe {
		known = slices.AppendSeq(known, maps.Keys(q.Keep))
	}
	steps := []spec.Step{}
	one := func(s *spec.Step) {
		if s != nil {
			steps = append(steps, *s)
		}
	}
	if o := p.OneSignIn; o != nil {
		one(o.Who)
		one(o.Own)
		steps = append(steps, o.Enable...)
		one(o.Filled)
		one(o.Still)
		steps = slices.Concat(steps, o.Renew, o.Link, o.Person, o.After)
	}
	for _, s := range p.Settings {
		one(s.There)
		steps = append(steps, s.Do...)
		one(s.Check)
	}
	for _, s := range slices.Concat(p.Messages, p.Mail) {
		steps = append(steps, s.Steps()...)
	}
	for _, s := range steps {
		texts := append([]string{s.Path, s.Body}, slices.Concat(s.Has, s.Lacks, slices.Collect(maps.Values(s.Heads)), slices.Collect(maps.Values(s.Form)))...)
		if m := s.Merge; m != nil {
			texts = append(append(texts, m.Path, m.Put, m.With), m.When...)
		}
		if x := s.Run; x != nil {
			texts = append(append(texts, x.Input), x.Args...)
		}
		if s.From != "" {
			texts = append(texts, "{"+s.From+"}")
		}
		for _, text := range texts {
			for _, w := range stepWord.FindAllStringSubmatch(text, -1) {
				if !slices.Contains(known, w[1]) {
					return wrong(fmt.Sprintf("a step of %s has {%s}, which the sign-in in %s does not keep", composeFile, w[1], packfile.TestFile))
				}
			}
		}
		known = slices.AppendSeq(known, maps.Keys(s.Keep))
		if s.Leads != "" {
			known = append(known, s.Leads)
		}
	}
	return nil
}

// reads wants a file whose plan holds with all of its parts and whatever the owner answers, and which asks them little.
func (a App) reads(files map[string][]byte) (spec.Plan, error) {
	answers, on := map[string]string{}, packfile.AllOn(files)
	read := func() (spec.Plan, []spec.Line) {
		return compose.Read(compose.Files{Compose: []byte(a.Compose), Override: on, Own: packfile.OwnFiles(files)}, compose.Vars{PUID: "1000", PGID: "1000", TZ: "UTC", Answers: answers})
	}
	_, lines := read()
	open := spec.Unanswered(lines)
	for _, name := range open {
		answers[name] = "x"
	}
	p, lines := read()
	for _, l := range lines {
		if spec.Blocked([]spec.Line{l}) {
			at, line := packfile.Place(files, packfile.ComposeAt(a.Name), l.Line)
			return p, wrong(fmt.Sprintf("%s:%d is refused: %s %s", at, line, l.Code, l.Detail))
		}
	}
	if p.App != a.Name {
		return p, wrong(composeFile + " has the name " + p.App + ", and the pack is " + a.Name)
	}
	asks := len(open)
	for _, s := range p.Secrets {
		if s.Ask != "" {
			asks++
		}
	}
	if asks > MaxAsks {
		return p, wrong(fmt.Sprintf("it asks the owner %d things, and %d are the most", asks, MaxAsks))
	}
	return p, nil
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
