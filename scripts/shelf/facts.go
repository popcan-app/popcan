package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"log"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/storepics"
)

const readFile = "scripts/shelf/read.json"

// read is what a person read about an app, in place of what the list says. An empty text takes that away.
type readFacts struct {
	Maker       *string  `json:"maker"`
	Site        *string  `json:"site"`
	Code        *string  `json:"code"`
	Docs        *string  `json:"docs"`
	Support     *string  `json:"support"`
	Licence     string   `json:"licence"`
	LicenceAt   string   `json:"licenceAt"`
	LicenceRead string   `json:"licenceRead"`
	Pictures    []string `json:"pictures"`
}

type words struct{ yaml.Node }

// says is the text itself, or the English one of a text in several languages.
func (w *words) says() string {
	said := w.Value
	if w.Kind != yaml.ScalarNode {
		of := map[string]string{}
		if w.Decode(&of) != nil {
			return ""
		}
		said = cmp.Or(of["en_US"], of["en_us"], of["en_GB"])
	}
	if said == "self" {
		return ""
	}
	return strings.Join(strings.Fields(said), " ")
}

type entry struct {
	About struct {
		Developer words    `yaml:"developer"`
		Author    words    `yaml:"author"`
		Website   words    `yaml:"website"`
		Repo      words    `yaml:"repo"`
		Docs      words    `yaml:"docs"`
		Support   words    `yaml:"support"`
		Shots     []string `yaml:"screenshot_link"`
	} `yaml:"x-casaos"`
}

func (w *words) UnmarshalYAML(n *yaml.Node) error {
	w.Node = *n
	return nil
}

var inList = regexp.MustCompile(`CasaOS-AppStore(?:@[^/]+|/[^/]+)?/Apps/(.+)$`)

type shots map[string]shelf.Picture

// keep takes a picture this server could show and leaves out any other.
func (s shots) keep(from string, b []byte) {
	if _, err := storepics.Render(b, storepics.Large); err != nil {
		return
	}
	c, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return
	}
	s[from] = shelf.Picture{From: from, Width: c.Width, Height: c.Height, Sum: shelf.Sum(string(b))}
}

// of are the pictures the file names, or those beside it when it names none that is there.
func (s shots) of(e entry, folder string) []shelf.Picture {
	out := []shelf.Picture{}
	add := func(at string) {
		p, ok := s[at]
		if ok && len(out) < shelf.MaxPictures && !slices.ContainsFunc(out, func(o shelf.Picture) bool { return o.Sum == p.Sum }) {
			out = append(out, p)
		}
	}
	for _, link := range e.About.Shots {
		found := inList.FindStringSubmatch(link)
		if found == nil {
			continue
		}
		at, err := url.PathUnescape(found[1])
		if err == nil {
			add(at)
		}
	}
	if len(out) > 0 {
		return out
	}
	beside := []string{}
	for at := range s {
		if path.Dir(at) == folder && strings.HasPrefix(strings.ToLower(path.Base(at)), "screenshot") {
			beside = append(beside, at)
		}
	}
	slices.Sort(beside)
	for _, at := range beside {
		add(at)
	}
	return out
}

// facts joins what the files of the list say with what a person read, and leaves out what cannot stand on a page.
func facts(ctx context.Context, to string, names []string, folders map[string]string, of map[string][]byte, pics shots) error {
	b, err := os.ReadFile(readFile)
	if err != nil {
		return err
	}
	hand := map[string]readFacts{}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(&hand); err != nil {
		return fmt.Errorf("%s: %w", readFile, err)
	}
	for name := range hand {
		if !slices.Contains(names, name) {
			return fmt.Errorf("%s: %s is no app of the shop", readFile, name)
		}
	}
	all, has := map[string]shelf.Facts{}, map[string]int{}
	for _, name := range names {
		e := entry{}
		if file := of[path.Join(folders[name], "docker-compose.yml")]; file != nil {
			if err := yaml.Unmarshal(file, &e); err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
		}
		h := hand[name]
		text := func(read *string, listed words, fits func(string) bool) string {
			if read != nil {
				return *read
			}
			if s := listed.says(); fits(s) {
				return s
			}
			return ""
		}
		f := shelf.Facts{
			Maker: text(h.Maker, e.About.Developer, shelf.PlainName), Packager: text(nil, e.About.Author, shelf.PlainName),
			Site: text(h.Site, e.About.Website, shelf.PlainLink), Code: text(h.Code, e.About.Repo, shelf.PlainLink),
			Docs: text(h.Docs, e.About.Docs, shelf.PlainLink), Support: text(h.Support, e.About.Support, shelf.PlainLink),
			Licence: h.Licence, LicenceAt: h.LicenceAt, LicenceRead: h.LicenceRead,
		}
		if folders[name] != "" {
			f.Pictures = pics.of(e, folders[name])
		}
		if len(h.Pictures) > 0 {
			own := shots{}
			f.Pictures = nil
			for _, at := range h.Pictures {
				b, err := fetch(ctx, at)
				if err != nil {
					return err
				}
				own.keep(at, b)
				p, ok := own[at]
				if !ok {
					return fmt.Errorf("%s: %w", at, errPicture)
				}
				f.Pictures = append(f.Pictures, p)
			}
		}
		for what, known := range map[string]bool{
			"maker": f.Maker != "", "packager": f.Packager != "", "site": f.Site != "", "code": f.Code != "", "docs": f.Docs != "",
			"support": f.Support != "", "licence": f.Licence != "", "pictures": len(f.Pictures) > 0,
		} {
			if known {
				has[what]++
			}
		}
		all[name] = f
	}
	log.Printf("of %d apps: %v", len(names), has)
	return write(filepath.Join(to, shelf.FactsFile), all)
}

func fetch(ctx context.Context, address string) ([]byte, error) {
	r, err := ask(ctx, address)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return io.ReadAll(io.LimitReader(r, maxFile))
}

func write(to string, v any) error {
	b := bytes.Buffer{}
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	e.SetIndent("", "  ")
	return errors.Join(e.Encode(v), os.WriteFile(to, b.Bytes(), 0o644)) //nolint:gosec // a file of the repository
}
