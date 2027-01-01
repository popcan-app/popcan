package examples

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"
)

const (
	KindWidget  = "widget"
	KindPage    = "page"
	KindSkill   = "skill"
	KindService = "service"

	Readme   = "README.md"
	Entry    = "index.tsx"
	Code     = "index.ts"
	Test     = "test.ts"
	Fixture  = "fixture.json"
	MetaFile = "meta.json"

	MaxResults = 20
	maxQuery   = 200
)

var Kinds = []string{KindWidget, KindPage, KindSkill, KindService}

//go:embed all:catalogue all:docs
var embedded embed.FS

var validID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,47}$`)

type Meta struct {
	Title   string   `json:"title"`
	Summary string   `json:"summary"`
	Tags    []string `json:"tags"`
}

// Example is a widget module in the house style with what it shows drawn from fixture.json, or a skill or a service.
type Example struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	Meta
	Files map[string]string `json:"files"`
}

// Summary is an example as a search lists it.
type Summary struct {
	ID      string   `json:"id"`
	Kind    string   `json:"kind"`
	Title   string   `json:"title"`
	Summary string   `json:"summary"`
	Tags    []string `json:"tags"`
}

func (e Example) Short() Summary {
	return Summary{ID: e.ID, Kind: e.Kind, Title: e.Title, Summary: e.Summary, Tags: e.Tags}
}

// Module is the files an agent copies: everything but the catalogue's own.
func (e Example) Module() map[string]string {
	out := maps.Clone(e.Files)
	delete(out, Readme)
	delete(out, MetaFile)
	return out
}

var (
	once    sync.Once
	all     []Example
	docs    map[string]string
	loadErr error
)

func load() {
	once.Do(func() {
		all, loadErr = read(embedded)
		if loadErr == nil {
			docs, loadErr = readDocs(embedded, all)
		}
	})
}

func read(fsys fs.FS) ([]Example, error) {
	var out []Example
	seen := map[string]bool{}
	for _, kind := range Kinds {
		dirs, err := fs.ReadDir(fsys, "catalogue/"+kind)
		if err != nil {
			return nil, err
		}
		for _, d := range dirs {
			if !d.IsDir() {
				return nil, fmt.Errorf("examples: %s/%s is not a folder", kind, d.Name())
			}
			id := d.Name()
			if !validID.MatchString(id) || seen[id] {
				return nil, fmt.Errorf("examples: bad or repeated id %q", id)
			}
			seen[id] = true
			e, err := readOne(fsys, kind, id)
			if err != nil {
				return nil, err
			}
			out = append(out, e)
		}
	}
	return out, nil
}

func readOne(fsys fs.FS, kind, id string) (Example, error) {
	root := "catalogue/" + kind + "/" + id
	e := Example{ID: id, Kind: kind, Files: map[string]string{}}
	err := fs.WalkDir(fsys, root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		e.Files[strings.TrimSuffix(strings.TrimPrefix(p, root+"/"), ".txt")] = string(b)
		return nil
	})
	if err != nil {
		return Example{}, err
	}
	needs := []string{Readme, MetaFile, Entry, Test, Fixture}
	if kind == KindSkill || kind == KindService {
		needs = []string{Readme, MetaFile, Code}
	}
	for _, need := range needs {
		if _, ok := e.Files[need]; !ok {
			return Example{}, fmt.Errorf("examples: %s has no %s", id, need)
		}
	}
	if err := json.Unmarshal([]byte(e.Files[MetaFile]), &e.Meta); err != nil {
		return Example{}, fmt.Errorf("examples: %s: %w", id, err)
	}
	if e.Title == "" || e.Summary == "" || len(e.Tags) == 0 {
		return Example{}, fmt.Errorf("examples: %s needs a title, a summary and tags", id)
	}
	if raw, ok := e.Files[Fixture]; ok {
		var fixture map[string]json.RawMessage
		if err := json.Unmarshal([]byte(raw), &fixture); err != nil {
			return Example{}, fmt.Errorf("examples: %s: fixture: %w", id, err)
		}
	}
	return e, nil
}

// codeOf is a line of a guide that stands for files of an example: {{loyalty-card: db.ts sync.ts}}.
var codeOf = regexp.MustCompile(`(?m)^\{\{([a-z0-9-]+): (.+)\}\}$`)

func withCode(doc string, from []Example) (string, error) {
	var err error
	out := codeOf.ReplaceAllStringFunc(doc, func(line string) string {
		m := codeOf.FindStringSubmatch(line)
		i := slices.IndexFunc(from, func(e Example) bool { return e.ID == m[1] })
		var b strings.Builder
		for p := range strings.FieldsSeq(m[2]) {
			if i < 0 || from[i].Files[p] == "" {
				err = fmt.Errorf("examples: no file %s in %s", p, m[1])
				return ""
			}
			_, _ = fmt.Fprintf(&b, "\n`%s`\n```ts\n%s\n```\n", p, strings.TrimRight(from[i].Files[p], "\n"))
		}
		return strings.Trim(b.String(), "\n")
	})
	return out, err
}

func readDocs(fsys fs.FS, from []Example) (map[string]string, error) {
	entries, err := fs.ReadDir(fsys, "docs")
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, d := range entries {
		name := d.Name()
		if path.Ext(name) != ".md" {
			continue
		}
		b, err := fs.ReadFile(fsys, "docs/"+name)
		if err != nil {
			return nil, err
		}
		if out[strings.TrimSuffix(name, ".md")], err = withCode(string(b), from); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// ErrNotFound is an example or a topic the catalogue does not have.
var ErrNotFound = errors.New("examples: not found")

// All lists every example, by kind and id.
func All() ([]Example, error) {
	load()
	return slices.Clone(all), loadErr
}

func Get(id string) (Example, error) {
	load()
	if loadErr != nil {
		return Example{}, loadErr
	}
	for _, e := range all {
		if e.ID == id {
			e.Files = maps.Clone(e.Files)
			return e, nil
		}
	}
	return Example{}, ErrNotFound
}

// Search finds examples by words of their id, title, summary, tags and code, the best first and none that
// fits far worse. Without words it lists all of the kind.
func Search(query, kind string, limit int) ([]Summary, error) {
	load()
	if loadErr != nil {
		return nil, loadErr
	}
	if limit <= 0 || limit > MaxResults {
		limit = MaxResults
	}
	words := terms(truncate(query, maxQuery))
	type hit struct {
		e     Example
		score int
	}
	var hits []hit
	for _, e := range all {
		if kind != "" && e.Kind != kind {
			continue
		}
		if n := score(e, words); n > 0 || len(words) == 0 {
			hits = append(hits, hit{e, n})
		}
	}
	slices.SortStableFunc(hits, func(a, b hit) int { return b.score - a.score })
	hits = slices.DeleteFunc(hits, func(h hit) bool { return h.score*4 < hits[0].score })
	out := make([]Summary, 0, min(len(hits), limit))
	for _, h := range hits[:min(len(hits), limit)] {
		out = append(out, h.e.Short())
	}
	return out, nil
}

// terms are the words of a text in small letters, without the s of a plural.
func terms(text string) []string {
	out := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	for i, w := range out {
		if len(w) > 3 && !strings.HasSuffix(w, "ss") {
			out[i] = strings.TrimSuffix(w, "s")
		}
	}
	return out
}

// holds says whether one of the words is w or, for a w of at least four letters, begins with it.
func holds(in []string, w string) bool {
	return slices.ContainsFunc(in, func(have string) bool { return have == w || len(w) > 3 && strings.HasPrefix(have, w) })
}

func score(e Example, words []string) int {
	var code []string
	for p, src := range e.Files {
		if ext := path.Ext(p); (ext == ".ts" || ext == ".tsx") && !strings.HasSuffix(p, Test) {
			code = append(code, terms(src)...)
		}
	}
	tags, title, summary := terms(strings.Join(e.Tags, " ")), terms(e.ID+" "+e.Title), terms(e.Summary)
	n := 0
	for _, w := range words {
		if slices.Contains(tags, w) {
			n += 4
		}
		if holds(title, w) {
			n += 3
		}
		if len(w) < 3 {
			continue
		}
		if holds(summary, w) {
			n += 2
		}
		if holds(code, w) {
			n++
		}
	}
	return n
}

// Topics are the names of the guides Doc answers.
func Topics() ([]string, error) {
	load()
	return slices.Sorted(maps.Keys(docs)), loadErr
}

// Doc is the guide of a topic. A topic that is not one answers with the guide whose name and headings have most of its
// words, and says so.
func Doc(topic string) (string, error) {
	load()
	if loadErr != nil {
		return "", loadErr
	}
	if d, ok := docs[topic]; ok {
		return d, nil
	}
	words := terms(truncate(topic, maxQuery))
	best, most := "", 0
	for _, name := range slices.Sorted(maps.Keys(docs)) {
		var heads []string
		for line := range strings.SplitSeq(docs[name], "\n") {
			if strings.HasPrefix(line, "#") {
				heads = append(heads, terms(line)...)
			}
		}
		n := 0
		for _, w := range words {
			if len(w) < 3 {
				continue
			}
			if slices.Contains(terms(name), w) {
				n += 2
			}
			if holds(heads, w) {
				n += 3
			}
		}
		if n > most {
			best, most = name, n
		}
	}
	if best == "" {
		return "", ErrNotFound
	}
	return "The guide that fits best is " + best + " (all: " + strings.Join(slices.Sorted(maps.Keys(docs)), ", ") + ", skills).\n\n" + docs[best], nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
