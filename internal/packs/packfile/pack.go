package packfile

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/popcan-app/popcan/internal/workspace"
)

const (
	MaxFiles = 256
	MaxBytes = 4 << 20
	// MaxModuleFiles, MaxModuleBytes and MaxFile are the limits of a skill.
	MaxModuleFiles = 64
	MaxModuleBytes = 2 << 20
	MaxFile        = 512 << 10
	MaxTake        = 512 << 10
	MaxTakes       = 2
	MaxOwnFile     = 256 << 10
	MaxIcon        = 100 << 10
	MaxReadme      = 64 << 10

	readmeFile = "README.md"
	iconFile   = "icon.webp"
	testFile   = "test.json"
)

var (
	// CommunityLicences are those a pack of Community may take code or pictures from.
	CommunityLicences = []string{"MIT", "BSD-2-Clause", "BSD-3-Clause", "ISC", "0BSD", "Apache-2.0"}

	// guides are files agents follow wherever they find them, and those Popcan keeps for the owner's words.
	guides = []string{
		"agents.md", "agents.local.md", "claude.md", "claude.local.md", "gemini.md", "guide.md", "notes.md", "skill.md", "task.md",
		"decisions.md", "copilot-instructions.md", ".cursorrules", ".windsurfrules", ".mcp.json",
	}
	ownFolders = []string{workspace.Apps, workspace.Sites, workspace.Workflows, workspace.Widgets, workspace.Services, workspace.Public, workspace.Server}
	takeForm   = regexp.MustCompile(`^([a-z0-9][a-z0-9-]{0,63})/([A-Za-z_][A-Za-z0-9_]{0,63})(?:\.([1-9][0-9]{0,15}))?\.json$`)
)

// Installed are the files by their path in the workspace.
func (p Pack) Installed() map[string][]byte { return below(p.Files, FilesFolder) }

// Takes are the takes by their path below TakesFolder.
func (p Pack) Takes() map[string][]byte { return below(p.Files, TakesFolder) }

func below(files map[string][]byte, folder string) map[string][]byte {
	out := map[string][]byte{}
	for at, b := range files {
		if rest, ok := strings.CutPrefix(at, folder+"/"); ok {
			out[rest] = b
		}
	}
	return out
}

// Digest is the SHA-256 over the sorted paths, their lengths and those of the contents, and the contents.
func Digest(files map[string][]byte) string {
	sum := sha256.New()
	part := func(b []byte) {
		sum.Write(binary.BigEndian.AppendUint64(nil, uint64(len(b))))
		sum.Write(b)
	}
	for _, at := range slices.Sorted(maps.Keys(files)) {
		part([]byte(at))
		part(files[at])
	}
	return hex.EncodeToString(sum.Sum(nil))
}

// InPack says whether a path belongs to the folder of a pack.
func InPack(at string) bool {
	return slices.Contains([]string{File, readmeFile, iconFile, testFile}, at) || strings.HasPrefix(at, FilesFolder+"/") || strings.HasPrefix(at, TakesFolder+"/")
}

type pack struct {
	*reading
	h       Header
	files   map[string][]byte
	paths   []string
	modules map[string]workspace.Module
	servers []string
}

// Read reads a whole pack by its files. An empty id is a repository that is one pack: its id comes from what is in it, and
// files beside the pack are left out. community adds the rules of Community. A pack with problems is for showing alone.
func Read(id string, files map[string][]byte, community bool) (Pack, []Problem) {
	if id == "" {
		files = maps.Clone(files)
		maps.DeleteFunc(files, func(at string, _ []byte) bool { return !InPack(at) })
	}
	text, ok := files[File]
	if !ok {
		return Pack{Header: Header{ID: id}, Files: files}, []Problem{{File: File, Code: "missing-file", Text: "The folder has no pack.yaml. Every pack begins with one."}}
	}
	if ps := tooMuch(files); len(ps) > 0 {
		return Pack{Header: Header{ID: id}, Files: files}, ps
	}
	h, r := parse(id, text)
	p := &pack{reading: r, h: h, files: files, paths: slices.Sorted(maps.Keys(files)), modules: map[string]workspace.Module{}}
	if slices.ContainsFunc(r.problems, func(x Problem) bool { return x.Code == "newer-format" }) {
		return Pack{Header: h, Files: files}, r.problems
	}
	p.clashes()
	for _, at := range p.paths {
		p.file(at)
	}
	p.contents()
	if id == "" {
		p.h.ID = p.found()
		p.name(p.h)
	}
	if h.Server != nil {
		p.server()
	}
	p.takes()
	p.refs()
	p.rules(community)
	return Pack{Header: p.h, Digest: Digest(files), Files: files}, p.problems
}

func tooMuch(files map[string][]byte) []Problem {
	size := 0
	for _, b := range files {
		size += len(b)
	}
	switch {
	case len(files) > MaxFiles:
		return []Problem{{Code: "too-many-files", Text: fmt.Sprintf("The pack has %d files, at most %d fit. Leave out what it does not need.", len(files), MaxFiles)}}
	case size > MaxBytes:
		return []Problem{{Code: "too-big", Text: fmt.Sprintf("The pack has %d KiB, at most %d fit. Leave out what it does not need.", size>>10, MaxBytes>>10)}}
	}
	return nil
}

func (p *pack) at(file string, line int, code, format string, args ...any) {
	if len(p.problems) < maxProblems {
		if clean := shown(file); clean != `"`+file+`"` {
			file = clean
		}
		p.problems = append(p.problems, Problem{File: file, Line: line, Code: code, Text: fmt.Sprintf(format, args...)})
	}
}

// clashes finds names that cannot stand beside each other on every computer.
func (p *pack) clashes() {
	type place struct {
		name string
		file bool
	}
	known := map[string]place{}
	for _, at := range p.paths {
		for end := 0; end < len(at); end++ {
			if next := strings.IndexByte(at[end:], '/'); next < 0 {
				end = len(at)
			} else {
				end += next
			}
			here := place{at[:end], end == len(at)}
			low := strings.ToLower(here.name)
			if before, ok := known[low]; ok && before != here {
				p.at(at, 0, "clash", "This name cannot stand beside %s: some computers see the same name in both. Rename one.", shown(before.name))
				break
			}
			known[low] = here
		}
	}
}

func (p *pack) file(at string) {
	b := p.files[at]
	limit, text := MaxFile, true
	switch {
	case at == File:
		return
	case at == readmeFile:
		limit = MaxReadme
	case at == iconFile, at == testFile:
		if p.h.Server == nil {
			p.at(at, 0, "wrong-file", "Only a pack of a server app has %s. Remove it.", at)
			return
		}
		limit, text = MaxIcon, false
		if at == testFile {
			limit, text = MaxOwnFile, true
		}
	case strings.HasPrefix(at, FilesFolder+"/"):
		own, ok := p.installed(at, strings.TrimPrefix(at, FilesFolder+"/"))
		if !ok {
			return
		}
		if own {
			limit, text = MaxOwnFile, false
		}
	case strings.HasPrefix(at, TakesFolder+"/"):
		limit = MaxTake
	default:
		p.at(at, 0, "unknown-file", "This does not belong in a pack. A pack has pack.yaml, README.md, icon.webp, test.json, files/ and takes/.")
		return
	}
	if len(b) > limit {
		p.at(at, 0, "file-too-big", "The file has %d KiB, at most %d fit.", (len(b)+1023)>>10, limit>>10)
		return
	}
	switch {
	case text:
		p.problems = append(p.problems, plainText(at, b)...)
	case at == iconFile && (len(b) < 16 || string(b[:4]) != "RIFF" || string(b[8:12]) != "WEBP"):
		p.at(at, 0, "bad-icon", "The icon is not a WebP picture. Save it as WebP, 128 by 128 pixels.")
	}
}

// installed holds a path of the workspace against the rules of packs. own says that it is a server app's own file.
func (p *pack) installed(at, rest string) (own, ok bool) {
	segs := strings.Split(rest, "/")
	base := strings.ToLower(path.Base(rest))
	refuse := func(code, text string) (bool, bool) {
		p.at(at, 0, code, "%s", text)
		return false, false
	}
	switch {
	case slices.ContainsFunc(segs, func(s string) bool {
		return slices.Contains(guides, strings.ToLower(s)) || strings.EqualFold(s, workspace.Agents)
	}):
		return refuse("guide", "Agents follow what stands in such a file, so a pack never brings one. Tell people in README.md and other authors in comments.")
	case segs[0] == workspace.Shared:
		return refuse("shared", "shared/ belongs to the owner of each server. Put the code into lib/ of the skill that uses it.")
	case segs[0] == workspace.Tasks:
		return refuse("task", "A pack brings no tasks for agents. Write a function and let the owner put it on a schedule.")
	case rest == workspace.Manifest:
		return refuse("wrong-file", "The package.json of the workspace belongs to the owner. Only a widget module may have one, in its own folder.")
	case base == workspace.OverrideFile || segs[0] == workspace.Server && base == workspace.AnswersFile && len(segs) == 3:
		return refuse("owners-file", "This file holds what the owner of one server changed or answered, so a pack never brings it.")
	case strings.HasSuffix(strings.ToLower(rest), "/fixtures/tapes.json"):
		return refuse("tape", "Tapes hold real answers of an app. Share a take instead: Popcan makes one without anything personal.")
	case !slices.Contains(ownFolders, segs[0]):
		return refuse("bad-path", "A pack brings apps/, browser/, workflows/, widgets/, services/, public/ and server/, nothing else.")
	}
	if err := workspace.CheckPath(rest); err != nil {
		_, why, _ := strings.Cut(err.Error(), `" `)
		return refuse("bad-path", "Popcan has no place for this file: it "+why+".")
	}
	switch segs[0] {
	case workspace.Server:
		if !slices.Contains(p.servers, segs[1]) {
			p.servers = append(p.servers, segs[1])
		}
		if len(segs) == 3 && segs[2] != workspace.ComposeFile {
			return refuse("bad-path", "Beside compose.yaml only the folder files/ has a place here.")
		}
		return len(segs) > 3, true
	case workspace.Public:
		return false, true
	}
	m, _, _ := workspace.Split(rest)
	p.modules[m.Slug] = m
	if base == workspace.Manifest && (m.Kind != workspace.Widget || len(segs) != 3) {
		return refuse("wrong-file", "Only a widget module may have a package.json, in its own folder.")
	}
	return false, true
}

// contents holds the folders below files/ against what the pack is about and against the limits of a skill.
func (p *pack) contents() {
	installed := below(p.files, FilesFolder)
	if len(installed) == 0 {
		p.at(FilesFolder+"/", 0, "missing-file", "The pack brings nothing. What it installs stands below files/.")
	}
	for _, slug := range slices.Sorted(maps.Keys(p.modules)) {
		m := p.modules[slug]
		dir := FilesFolder + "/" + m.Dir()
		n, size := 0, 0
		for at, b := range installed {
			if strings.HasPrefix(at, m.Dir()+"/") {
				n, size = n+1, size+len(b)
			}
		}
		if n > MaxModuleFiles || size > MaxModuleBytes {
			p.at(dir, 0, "skill-too-big", "This folder has %d files and %d KiB. At most %d files and %d KiB fit.", n, size>>10, MaxModuleFiles, MaxModuleBytes>>10)
		}
		if _, ok := installed[m.Dir()+"/"+m.EntryFile()]; !ok {
			p.at(dir, 0, "missing-file", "The folder has no %s, where Popcan starts to read it.", m.EntryFile())
		}
		switch {
		case m.Kind != workspace.App:
		case p.h.App == nil:
			p.at(dir, 0, "other-app", "The pack has code for a phone app, so pack.yaml needs app with its package.")
		case p.h.App.Package != "" && m.Name != p.h.App.Package:
			p.at(dir, 0, "other-app", "The pack is about %s. Make a second pack of this folder.", p.h.App.Package)
		}
	}
	switch {
	case p.h.Server == nil && len(p.servers) > 0:
		p.at(FilesFolder+"/"+workspace.Server+"/"+p.servers[0], 0, "other-app", "The pack brings an app for the server, so pack.yaml needs server.")
	case p.h.Server != nil && len(p.servers) != 1:
		p.at(FilesFolder+"/"+workspace.Server, 0, "other-app", "A pack with server brings exactly one folder below files/server/. Here are %d.", len(p.servers))
	}
}

// found is the id of a pack that is a whole repository.
func (p *pack) found() string {
	switch {
	case p.h.App != nil:
		return workspace.AppSlug(p.h.App.Package)
	case len(p.servers) == 1:
		return p.servers[0]
	case len(p.modules) == 1:
		return slices.Collect(maps.Keys(p.modules))[0]
	}
	return "pack"
}

// takeHead is what the form of a pack needs of a take. The rest of it is read by internal/takes.
type takeHead struct {
	Ref string `json:"ref"`
	App *struct {
		Version  string `json:"version"`
		Code     int64  `json:"code"`
		Language string `json:"language"`
	} `json:"app"`
	On string `json:"on"`
}

func (p *pack) takes() {
	takes, count := below(p.files, TakesFolder), map[string]int{}
	whole := true
	for _, at := range slices.Sorted(maps.Keys(takes)) {
		file := TakesFolder + "/" + at
		m := takeForm.FindStringSubmatch(at)
		if m == nil {
			p.at(file, 0, "take-name", "A take is called takes/<skill>/<function>.<version code>.json, and without a phone app takes/<skill>/<function>.json.")
			whole = false
			continue
		}
		ref := m[1] + "#" + m[2]
		if _, ok := p.modules[m[1]]; !ok {
			p.at(file, 0, "take-of-nothing", "The pack has no folder of the skill %s. Remove the take or bring the skill.", m[1])
		}
		if count[ref]++; count[ref] == MaxTakes+1 {
			p.at(file, 0, "too-many-takes", "%s has more than %d takes. Keep the oldest version that counts and the newest.", ref, MaxTakes)
		}
		var t takeHead
		if err := json.Unmarshal(takes[at], &t); err != nil {
			p.at(file, 0, "bad-take", "This is not a take Popcan can read. Make it again with Share.")
			whole = false
			continue
		}
		code := ""
		if t.App != nil {
			code = strconv.FormatInt(t.App.Code, 10)
		}
		switch {
		case t.Ref != ref:
			p.at(file, 0, "take-name", "The take is one of %s, but its name says %s.", shown(t.Ref), ref)
			whole = false
		case code != m[3]:
			p.at(file, 0, "take-name", "The version code in the name is not the one in the take, %s.", shown(code))
			whole = false
		case t.App != nil && p.h.App == nil:
			p.at(file, 0, "take-name", "The pack is not about a phone app, so its takes name no version.")
			whole = false
		case t.App != nil && t.App.Code < p.h.App.From:
			p.at(file, 0, "below-from", "The take is of a version below app.from. Remove it, or lower app.from.")
		}
	}
	if p.h.App == nil || !whole || slices.ContainsFunc(p.problems, func(x Problem) bool { return x.File == File }) {
		return
	}
	if want := TriedOf(takes); !slices.Equal(want, p.h.App.Tried) {
		words := []string{}
		for _, t := range want {
			words = append(words, fmt.Sprintf("{ version: %s, code: %d, language: %s, on: %s }", strconv.QuoteToASCII(clip(t.Version)), t.Code, clip(t.Language), clip(t.On)))
		}
		p.refuse(p.line("app.tried"), "tried-differs", "app.tried has to say what the takes say: [%s].", strings.Join(words, ", "))
	}
}

// TriedOf is app.tried as the takes of a pack say it: each version of the app once with the newest day, the newest
// version first, at most three.
func TriedOf(takes map[string][]byte) []Tried {
	all := map[string]Tried{}
	for _, b := range takes {
		var t takeHead
		if json.Unmarshal(b, &t) != nil || t.App == nil {
			continue
		}
		key := strconv.FormatInt(t.App.Code, 10) + " " + t.App.Language
		now := Tried{Version: t.App.Version, Code: t.App.Code, Language: t.App.Language, On: t.On}
		if before, ok := all[key]; !ok || now.On > before.On || now.On == before.On && now.Version > before.Version {
			all[key] = now
		}
	}
	out := slices.SortedFunc(maps.Values(all), func(a, b Tried) int {
		if a.Code != b.Code {
			return int(max(min(b.Code-a.Code, 1), -1))
		}
		return strings.Compare(a.Language, b.Language)
	})
	return out[:min(len(out), maxTried)]
}

func (p *pack) refs() {
	if p.h.Setup == nil {
		return
	}
	known := func(path, ref string) {
		slug, _, _ := strings.Cut(ref, "#")
		if _, ok := p.modules[slug]; ref != "" && !ok {
			p.refuse(p.line(path), "unknown-ref", "%s names %s, but the pack has no folder of the skill %s.", path, ref, slug)
		}
	}
	known("setup.ready", p.h.Setup.Ready)
	known("setup.first", p.h.Setup.First)
	for i, ref := range p.h.Setup.Home {
		known("setup.home["+strconv.Itoa(i)+"]", ref)
	}
}

// rules are those that differ between Community and other sources.
func (p *pack) rules(community bool) {
	if !community {
		if p.h.Licence == "" && p.lines["licence"] == 0 {
			p.refuse(p.line(""), "missing", "licence is missing: write under which licence others may use the pack, such as MIT.")
		}
		return
	}
	for i, a := range p.h.Authors {
		if path := "authors[" + strconv.Itoa(i) + "]"; a.GitHub == "" && a.Name != "" {
			p.refuse(p.line(path), "missing", "%s needs github: in Community everybody is named with a GitHub login.", path)
		}
	}
	if line := p.lines["licence"]; line > 0 {
		p.refuse(line, "licence-here", "Remove licence: everything in Community is under the licence of the repository. What others made is named in from.")
	}
	for i, o := range p.h.From {
		if path := "from[" + strconv.Itoa(i) + "].licence"; o.Licence != "" && !slices.Contains(CommunityLicences, o.Licence) {
			p.refuse(p.line(path), "bad-licence", "Community cannot take what is under %s. Possible are %s.", shown(o.Licence), strings.Join(CommunityLicences, ", "))
		}
	}
	if len(bytes.TrimSpace(p.files[readmeFile])) == 0 {
		p.at(readmeFile, 0, "missing-file", "The pack needs a README.md that tells people what it does and what they need for it.")
	}
	if _, ok := p.files[testFile]; !ok && p.h.Server != nil {
		p.at(testFile, 0, "missing-file", "A server app needs a test.json, so that a machine can sign in, write and read.")
	}
}
