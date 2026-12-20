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
)

const (
	KindWidget = "widget"
	KindPage   = "page"

	Readme   = "README.md"
	Entry    = "index.tsx"
	Test     = "test.ts"
	Fixture  = "fixture.json"
	MetaFile = "meta.json"

	MaxResults = 20
	maxQuery   = 200
)

var Kinds = []string{KindWidget, KindPage}

//go:embed all:catalogue all:docs
var embedded embed.FS

var validID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,47}$`)

type Meta struct {
	Title   string   `json:"title"`
	Summary string   `json:"summary"`
	Tags    []string `json:"tags"`
}

// Example is a widget module in the house style with what it shows drawn from fixture.json.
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

// Module is the files an agent copies into widgets/<slug>/: everything but the catalogue's own.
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
			docs, loadErr = readDocs(embedded)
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
		e.Files[strings.TrimPrefix(p, root+"/")] = string(b)
		return nil
	})
	if err != nil {
		return Example{}, err
	}
	for _, need := range []string{Readme, Entry, Test, Fixture, MetaFile} {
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
	var fixture map[string]json.RawMessage
	if err := json.Unmarshal([]byte(e.Files[Fixture]), &fixture); err != nil {
		return Example{}, fmt.Errorf("examples: %s: fixture: %w", id, err)
	}
	return e, nil
}

func readDocs(fsys fs.FS) (map[string]string, error) {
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
		out[strings.TrimSuffix(name, ".md")] = string(b)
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

// Search finds examples by words of their id, title, summary, tags and code, the best first. Without words it lists
// all of the kind.
func Search(query, kind string, limit int) ([]Summary, error) {
	load()
	if loadErr != nil {
		return nil, loadErr
	}
	if limit <= 0 || limit > MaxResults {
		limit = MaxResults
	}
	words := strings.Fields(strings.ToLower(truncate(query, maxQuery)))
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
	out := make([]Summary, 0, min(len(hits), limit))
	for _, h := range hits[:min(len(hits), limit)] {
		out = append(out, h.e.Short())
	}
	return out, nil
}

func score(e Example, words []string) int {
	title, summary, code := strings.ToLower(e.ID+" "+e.Title), strings.ToLower(e.Summary), strings.ToLower(e.Files[Entry])
	n := 0
	for _, w := range words {
		w = strings.Trim(w, ".,;:!?\"'()")
		if w == "" {
			continue
		}
		if slices.Contains(e.Tags, w) {
			n += 4
		}
		if strings.Contains(title, w) {
			n += 3
		}
		if strings.Contains(summary, w) {
			n += 2
		}
		if strings.Contains(code, w) {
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

func Doc(topic string) (string, error) {
	load()
	if loadErr != nil {
		return "", loadErr
	}
	d, ok := docs[topic]
	if !ok {
		return "", ErrNotFound
	}
	return d, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
