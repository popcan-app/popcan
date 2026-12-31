package packfile

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

const (
	maxLabel = 63
	shared   = "/DATA/"
)

// AgreedFolders are the places inside shared folders that all packs of Community use for the same things.
var AgreedFolders = []string{"Media/Films", "Media/Series", "Media/Music", "Media/Audiobooks", "Media/Podcasts", "Media/Downloads"}

// inOrder is a group of YAML that remembers the order of its names.
type inOrder[T any] struct {
	names []string
	by    map[string]T
}

func (o *inOrder[T]) UnmarshalYAML(n *yaml.Node) error {
	if err := n.Decode(&o.by); err != nil {
		return err
	}
	if n.Kind == yaml.MappingNode {
		for i := 0; i < len(n.Content); i += 2 {
			if _, ok := o.by[n.Content[i].Value]; ok && !slices.Contains(o.names, n.Content[i].Value) {
				o.names = append(o.names, n.Content[i].Value)
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(o.by)) {
		if !slices.Contains(o.names, name) {
			o.names = append(o.names, name)
		}
	}
	return nil
}

type part struct {
	Name    string   `yaml:"name"`
	Text    string   `yaml:"text"`
	Default bool     `yaml:"default"`
	Needs   []string `yaml:"needs"`
}

type stackService struct {
	Image    string   `yaml:"image"`
	Profiles []string `yaml:"profiles"`
}

type page struct {
	Title string `yaml:"title"`
}

// stack is what the texts and the rules of packs need of a compose file. What it means is for the reader of compose files.
type stack struct {
	Name     string                `yaml:"name"`
	Services inOrder[stackService] `yaml:"services"`
	Popcan   struct {
		Parts inOrder[part] `yaml:"parts"`
		Web   struct {
			Service string `yaml:"service"`
			Title   string `yaml:"title"`
		} `yaml:"web"`
		Pages   inOrder[page] `yaml:"pages"`
		First   string        `yaml:"first"`
		Folders []string      `yaml:"folders"`
	} `yaml:"x-popcan"`

	readable bool
}

func stackOf(text []byte) (s stack) {
	defer func() {
		if recover() != nil {
			s = stack{}
		}
	}()
	s.readable = yaml.Unmarshal(text, &s) == nil
	return s
}

// of are the parts a service belongs to. A service of none is always there.
func (s stack) of(service string) []string { return s.Services.by[service].Profiles }

// runsIn is the service of a program, or nothing.
func (s stack) runsIn(m MadeBy) string {
	name := m.Service
	if name == "" {
		name = strings.ToLower(m.Name)
	}
	if _, ok := s.Services.by[name]; ok {
		return name
	}
	return ""
}

// stacked are the rules of Community for pack.yaml and compose.yaml beside each other.
func (p *pack) stacked() {
	s := p.stack
	if p.h.Server == nil || !s.readable || len(s.Services.names) == 0 {
		return
	}
	text := p.files[ComposeFile]
	for _, name := range s.Services.names {
		for _, id := range s.of(name) {
			if _, ok := s.Popcan.Parts.by[id]; !ok {
				p.at(ComposeFile, lineWith(text, "profiles"), "unknown-part", "%s belongs to the part %s, which x-popcan.parts does not have. Nobody could switch it on.", shown(name), shown(id))
			}
		}
	}
	for i, m := range p.h.Server.MadeBy {
		if m.Service != "" && s.runsIn(m) == "" {
			at := "server.made_by[" + strconv.Itoa(i) + "].service"
			p.refuse(p.line(at), "unknown-service", "%s names %s, which compose.yaml does not have.", at, shown(m.Service))
		}
	}
	p.downloads(s)
	for _, name := range s.Popcan.Pages.names {
		if label := p.h.ID + "-" + name; len(label) > maxLabel {
			p.at(ComposeFile, lineWith(text, name+":"), "page-name", "The page %s would have the address %s with %d letters, and %d fit. Give the service a shorter name.", shown(name), shown(label), len(label), maxLabel)
		}
	}
	for _, at := range s.Popcan.Folders {
		if in, ok := strings.CutPrefix(at, shared); !ok || !slices.Contains(AgreedFolders, in) {
			p.at(ComposeFile, lineWith(text, at), "folder", "%s is not one of the folders packs agreed on: %s.", shown(at), shared+strings.Join(AgreedFolders, ", "+shared))
		}
	}
}

func (p *pack) downloads(s stack) {
	has := p.h.Server.Download
	if len(has) == 0 {
		return
	}
	for _, name := range slices.Sorted(maps.Keys(has)) {
		if _, ok := s.Services.by[name]; !ok {
			p.refuse(p.line("server.download."+name), "download", "server.download names %s, which compose.yaml does not have.", shown(name))
		}
	}
	first := map[string]string{}
	for _, name := range s.Services.names {
		image := s.Services.by[name].Image
		size, ok := has[name]
		before, again := first[image]
		switch at := p.line("server.download." + name); {
		case !ok:
			p.refuse(p.line("server.download"), "download", "server.download has no line for %s.", shown(name))
		case again && size != 0:
			p.refuse(at, "download", "%s has the image of %s, which is fetched once. Write 0.", shown(name), shown(before))
		case !again && size == 0:
			p.refuse(at, "download", "The image of %s is fetched, so 0 cannot be right.", shown(name))
		}
		if !again {
			first[image] = name
		}
	}
}
