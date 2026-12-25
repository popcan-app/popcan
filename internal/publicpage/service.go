package publicpage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/bookings"
	"github.com/popcan-app/popcan/internal/npmget"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	// React is the version of react and react-dom every page is built with.
	React = "19.3.1"

	// recipe is part of a page's version: raise it to have every kept page built again.
	recipe = "3"

	maxTitle       = 120
	maxDescription = 300
	maxBuilds      = 16
)

// Builder splits a page and builds its browser half (runner.Host).
type Builder interface {
	BuildPage(ctx context.Context, source string, packages map[string]string, files map[string][]byte) (runner.Page, error)
}

// Packages gives the files of React and of what a page pins (npmget.Service).
type Packages interface {
	Tree(ctx context.Context, pins npmget.Pins) (npmget.Tree, error)
}

// Describer reads the functions of a server half as it reads those of a skill (skills.Service).
type Describer interface {
	Check(ctx context.Context, files scripthost.Files) (skills.Meta, []scripthost.FnSpec, error)
	AnalyzePage(ctx context.Context, source string, meta skills.Meta, fns []scripthost.FnSpec) ([]scripthost.Problem, error)
}

// Types checks the types of a page (typecheck.Checker).
type Types interface {
	CheckPage(ctx context.Context, source, decls string) ([]scripthost.Problem, error)
}

type Options struct {
	Q *db.Queries
	// Builder may be nil where no container builds anything.
	Builder  Builder
	Packages Packages
	Skills   Describer
	Types    Types
	Now      func() time.Time
	// Kept is called after each pass of Keep, also one that left pages unbuilt.
	Kept func(ctx context.Context) error
	// Gone is called before a page is forgotten because its file is.
	Gone func(ctx context.Context, name string) error
}

// Page is a page of main, built.
type Page struct {
	Name string
	// Version changes with the source, with React and with the way pages are built.
	Version     string
	Title       string
	Description string
	Functions   []scripthost.FnSpec
	// Hosts are those of meta.hosts, which functions with the need net may reach.
	Hosts    []string
	Bookings map[string]json.RawMessage
	// Shared names the values both halves hold. The owner sees them before the page is published.
	Shared []string
	// SecretFields says that the source names a field for a password or a card number.
	SecretFields bool
	// Browser is the script visitors get, with the licences of what it holds. It is a file of its own, never part of HTML.
	Browser string
	// Server never leaves this server.
	Server  string
	BuiltAt time.Time
}

const (
	SecretPassword = "password"
	SecretCard     = "card"
)

type built struct {
	page     Page
	problems []scripthost.Problem
}

type Service struct {
	o     Options
	mu    sync.Mutex
	kept  map[string]built
	order []string
	react *react
}

type react struct {
	files  map[string][]byte
	notice string
}

func New(o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Service{o: o, kept: map[string]built{}}
}

func version(source string) string {
	sum := sha256.Sum256([]byte(recipe + "\n" + React + "\n" + source))
	return hex.EncodeToString(sum[:])[:40]
}

// Files are what agents read to write a page, by their paths in .popcan/.
func (s *Service) Files() map[string]string {
	out := map[string]string{"public.d.ts": Declarations, "public.md": Guide}
	for name, src := range map[string]string{"booking": Booking, "contact": Contact, "countdown": Countdown, "poll": Poll, "questions": Questions} {
		out["examples/public/"+name+"/index.tsx"] = src
	}
	return out
}

func (s *Service) Check(ctx context.Context, name, source string) (skills.ProgramReport, []scripthost.Problem, error) {
	b, err := s.build(ctx, source)
	if err != nil {
		return skills.ProgramReport{}, nil, err
	}
	report := skills.ProgramReport{Name: name, Title: b.page.Title, Functions: []string{}, Shared: append([]string{}, b.page.Shared...)}
	for _, f := range b.page.Functions {
		report.Functions = append(report.Functions, f.Name)
	}
	return report, b.problems, nil
}

// Keep builds the pages of main that are new or changed and forgets those that are gone. A page that cannot be built
// keeps its last build, whose version then is not that of its source.
func (s *Service) Keep(ctx context.Context, main map[string]string) error {
	err := s.keep(ctx, main)
	if s.o.Kept != nil {
		err = errors.Join(err, s.o.Kept(ctx))
	}
	return err
}

func (s *Service) keep(ctx context.Context, main map[string]string) error {
	rows, err := s.o.Q.ListPublicPageVersions(ctx)
	if err != nil {
		return err
	}
	have := map[string]string{}
	for _, r := range rows {
		have[r.Name] = r.Version
		if _, ok := main[r.Name]; !ok {
			if s.o.Gone != nil {
				if err := s.o.Gone(ctx, r.Name); err != nil {
					return err
				}
			}
			if err := s.o.Q.DeletePublicPage(ctx, r.Name); err != nil {
				return err
			}
		}
	}
	var errs []error
	for name, source := range main {
		if have[name] == version(source) {
			continue
		}
		b, err := s.build(ctx, source)
		if errors.Is(err, scripthost.ErrUnavailable) && !lost(err) {
			return errors.Join(append(errs, err)...)
		}
		if err == nil && broken(b.problems) {
			err = fmt.Errorf("publicpage: %s has errors", name)
		}
		if err == nil {
			err = s.put(ctx, name, b.page)
		}
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func (s *Service) put(ctx context.Context, name string, p Page) error {
	functions, ferr := json.Marshal(p.Functions)
	bookings, berr := json.Marshal(p.Bookings)
	shared, serr := json.Marshal(p.Shared)
	hosts, herr := json.Marshal(append([]string{}, p.Hosts...))
	if err := errors.Join(ferr, berr, serr, herr); err != nil {
		return err
	}
	secret := int64(0)
	if p.SecretFields {
		secret = 1
	}
	return s.o.Q.PutPublicPage(ctx, db.PutPublicPageParams{
		Name: name, Version: p.Version, Title: p.Title, Description: p.Description, Functions: string(functions),
		Bookings: string(bookings), Shared: string(shared), Browser: p.Browser, Server: p.Server, Hosts: string(hosts), SecretFields: secret, BuiltAt: s.o.Now().Unix(),
	})
}

// Get is the page of main with that name as it was last built.
func (s *Service) Get(ctx context.Context, name string) (Page, error) {
	r, err := s.o.Q.GetPublicPage(ctx, name)
	if err != nil {
		return Page{}, err
	}
	p := Page{Name: r.Name, Version: r.Version, Title: r.Title, Description: r.Description, Browser: r.Browser, Server: r.Server, SecretFields: r.SecretFields == 1, BuiltAt: time.Unix(r.BuiltAt, 0)}
	return p, errors.Join(json.Unmarshal([]byte(r.Functions), &p.Functions), json.Unmarshal([]byte(r.Bookings), &p.Bookings), json.Unmarshal([]byte(r.Shared), &p.Shared), json.Unmarshal([]byte(r.Hosts), &p.Hosts))
}

// secretFields finds what a browser fills with a password or a card, in JSX and in props written as an object.
var secretFields = regexp.MustCompile("(?i)\\btype[\"']?\\s*[=:]\\s*\\{?\\s*[\"'`]password[\"'`]|((current|new)-password|cc-(number|csc|exp))\\b")

// SecretKinds are what a page's source or script asks a visitor for: a password, a card.
func SecretKinds(code string) []string {
	out := []string{}
	for _, m := range secretFields.FindAllStringSubmatch(code, -1) {
		kind := SecretPassword
		if strings.HasPrefix(strings.ToLower(m[1]), "cc-") {
			kind = SecretCard
		}
		if !slices.Contains(out, kind) {
			out = append(out, kind)
		}
	}
	return out
}

func broken(ps []scripthost.Problem) bool {
	return slices.ContainsFunc(ps, func(p scripthost.Problem) bool { return p.Severity == scripthost.SeverityError })
}

// build answers the same source from memory: a draft is checked at each edit, before it lands and when it is kept.
func (s *Service) build(ctx context.Context, source string) (built, error) {
	v := version(source)
	s.mu.Lock()
	b, ok := s.kept[v]
	s.mu.Unlock()
	if ok {
		return b, nil
	}
	b, whole, err := s.make(ctx, source)
	if err != nil {
		return built{}, err
	}
	b.page.Version = v
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.kept[v]; !ok && whole {
		s.kept[v], s.order = b, append(s.order, v)
		if len(s.order) > maxBuilds {
			delete(s.kept, s.order[0])
			s.order = s.order[1:]
		}
	}
	return b, nil
}

func problem(severity, text string) scripthost.Problem {
	return scripthost.Problem{Line: 1, Column: 1, Severity: severity, Message: scripthost.ProblemMessage(text)}
}

// lost says that a run ended without an answer, which another try may give.
func lost(err error) bool {
	return errors.Is(err, scripthost.ErrTimeout) || errors.Is(err, scripthost.ErrPanic)
}

// unavailable marks a build that ended for a reason the page may have no part in, such as a busy server.
func unavailable(err error) error {
	if errors.Is(err, scripthost.ErrUnavailable) {
		return err
	}
	return fmt.Errorf("%w: %w", scripthost.ErrUnavailable, err)
}

// make builds a page. whole says that every check ran, so that the answer may be kept.
func (s *Service) make(ctx context.Context, source string) (b built, whole bool, err error) {
	if s.o.Builder == nil || s.o.Packages == nil {
		return built{}, false, fmt.Errorf("%w: nothing here builds pages", scripthost.ErrUnavailable)
	}
	r, err := s.reactFiles(ctx)
	if err != nil {
		return built{}, false, err
	}
	halves, err := s.o.Builder.BuildPage(ctx, source, nil, r.files)
	if err == nil && halves.Browser == "" {
		r, err = s.withPackages(ctx, halves.Packages)
		if errors.Is(err, errPackages) {
			b.problems = []scripthost.Problem{problem(scripthost.SeverityError, err.Error())}
			return b, false, nil
		}
		if err == nil {
			halves, err = s.o.Builder.BuildPage(ctx, source, halves.Packages, r.files)
		}
	}
	switch {
	case errors.Is(err, runner.ErrPage):
		b.problems = []scripthost.Problem{refused(err)}
		return b, true, nil
	case errors.Is(err, scripthost.ErrTooLarge):
		b.problems = []scripthost.Problem{problem(scripthost.SeverityError, strings.TrimPrefix(err.Error(), "scripthost: "))}
		return b, true, nil
	case err != nil:
		return built{}, false, unavailable(err)
	}
	b.page = Page{Bookings: halves.Bookings, Shared: append([]string{}, halves.Shared...), Browser: r.notice + halves.Browser, Server: halves.Server, SecretFields: secretFields.MatchString(source)}
	var why string
	if b.page.Title, b.page.Description, why = heading(halves.Meta); why != "" {
		b.problems = append(b.problems, problem(scripthost.SeverityError, why))
	}
	meta, fns, err := s.o.Skills.Check(ctx, scripthost.Files{"index.ts": halves.Server})
	if errors.Is(err, scripthost.ErrUnavailable) || ctx.Err() != nil {
		return built{}, false, errors.Join(err, ctx.Err())
	}
	b.page.Functions, b.page.Hosts = fns, meta.Hosts
	b.problems = append(b.problems, serverProblems(fns, err)...)
	b.problems = append(b.problems, bookingProblems(halves.Bookings, fns)...)
	whole = !lost(err)
	if err == nil {
		found, err := s.o.Skills.AnalyzePage(ctx, halves.Server, meta, fns)
		if err != nil {
			return built{}, false, unavailable(err)
		}
		b.problems = append(b.problems, ofPage(found)...)
	}
	if s.o.Types != nil {
		types, err := s.o.Types.CheckPage(ctx, source, Declarations+untyped(halves.Packages))
		if err != nil {
			whole = false
			types = []scripthost.Problem{problem(scripthost.SeverityWarning, "The type check did not run: "+err.Error())}
		}
		b.problems = append(b.problems, types...)
	}
	return b, whole, nil
}

// ofPage shows what was found in the server half, which keeps the lines of the page, in the page.
func ofPage(found []scripthost.Problem) []scripthost.Problem {
	for i := range found {
		found[i].File, found[i].Column = "", 1
	}
	return found
}

func serverProblems(fns []scripthost.FnSpec, err error) []scripthost.Problem {
	if errors.Is(err, scripthost.ErrCompile) {
		return scripthost.ProblemsOf(err)
	}
	if err != nil {
		return []scripthost.Problem{problem(scripthost.SeverityError, "The server functions: "+strings.TrimPrefix(strings.TrimPrefix(err.Error(), "skills: "), "scripthost: "))}
	}
	var out []scripthost.Problem
	for _, f := range fns {
		if why := skills.NotForVisitors(f); why != "" {
			out = append(out, problem(scripthost.SeverityError, f.Name+" "+why))
		}
	}
	return out
}

// bookingProblems checks what the owner's calendar would refuse at a visitor's first call, and that whoever books can cancel.
func bookingProblems(options map[string]json.RawMessage, fns []scripthost.FnSpec) (out []scripthost.Problem) {
	for _, name := range slices.Sorted(maps.Keys(options)) {
		if _, err := bookings.ParseOptions(options[name]); err != nil {
			out = append(out, problem(scripthost.SeverityError, name+": "+err.Error()))
		}
	}
	for _, f := range fns {
		if !slices.Contains(f.Needs, "calendar.book") {
			continue
		}
		var returns struct {
			Properties map[string]json.RawMessage `json:"properties"`
		}
		if json.Unmarshal(f.Returns, &returns) != nil || returns.Properties["link"] == nil {
			out = append(out, problem(scripthost.SeverityError, f.Name+" books a time, so its output needs link: s.optional(s.string()) and the page shows it: it is the visitor's only way to cancel"))
		}
	}
	return out
}

var place = regexp.MustCompile(`^(\d{1,7}):(\d{1,7}): `)

// refused is what the bundler said about a page, at its line.
func refused(err error) scripthost.Problem {
	text := strings.TrimPrefix(err.Error(), runner.ErrPage.Error()+": ")
	p := problem(scripthost.SeverityError, place.ReplaceAllString(text, ""))
	if m := place.FindStringSubmatch(text); m != nil {
		p.Line, _ = strconv.Atoi(m[1])
		p.Column, _ = strconv.Atoi(m[2])
	}
	return p
}

func heading(raw json.RawMessage) (title, description, why string) {
	var meta struct {
		Title       string `json:"title"`
		Description string `json:"description"`
	}
	if json.Unmarshal(raw, &meta) != nil {
		return "", "", "meta.title and meta.description are texts"
	}
	title, description = strings.TrimSpace(meta.Title), strings.TrimSpace(meta.Description)
	switch {
	case title == "" || utf8.RuneCountInString(title) > maxTitle:
		return "", "", fmt.Sprintf("meta.title has 1 to %d characters", maxTitle)
	case utf8.RuneCountInString(description) > maxDescription:
		return "", "", fmt.Sprintf("meta.description has at most %d characters", maxDescription)
	}
	return title, description, ""
}

func (s *Service) reactFiles(ctx context.Context) (*react, error) {
	s.mu.Lock()
	r := s.react
	s.mu.Unlock()
	if r != nil {
		return r, nil
	}
	t, err := s.o.Packages.Tree(ctx, npmget.Pins{"react": React, "react-dom": React})
	if err != nil {
		if errors.Is(err, scripthost.ErrUnavailable) {
			return nil, err
		}
		return nil, fmt.Errorf("%w: React: %w", scripthost.ErrUnavailable, err)
	}
	r = treeOf(t)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.react = r
	return r, nil
}

func treeOf(t npmget.Tree) *react {
	r := &react{files: map[string][]byte{}, notice: notice(t.Licences)}
	for p, b := range t.Files {
		if !unused.MatchString(p) {
			r.files[p] = b
		}
	}
	return r
}

// unused are the parts of React no page is built from; without them a build is asked for with a tenth of the bytes.
var unused = regexp.MustCompile(`^node_modules/(react|react-dom|scheduler)/.*(\.development\.|server|static\.|profiling|test-utils|unstable_mock|\.native\.)`)

// errPackages says what is wrong with the packages a page pins.
var errPackages = errors.New("meta.packages")

// withPackages gives the files of React and of the packages a page pins, resolved together and vetted as those of widgets.
func (s *Service) withPackages(ctx context.Context, packages map[string]string) (*react, error) {
	raw, err := json.Marshal(map[string]any{"dependencies": packages})
	if err != nil {
		return nil, err
	}
	pins, err := npmget.ParsePins(raw)
	if err != nil {
		return nil, fmt.Errorf("%w: %s", errPackages, strings.TrimPrefix(err.Error(), npmget.ErrManifest.Error()+": "))
	}
	for _, name := range []string{"react", "react-dom"} {
		if _, own := pins[name]; own {
			return nil, fmt.Errorf("%w: %s comes with every page", errPackages, name)
		}
		pins[name] = React
	}
	t, err := s.o.Packages.Tree(ctx, pins)
	switch {
	case err == nil:
		return treeOf(t), nil
	case errors.Is(err, scripthost.ErrUnavailable) || ctx.Err() != nil:
		return nil, unavailable(err)
	}
	return nil, fmt.Errorf("%w: %s", errPackages, strings.TrimPrefix(strings.TrimPrefix(err.Error(), "npmget: "), "refused: "))
}

// untyped declares the packages of a page as modules of any type, as in widgets: their own types are not read.
func untyped(packages map[string]string) string {
	var b strings.Builder
	for _, name := range slices.Sorted(maps.Keys(packages)) {
		fmt.Fprintf(&b, "declare module %q;\n", name)
	}
	return b.String()
}

// notice is the comment a page's script starts with: the licences of the packages in it ask for their text in every copy.
func notice(licences map[string]string) string {
	by := map[string][]string{}
	for name, text := range licences {
		text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "*/", "* /")
		by[text] = append(by[text], name)
	}
	var parts []string
	for text, names := range by {
		slices.Sort(names)
		parts = append(parts, strings.Join(names, ", ")+"\n\n"+text)
	}
	slices.Sort(parts)
	return "/*!\n" + strings.Join(parts, "\n\n") + "\n*/\n"
}
