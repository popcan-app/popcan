// Package shelf reads server apps out of packs and has the public list of others with what is known of its files.
package shelf

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io/fs"
	"maps"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

const (
	composeFile = "compose.yaml"
	moreFile    = "more.json"

	maxFile = 256 << 10
	maxText = 200

	maxDoes    = 4
	maxLicence = 40
	// MaxAsks is how many questions a checked app may put to the owner.
	MaxAsks = 3
)

// ErrShelf is a file of the shelf that is not as it should be. It names the file.
var ErrShelf = errors.New("shelf: this file cannot be used")

// Purpose is what somebody looks for. The panel has the words.
type Purpose string

const (
	Photos     Purpose = "photos"
	Films      Purpose = "films"
	Files      Purpose = "files"
	Documents  Purpose = "documents"
	Audiobooks Purpose = "audiobooks"
	Music      Purpose = "music"
	Shares     Purpose = "shares"
	Recipes    Purpose = "recipes"
	Notes      Purpose = "notes"
	News       Purpose = "news"
	Bookmarks  Purpose = "bookmarks"
	Passwords  Purpose = "passwords"
)

// Purposes are all purposes in the order the panel shows them.
var Purposes = []Purpose{Photos, Films, Files, Documents, Audiobooks, Music, Shares, Recipes, Notes, News, Bookmarks, Passwords}

// App is the server app of a pack.
type App struct {
	// Files are those beside the compose file, by their names below files/.
	Files map[string][]byte
	Name  string
	// Title is the name people read.
	Title string
	// Compose is the whole file, byte for byte what is installed.
	Compose string
	Purpose Purpose
	// Text says in one sentence what it does.
	Text string
	// Words and Replaces find it: what somebody types, and the services it stands in for.
	Words, Replaces []string
	// Download is what the image of each service takes on the line, Disk what app and images need on the disk to begin with, in
	// bytes. Of several services with one image the first has the size.
	Download map[string]int64
	Disk     int64
	// Processors are those it was tested on, amd64 and arm64.
	Processors []string
	// Person says that this version asks somebody to do something first, so it never comes by itself.
	Person bool
	// Broken is an app that does not work now. It is neither installed nor updated until it is mended.
	Broken bool
	About  About
	// Steps say what to do first, Know what is good to know before. GoesWith says why another pack goes well with it,
	// Similar how this one differs from another that does the same job.
	Steps, Know       []string
	GoesWith, Similar map[string]string
	// Icon is a picture in WebP. Pictures are fetched when somebody looks at the app.
	Icon     []byte
	Pictures []Picture
}

// About is what the page of an app says beside Text, in sentences of ours. What is not known is left out.
type About struct {
	Does   []string
	Phones string
	// MadeBy are its programs. Their addresses are https.
	MadeBy []packfile.MadeBy
	// Reach says what the app does with what it can reach: own, internet, outside, shared:<folder> or app:<name>.
	Reach map[string]string
}

var reachForm = regexp.MustCompile(`^(own|internet|outside|(shared|app):.+)$`)

func (a About) ok() bool {
	says := func(s string) bool { return s != "" && len(s) <= maxText }
	for at, s := range a.Reach {
		if !reachForm.MatchString(at) || !says(s) {
			return false
		}
	}
	for _, by := range a.MadeBy {
		for _, at := range []string{by.Site, by.Code} {
			if u, err := url.Parse(at); at != "" && (err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || len(at) > maxText) {
				return false
			}
		}
		if len(by.Licence) > maxLicence {
			return false
		}
	}
	return len(a.Does) <= maxDoes && !slices.ContainsFunc(a.Does, func(s string) bool { return !says(s) }) && len(a.Phones) <= maxText
}

// Fetches is what the images of some services take on the line, each image once. all is the plan with every part on.
func (a App) Fetches(all spec.Plan, services ...string) (sum int64) {
	size, wants := map[spec.Image]int64{}, map[spec.Image]bool{}
	for _, s := range all.Services {
		size[s.Image] = max(size[s.Image], a.Download[s.Name])
		wants[s.Image] = wants[s.Image] || slices.Contains(services, s.Name)
	}
	for image, wanted := range wants {
		if wanted {
			sum += size[image]
		}
	}
	return sum
}

func (a App) fetched() (sum int64) {
	for _, n := range a.Download {
		sum += n
	}
	return sum
}

// Sum is how a file is known here: the SHA-256 of its bytes, as hex.
func Sum(file string) string {
	s := sha256.Sum256([]byte(file))
	return hex.EncodeToString(s[:])
}

// Request is one step of a test. Its texts may hold {login}, {password}, {address}, what Keep of an earlier step
// named, and in what is sent the secrets of the file whose names are words.
type Request struct {
	// At is the service whose page is asked, empty for the main one.
	At     string            `json:"at,omitempty"`
	Method string            `json:"method"`
	Path   string            `json:"path"`
	Heads  map[string]string `json:"heads,omitempty"`
	Body   string            `json:"body,omitempty"`
	// Form is sent as a form in place of Body.
	Form   map[string]string `json:"form,omitempty"`
	Status int               `json:"status"`
	// Has are texts that must be in the answer. {login} is what a page of HTML makes of it.
	Has []string `json:"has,omitempty"`
	// Keep takes the first group of each expression out of the answer.
	Keep map[string]string `json:"keep,omitempty"`
}

// Filled is the request with the words in it. given are more words whose values may hold anything, as a password may.
func (q Request) Filled(words map[string]string, given ...string) (path string, heads map[string]string, body string) {
	with := func(as func(string) string) func(string) string {
		pairs := []string{}
		for k, x := range words {
			if k == "login" || k == "password" || slices.Contains(given, k) {
				x = as(x)
			}
			pairs = append(pairs, "{"+k+"}", x)
		}
		return strings.NewReplacer(pairs...).Replace
	}
	fill := with(func(x string) string { return x })
	heads, body = map[string]string{}, with(inJSON)(q.Body)
	switch {
	case q.Form != nil:
		form := url.Values{}
		for k, x := range q.Form {
			form.Set(k, fill(x))
		}
		heads["Content-Type"], body = "application/x-www-form-urlencoded", form.Encode()
	case q.Body != "":
		heads["Content-Type"] = "application/json"
	}
	for k, x := range q.Heads {
		heads[k] = fill(x)
	}
	return with(url.QueryEscape)(q.Path), heads, body
}

// inJSON is a text as it stands between the quotes of a JSON string.
func inJSON(s string) string {
	b, err := json.Marshal(s)
	if err != nil {
		return ""
	}
	return string(b[1 : len(b)-1])
}

// Holds says that the request carries this word.
func (q Request) Holds(word string) bool {
	in := func(s string) bool { return strings.Contains(s, "{"+word+"}") }
	for _, m := range []map[string]string{q.Heads, q.Form} {
		for _, x := range m {
			if in(x) {
				return true
			}
		}
	}
	return in(q.Path) || in(q.Body)
}

// Takes holds an answer against what the request expects and keeps its words. The error names what is wrong and nothing of
// the answer.
func (q Request) Takes(status int, body string, words map[string]string) error {
	at := q.Method + " " + q.Path
	if status != q.Status {
		return fmt.Errorf("%s: %d", at, status)
	}
	for _, has := range q.Has {
		if !holds(body, has, words) {
			return fmt.Errorf("%s: %q is not in the answer", at, has)
		}
	}
	for name, is := range q.Keep {
		re, err := regexp.Compile(is)
		if err != nil {
			return ErrShelf
		}
		found := re.FindStringSubmatch(body)
		if len(found) < 2 {
			return fmt.Errorf("%s: no %s in the answer", at, name)
		}
		words[name] = found[1]
		if strings.HasPrefix(strings.TrimSpace(body), "<") {
			words[name] = html.UnescapeString(found[1])
		}
	}
	return nil
}

func holds(body, has string, words map[string]string) bool {
	return strings.Contains(body, strings.ReplaceAll(has, "{login}", html.EscapeString(words["login"])))
}

// Lacks is the first text or word of the request that is not in the answer, as the request has it.
func (q Request) Lacks(body string, words map[string]string) string {
	for _, has := range q.Has {
		if !holds(body, has, words) {
			return has
		}
	}
	for _, name := range slices.Sorted(maps.Keys(q.Keep)) {
		if re, err := regexp.Compile(q.Keep[name]); err != nil || len(re.FindStringSubmatch(body)) < 2 {
			return name
		}
	}
	return ""
}

// Test is what a machine does with an app: it signs in, writes, and reads that again after a restart, a new address, an
// update and a restore, each time as a new browser. It can run no program.
type Test struct {
	Answers map[string]string `json:"answers,omitempty"`
	Secrets map[string]string `json:"secrets,omitempty"`
	// First is done once, before the first sign-in: somebody makes the account the app belongs to.
	First  []Request `json:"first,omitempty"`
	SignIn []Request `json:"signIn"`
	Write  []Request `json:"write"`
	Read   []Request `json:"read"`
	// Enter is how the door signs somebody in who opens the app from the panel. Without it they do that themselves.
	Enter *Enter `json:"enter,omitempty"`
}

// Enter gives a browser a session of the app. The password is in none of what the browser gets.
type Enter struct {
	// Login is the account the app comes with. The owner takes it over with the steps of First.
	Login string `json:"login,omitempty"`
	// Old is the password that account comes with, which First replaces and which has to be refused after that.
	Old string `json:"old,omitempty"`
	// Steps stand in for SignIn where the page wants another session than a program.
	Steps []Request `json:"steps,omitempty"`
	// Alive is asked with the cookies a browser has. Answered as expected, that session goes on and no other is made.
	Alive *Request `json:"alive,omitempty"`
	// Store are keys of localStorage and Cookies such as the page of the app would set itself, filled with what Keep found.
	Store   map[string]string `json:"store,omitempty"`
	Cookies map[string]string `json:"cookies,omitempty"`
	// Frame says that the page works inside the panel.
	Frame bool `json:"frame,omitempty"`
}

// givenWords come from Popcan. An answer of the app that could replace one would choose whose password is sent where.
var givenWords = []string{"login", "password", "address", "device", "now", "role"}

// ok wants a recipe that stays at its app and names whose password it sends, or a member would knock at the owner's account.
func (e *Enter) ok(signIn []Request) bool {
	if e == nil {
		return true
	}
	if e.Old != "" && e.Login == "" {
		return false
	}
	steps := e.Steps
	if len(steps) == 0 {
		steps = signIn
	}
	if e.Alive != nil {
		if e.Alive.Holds("password") {
			return false
		}
		steps = append(slices.Clone(steps), *e.Alive)
	}
	for _, q := range steps {
		if q.Holds("password") && !q.Holds("login") || !strings.HasPrefix(q.Path, "/") {
			return false
		}
		for name := range q.Keep {
			if slices.Contains(givenWords, name) {
				return false
			}
		}
	}
	for _, m := range []map[string]string{e.Store, e.Cookies} {
		for name, value := range m {
			if name == "" || strings.Contains(value, "{password}") {
				return false
			}
		}
	}
	return true
}

// Source is the public list the other apps come from, at one commit. Path of an Other is below Files.
type Source struct {
	Name    string `json:"name"`
	Page    string `json:"page"`
	Files   string `json:"files"`
	Commit  string `json:"commit"`
	Licence string `json:"licence"`
}

// Why an app of the list is not offered.
type Why string

const (
	HomeNetwork Why = "home-network"
	OpenPorts   Why = "open-ports"
	ImageGone   Why = "image-gone"
)

// Other is one app of the list. With Why it is not offered, only named when somebody looks for it.
type Other struct {
	Name  string `json:"name"`
	Title string `json:"title"`
	Kind  string `json:"kind"`
	// Text says in one sentence of ours what it does. An app that is not offered has none.
	Text       string   `json:"text,omitempty"`
	Words      []string `json:"words,omitempty"`
	Replaces   []string `json:"replaces,omitempty"`
	Path       string   `json:"path"`
	Sum        string   `json:"sum"`
	Processors []string `json:"processors"`
	// Lost says in one sentence what the mended file does without. A mend has one when something is lost.
	Lost string `json:"lost,omitempty"`
	Why  Why    `json:"why,omitempty"`
}

type list struct {
	Source Source  `json:"source"`
	Apps   []Other `json:"apps"`
}

// Shelf is all of it. The zero one is empty.
type Shelf struct {
	mends map[string]string
	more  list

	categories []Category
	front      Front
	icons      map[string]Icon
	facts      map[string]Facts
	from       fs.FS
}

//go:embed all:mends all:icons more.json categories.json icons.json facts.json shop.json listed.zip
var files embed.FS

// Embedded is the shelf of this version of Popcan.
var Embedded = sync.OnceValues(func() (*Shelf, error) { return Load(files) })

func Load(from fs.FS) (*Shelf, error) {
	s := &Shelf{mends: map[string]string{}, from: from}
	if err := decode(from, moreFile, &s.more); err != nil {
		return nil, err
	}
	for _, o := range s.more.Apps {
		if !o.ok() {
			return nil, bad(moreFile)
		}
	}
	mends, err := fs.ReadDir(from, "mends")
	if err != nil {
		return nil, bad("mends")
	}
	for _, m := range mends {
		name, ok := strings.CutSuffix(m.Name(), ".yaml")
		if !ok {
			continue
		}
		at := path.Join("mends", m.Name())
		if !slices.ContainsFunc(s.more.Apps, func(o Other) bool { return o.Name == name }) {
			return nil, bad(at)
		}
		if s.mends[name], err = text(from, at); err != nil {
			return nil, err
		}
	}
	return s, s.loadShop(from)
}

func bad(file string) error { return errors.Join(ErrShelf, errors.New(file)) }

func text(from fs.FS, name string) (string, error) {
	b, err := fs.ReadFile(from, name)
	if err != nil || len(b) == 0 || len(b) > maxFile {
		return "", bad(name)
	}
	return string(b), nil
}

func decode(from fs.FS, name string, to any) error {
	b, err := fs.ReadFile(from, name)
	if err != nil {
		return bad(name)
	}
	d := json.NewDecoder(strings.NewReader(string(b)))
	d.DisallowUnknownFields()
	if d.Decode(to) != nil {
		return bad(name)
	}
	return nil
}

var sumForm = regexp.MustCompile(`^[0-9a-f]{64}$`)

func runsOn(processors []string) bool {
	return len(processors) > 0 && !slices.ContainsFunc(processors, func(p string) bool { return p != "amd64" && p != "arm64" })
}

func (a App) ok() bool {
	return spec.ValidApp(a.Name) && slices.Contains(Purposes, a.Purpose) && a.Text != "" && len(a.Text) <= maxText && wordsOK(a.Words) && wordsOK(a.Replaces) && a.fetched() > 0 && a.Disk > 0 && a.About.ok() && runsOn(a.Processors)
}

func (o Other) ok() bool {
	return o.Name != "" && o.Title != "" && o.Path != "" && sumForm.MatchString(o.Sum) && len(o.Lost) <= maxText && (o.Why != "" || runsOn(o.Processors) && o.Text != "") && len(o.Text) <= maxText && wordsOK(o.Words) && wordsOK(o.Replaces) &&
		slices.Contains([]Why{"", HomeNetwork, OpenPorts, ImageGone}, o.Why)
}

func (s *Shelf) Source() Source { return s.more.Source }

// Others are all apps of the public list, those that are not offered too.
func (s *Shelf) Others() []Other { return slices.Clone(s.more.Apps) }

// Mend is the override for a known file of the public list, by its bytes alone.
func (s *Shelf) Mend(compose string) (o Other, override string, ok bool) {
	sum := Sum(compose)
	for _, o := range s.more.Apps {
		if o.Sum == sum && s.mends[o.Name] != "" {
			return o, s.mends[o.Name], true
		}
	}
	return Other{}, "", false
}
