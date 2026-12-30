package local

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/popcan-app/popcan/internal/release"
)

// MaxList is the longest list that is read.
const MaxList = 4 << 20

const (
	maxModels    = 1000
	maxLanguages = 500
	maxFiles     = 100
	maxFileBytes = 4 << 30
	maxSmall     = 1 << 20
	maxWord      = 300
	maxCodes     = 32
	maxCode      = 40
)

// Image is the program of this release (internal/release), with the list that is embedded here. The build argument VOICE_IMAGE names
// another one, such as localhost/voice.
var Image string

func init() {
	if Image == "" {
		Image = release.Tested.Voice
	}
}

// imageBytes is about what the program of this release downloads; the engine says it exactly once the download runs.
const imageBytes = 45 << 20

//go:embed languages.json
var shipped []byte

var shippedList = sync.OnceValues(func() (*List, error) { return ParseList(shipped) })

// Shipped is the version of the program this release was tried with, and its image.
func Shipped() (version, image string) {
	l, err := shippedList()
	if err != nil {
		return "", Image
	}
	return l.Version, Image
}

type packed struct {
	Encoding string `json:"encoding"`
	Bytes    int64  `json:"bytes"`
	SHA256   string `json:"sha256"`
}

type file struct {
	File   string   `json:"file"`
	Bytes  int64    `json:"bytes"`
	SHA256 string   `json:"sha256"`
	URLs   []string `json:"urls"`
	Packed *packed  `json:"packed"`
}

// arrives is what has to be downloaded for it.
func (f file) arrives() (int64, string) {
	if f.Packed != nil {
		return f.Packed.Bytes, f.Packed.SHA256
	}
	return f.Bytes, f.SHA256
}

type model struct {
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Licence string `json:"licence"`
	Author  string `json:"author"`
	Link    string `json:"link"`
	Terms   string `json:"terms"`
	Files   []file `json:"files"`
}

type listVoice struct {
	ID     string          `json:"id"`
	Name   string          `json:"name"`
	Region string          `json:"region"`
	Model  string          `json:"model"`
	Card   json.RawMessage `json:"card"`
	Sample struct {
		File   string `json:"file"`
		Bytes  int64  `json:"bytes"`
		SHA256 string `json:"sha256"`
	} `json:"sample"`
}

type listLanguage struct {
	Code       string `json:"code"`
	Name       string `json:"name"`
	Native     string `json:"native"`
	Understood *struct {
		Models []string `json:"models"`
		Codes  []string `json:"codes"`
	} `json:"understood"`
	Voices []listVoice `json:"voices"`
}

func (l *listLanguage) hears() bool { return l.Understood != nil }

func (l *listLanguage) voice(id string) *listVoice {
	i := slices.IndexFunc(l.Voices, func(v listVoice) bool { return v.ID == id })
	if i < 0 {
		return nil
	}
	return &l.Voices[i]
}

type listTerms struct {
	Title  string `json:"title"`
	URL    string `json:"url"`
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"`
}

// List names every language, voice and model of one version of the program, and where their files are.
type List struct {
	Format    int                  `json:"format"`
	Version   string               `json:"version"`
	Samples   string               `json:"samples"`
	Always    []string             `json:"always"`
	Terms     map[string]listTerms `json:"terms"`
	Models    []model              `json:"models"`
	Languages []listLanguage       `json:"languages"`

	models    map[string]*model
	languages map[string]*listLanguage
	raw       []byte
}

var (
	listName    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,79}$`)
	listPath    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}(/[A-Za-z0-9][A-Za-z0-9._-]{0,99})?$`)
	listSum     = regexp.MustCompile(`^[0-9a-f]{64}$`)
	listCode    = regexp.MustCompile(`^[a-z]{2,3}$`)
	listVersion = regexp.MustCompile(`^[0-9]{1,6}\.[0-9]{1,6}\.[0-9]{1,6}$`)
	listRegion  = regexp.MustCompile(`^([A-Z]{2})?$`)
)

func webAddress(s string) bool {
	u, err := url.Parse(s)
	return err == nil && len(s) <= 2000 && u.Scheme == "https" && u.Host != "" && u.User == nil
}

func pageAddress(s string) bool { return webAddress(strings.Replace(s, "http://", "https://", 1)) }

func words(all ...string) bool {
	return !slices.ContainsFunc(all, func(s string) bool { return s == "" || len(s) > maxWord })
}

// ParseList reads languages.json and refuses one with a file that would leave its folder or come from no https address.
func ParseList(b []byte) (*List, error) {
	var l List
	if len(b) > MaxList || json.Unmarshal(b, &l) != nil || l.Format != 1 || !listVersion.MatchString(l.Version) || !webAddress(l.Samples) ||
		len(l.Models) > maxModels || len(l.Languages) == 0 || len(l.Languages) > maxLanguages {
		return nil, ErrInvalid
	}
	l.models, l.languages = map[string]*model{}, map[string]*listLanguage{}
	for id, t := range l.Terms {
		if !listName.MatchString(id) || !words(t.Title) || !webAddress(t.URL) || !small(t.Bytes, t.SHA256) {
			return nil, ErrInvalid
		}
	}
	paths := map[string]bool{}
	for i := range l.Models {
		m := &l.Models[i]
		if l.models[m.Name] != nil || !l.model(m) {
			return nil, ErrInvalid
		}
		for _, f := range m.Files {
			if paths[f.File] || !f.good() {
				return nil, ErrInvalid
			}
			paths[f.File] = true
		}
		l.models[m.Name] = m
	}
	ids := map[string]bool{}
	for i := range l.Languages {
		g := &l.Languages[i]
		if l.languages[g.Code] != nil || !l.language(g, ids) {
			return nil, ErrInvalid
		}
		l.languages[g.Code] = g
	}
	if slices.ContainsFunc(l.Always, func(n string) bool { return l.models[n] == nil }) {
		return nil, ErrInvalid
	}
	l.raw = bytes.Clone(b)
	return &l, nil
}

func small(n int64, sum string) bool { return n > 0 && n <= maxSmall && listSum.MatchString(sum) }

func (l *List) model(m *model) bool {
	_, known := l.Terms[m.Terms]
	return listName.MatchString(m.Name) && words(m.Licence, m.Author) && pageAddress(m.Link) && (m.Terms == "" || known) &&
		len(m.Files) > 0 && len(m.Files) <= maxFiles
}

func (f file) good() bool {
	size := func(n int64, sum string) bool { return n > 0 && n <= maxFileBytes && listSum.MatchString(sum) }
	return listPath.MatchString(f.File) && !strings.HasSuffix(f.File, cardEnd) && size(f.Bytes, f.SHA256) && len(f.URLs) > 0 &&
		!slices.ContainsFunc(f.URLs, func(u string) bool { return !webAddress(u) }) &&
		(f.Packed == nil || f.Packed.Encoding == "gzip" && size(f.Packed.Bytes, f.Packed.SHA256))
}

func (l *List) language(g *listLanguage, ids map[string]bool) bool {
	if !listCode.MatchString(g.Code) || !words(g.Name, g.Native) || g.Understood == nil && len(g.Voices) == 0 {
		return false
	}
	if g.Understood != nil && (len(g.Understood.Models) == 0 || slices.ContainsFunc(g.Understood.Models, func(n string) bool { return l.models[n] == nil })) {
		return false
	}
	if g.Understood != nil && (len(g.Understood.Codes) > maxCodes || slices.ContainsFunc(g.Understood.Codes, func(c string) bool { return len(c) > maxCode || !words(c) })) {
		return false
	}
	for _, v := range g.Voices {
		if ids[v.ID] || !listName.MatchString(v.ID) || !words(v.Name) || !listRegion.MatchString(v.Region) || l.models[v.Model] == nil ||
			!json.Valid(v.Card) || !listName.MatchString(v.Sample.File) || !small(v.Sample.Bytes, v.Sample.SHA256) {
			return false
		}
		ids[v.ID] = true
	}
	return true
}

func (l *List) findVoice(id string) (*listLanguage, *listVoice) {
	for i := range l.Languages {
		if v := l.Languages[i].voice(id); v != nil {
			return &l.Languages[i], v
		}
	}
	return nil, nil
}

// other has names of a language that browsers and models use beside the one of the list.
var other = map[string]string{"nb": "no", "nn": "no", "iw": "he", "in": "id", "zh-yue": "yue", "zh-hk": "yue"}

// Code is the language of a tag such as pt-BR, without its region.
func Code(tag string) string {
	tag = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(tag), "_", "-"))
	if c, ok := other[tag]; ok {
		return c
	}
	base, _, _ := strings.Cut(tag, "-")
	if c, ok := other[base]; ok {
		return c
	}
	return base
}

// hearing picks the models that understand codes: one that is taken already or here comes before the best one, because
// languages share them.
func (l *List) hearing(codes []string, here func(string) bool) []string {
	var out []string
	pick := func(only bool) {
		for _, c := range codes {
			g := l.languages[c]
			if g == nil || !g.hears() || slices.ContainsFunc(g.Understood.Models, func(n string) bool { return slices.Contains(out, n) }) {
				continue
			}
			if only && len(g.Understood.Models) > 1 {
				continue
			}
			best := g.Understood.Models[0]
			if i := slices.IndexFunc(g.Understood.Models, here); i >= 0 {
				best = g.Understood.Models[i]
			}
			out = append(out, best)
		}
	}
	pick(true)
	pick(false)
	if len(out) > 0 {
		out = append(out, l.Always...)
	}
	return out
}
