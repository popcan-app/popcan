package packfile

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"

	"github.com/popcan-app/popcan/internal/serverapps/compose"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

const maxParts = 8

func (p *pack) server() {
	if t, ok := p.files[TestFile]; ok {
		var is map[string]json.RawMessage
		if json.Unmarshal(t, &is) != nil || is == nil {
			p.at(TestFile, 0, "bad-test", "This is not a JSON object. Look at test.json of another pack.")
		}
	}
	text, ok := p.files[ComposeFile]
	if !ok {
		return
	}
	setup, set := p.files[SetupFile]
	p.problems = append(p.problems, plainYAML(ComposeFile, text)...)
	p.problems = append(p.problems, plainYAML(SetupFile, setup)...)
	// Read as a whole, a file also has the fields it takes over with <<.
	var top map[string]yaml.Node
	if yaml.Unmarshal(text, &top) == nil {
		for _, name := range slices.Sorted(maps.Keys(top)) {
			switch name {
			case Block:
				p.at(ComposeFile, p.stack.line(name), "not-here", "Popcan writes this block itself when it installs the pack. Its texts stand in pack.yaml, its steps in setup.yaml.")
			case otherBlock:
				p.at(ComposeFile, p.stack.line(name), "not-here", "Take this block out. The name of the app stands in pack.yaml, and what to do first in steps there.")
			case popcanBlock:
				var in map[string]yaml.Node
				of := top[name]
				_ = of.Decode(&in)
				for _, field := range []string{"signin", "settings"} {
					if _, ok := in[field]; ok {
						p.at(ComposeFile, p.stack.line(name, field), "not-here", "Move %s to setup.yaml. This file says what runs, and that one what Popcan does in it.", field)
					}
				}
			}
		}
	}
	if set && !p.wrong(SetupFile) && yamlRoot(setup) == nil {
		p.at(SetupFile, 1, "not-yaml", "This is not a group of fields. It has signin, settings or both.")
	}
	if p.wrong(ComposeFile) || p.wrong(SetupFile) {
		return
	}
	joined := together(p.h.Name, text, setup, set)
	if yamlRoot(text) != nil && !whole(p.h.Name, text, setup, set) {
		p.at(ComposeFile, 1, "not-alone", "Popcan adds the name of the pack and setup.yaml below this file, and then it reads as something else. Begin every field at the start of its line, and end no text with |+ or >+.")
		return
	}
	last := p.stack.Popcan.Parts.names
	for _, on := range [][]string{nil, last} {
		if refused := p.reads(joined, on); refused {
			return
		}
		if len(last) == 0 {
			break
		}
	}
	if err := p.stack.err; err != nil {
		p.at(ComposeFile, lineOf(err), "compose", "Popcan cannot tell parts, pages and images from this file. Write true and false without quotes, a list as a list, and each name once.")
		return
	}
	p.images()
}

func (p *pack) wrong(file string) bool {
	return slices.ContainsFunc(p.problems, func(x Problem) bool { return x.File == file })
}

// reads holds the installed file against the reader of compose files, with these parts switched on.
func (p *pack) reads(text []byte, on []string) (refused bool) {
	for _, l := range planned(p.h.ID, p.files, text, p.stack, on) {
		refused = true
		detail := string(l.Code)
		if l.Detail != "" {
			detail += ", " + shown(l.Detail)
		}
		at, line := Place(p.files, ComposeAt(p.h.ID), l.Line)
		p.at(at, line, "compose", "Popcan does not run an app with this line: %s.", detail)
	}
	return refused
}

// OwnFiles are the files beside the compose file of a pack, as the reader takes them.
func OwnFiles(files map[string][]byte) map[string]compose.Own {
	own := map[string]compose.Own{}
	for at, b := range below(files, FilesFolder) {
		own[at] = OwnFile(b)
	}
	return own
}

// OwnFile is a program when it begins as a script does: a pack has no other mark for that.
func OwnFile(b []byte) compose.Own {
	sum := sha256.Sum256(b)
	o := compose.Own{Sum: hex.EncodeToString(sum[:]), Size: int64(len(b)), Run: bytes.HasPrefix(b, []byte("#!")), Binary: !utf8.Valid(b) || bytes.IndexByte(b, 0) >= 0}
	if !o.Binary && len(b) <= spec.MaxFill {
		o.Text = string(b)
	}
	return o
}

// planned are the lines the reader refuses.
func planned(app string, files map[string][]byte, text []byte, s stack, on []string) []spec.Line {
	in := compose.Files{Compose: text, Own: OwnFiles(files)}
	if names := s.Popcan.Parts.names; len(names) > 0 {
		in.Override = Choice(names, on)
	}
	_, lines := compose.Read(in, compose.Vars{App: app, TZ: "UTC", PUID: "1000", PGID: "1000"})
	return slices.DeleteFunc(lines, func(l spec.Line) bool { return l.Answer != spec.Refused })
}

// Choice is the override of an app whose owner switched on these of its parts.
func Choice(parts, on []string) []byte {
	use := map[string]map[string]bool{}
	for _, id := range parts {
		use[id] = map[string]bool{"use": slices.Contains(on, id)}
	}
	b, _ := json.Marshal(map[string]any{popcanBlock: map[string]any{"parts": use}})
	return b
}

// AllOn is the override of an app with all of its parts on, nil for one that has none.
func AllOn(files map[string][]byte) []byte {
	names := stackOf(files[ComposeFile]).Popcan.Parts.names
	if len(names) == 0 {
		return nil
	}
	return Choice(names, names)
}

// Choices tries every choice of parts an owner can make.
func Choices(p Pack) []Problem {
	s := stackOf(p.Files[ComposeFile])
	names := s.Popcan.Parts.names
	text, ok := p.Installed()[ComposeAt(p.ID)]
	if !ok || len(names) == 0 || len(names) > maxParts {
		return nil
	}
	for n := range 1 << len(names) {
		var on []string
		for i, id := range names {
			if n>>i&1 == 1 {
				on = append(on, id)
			}
		}
		for _, l := range planned(p.ID, p.Files, text, s, on) {
			at, line := Place(p.Files, ComposeAt(p.ID), l.Line)
			return []Problem{{File: at, Line: line, Code: "choice", Text: fmt.Sprintf("With these parts alone Popcan does not run the app: %s. The line says %s, %s.", shown(strings.Join(on, ", ")), l.Code, shown(l.Detail))}}
		}
	}
	return nil
}

// images wants every image with its tag and its digest, so that what was tested is what is installed.
func (p *pack) images() {
	for _, name := range slices.Sorted(maps.Keys(p.stack.Services.by)) {
		image, line := p.stack.Services.by[name].Image, p.stack.line("services", name, "image")
		whole, digest, _ := strings.Cut(image, "@")
		_, tag, _ := strings.Cut(whole[strings.LastIndex(whole, "/")+1:], ":")
		switch {
		case strings.Contains(image, "$"):
			p.at(ComposeFile, line, "image", "The image of %s must be written out, without a variable.", shown(name))
		case tag == "" || tag == "latest":
			p.at(ComposeFile, line, "image", "The image of %s needs the tag of one version, such as :1.38.0, and not latest.", shown(name))
		case !strings.HasPrefix(digest, "sha256:") || !sumForm.MatchString(strings.TrimPrefix(digest, "sha256:")):
			p.at(ComposeFile, line, "image", "The image of %s needs its digest after the tag, as @sha256: and 64 digits.", shown(name))
		}
	}
}
