package packfile

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/popcan-app/popcan/internal/serverapps/compose"
	"github.com/popcan-app/popcan/internal/workspace"
)

const (
	// Block holds in an installed compose file what the other files of its pack said.
	Block = "x-popcan-pack"

	popcanBlock = "x-popcan"
	otherBlock  = "x-casaos"
	setupIndent = "    "
)

var (
	// Parts are all names at the top of a pack.
	Parts = slices.Concat([]string{File, ComposeFile, SetupFile, TestFile, IconFile, ReadmeFile, FilesFolder, TakesFolder}, codeFolders)

	codeFolders = []string{workspace.Apps, workspace.Sites, workspace.Workflows, workspace.Widgets, workspace.Services, workspace.Public}

	errPlace = errors.New("packfile: this has no place in a pack")
	errBlock = errors.New("packfile: the block " + Block + " is not as Popcan writes it; every line somebody adds to its setup begins with four spaces")
	errJoin  = errors.New("packfile: this server app cannot be installed")
)

func serverFolder(app string) string { return workspace.Server + "/" + app + "/" }

// ComposeAt is where the compose file of a server app stands in the workspace.
func ComposeAt(app string) string { return serverFolder(app) + workspace.ComposeFile }

// Installed turns the files of a pack into those of the workspace. With an error the server app is missing and the code is there.
func Installed(h Header, files map[string][]byte) (map[string][]byte, error) {
	out := map[string][]byte{}
	for at, b := range files {
		if top, _, in := strings.Cut(at, "/"); in && slices.Contains(codeFolders, top) {
			out[at] = b
		}
	}
	text, ok := files[ComposeFile]
	if !ok {
		return out, nil
	}
	setup, set := files[SetupFile]
	if !compose.ValidName(h.ID) || slices.ContainsFunc([][]byte{text, setup}, func(b []byte) bool { return bytes.HasPrefix(b, []byte("\ufeff")) || len(plainYAML("", b)) > 0 }) {
		return out, errJoin
	}
	for at, b := range below(files, FilesFolder) {
		out[serverFolder(h.ID)+workspace.ServerOwn+"/"+at] = b
	}
	out[ComposeAt(h.ID)] = together(h.Name, text, setup, set)
	return out, nil
}

func ended(b []byte) []byte {
	if len(b) == 0 || b[len(b)-1] == '\n' {
		return b
	}
	return append(slices.Clone(b), '\n')
}

func together(title string, text, setup []byte, set bool) []byte {
	var out bytes.Buffer
	out.Write(ended(text))
	out.WriteString("\n" + Block + ":\n  title: ")
	e := json.NewEncoder(&out)
	e.SetEscapeHTML(false)
	_ = e.Encode(title)
	if !set {
		return out.Bytes()
	}
	out.WriteString("  setup:\n")
	for l := range bytes.Lines(ended(setup)) {
		if len(l) > 1 {
			out.WriteString(setupIndent)
		}
		out.Write(l)
	}
	return out.Bytes()
}

// Packed is the reverse of Installed, for sharing. Its error names every file that has no place in a pack.
func Packed(app string, files map[string][]byte) (map[string][]byte, error) {
	out := map[string][]byte{}
	var bad error
	for _, at := range slices.Sorted(maps.Keys(files)) {
		top, _, in := strings.Cut(at, "/")
		rest, own := strings.CutPrefix(at, serverFolder(app))
		switch {
		case in && slices.Contains(codeFolders, top):
			out[at] = files[at]
		case own && rest == workspace.ComposeFile:
			text, setup, set, err := apart(files[at])
			if err != nil {
				bad = errors.Join(bad, err)
				continue
			}
			if out[ComposeFile] = text; set {
				out[SetupFile] = setup
			}
		case own && strings.HasPrefix(rest, workspace.ServerOwn+"/"):
			out[rest] = files[at]
		default:
			bad = errors.Join(bad, fmt.Errorf("%w: %s", errPlace, shown(at)))
		}
	}
	return out, bad
}

// apart takes the block out of an installed compose file, wherever its owner moved it to.
func apart(b []byte) (text, setup []byte, set bool, err error) {
	lines := slices.Collect(bytes.Lines(b))
	from := slices.IndexFunc(lines, func(l []byte) bool { return bytes.HasPrefix(l, []byte(Block+":")) })
	if from < 0 {
		return b, nil, false, nil
	}
	to := from + 1
	for to < len(lines) && (lines[to][0] == ' ' || lines[to][0] == '\n') {
		to++
	}
	// A line at the edge that somebody wrote into the block would leave the rest of it in the compose file.
	if next := slices.IndexFunc(lines[to:], func(l []byte) bool { return l[0] != '#' && l[0] != '\n' }); next >= 0 && lines[to+next][0] == ' ' {
		return nil, nil, false, errBlock
	}
	head := lines[:from]
	if len(head) > 0 && string(head[len(head)-1]) == "\n" {
		head = head[:len(head)-1]
	}
	text = bytes.Join(slices.Concat(head, lines[to:]), nil)
	block := lines[from:to]
	if string(block[0]) != Block+":\n" || len(block) < 2 || !bytes.HasPrefix(block[1], []byte("  title: ")) {
		return nil, nil, false, errBlock
	}
	if len(bytes.TrimSpace(bytes.Join(block[2:], nil))) == 0 {
		return text, nil, false, nil
	}
	if string(block[2]) != "  setup:\n" {
		return nil, nil, false, errBlock
	}
	for _, l := range block[3:] {
		rest, ok := bytes.CutPrefix(l, []byte(setupIndent))
		if !ok && string(l) != "\n" {
			return nil, nil, false, errBlock
		}
		setup = append(setup, rest...)
	}
	return text, setup, true, nil
}

// Place says where a line of an installed file stands in the pack.
func Place(files map[string][]byte, at string, line int) (packAt string, packLine int) {
	rest, ok := strings.CutPrefix(at, workspace.Server+"/")
	if !ok {
		return at, line
	}
	if _, rest, ok = strings.Cut(rest, "/"); !ok || rest != workspace.ComposeFile {
		return rest, line
	}
	// After the compose file come an empty line, the name of the block, its title and the word setup.
	n := bytes.Count(ended(files[ComposeFile]), []byte("\n"))
	_, set := files[SetupFile]
	switch {
	case line <= n:
		return ComposeFile, line
	case set && line > n+3:
		return SetupFile, max(line-n-4, 1)
	}
	for i, l := range slices.Collect(bytes.Lines(files[File])) {
		if bytes.HasPrefix(l, []byte("name:")) {
			return File, i + 1
		}
	}
	return File, 1
}

// plainYAML refuses what would mean something else once the two files are one.
func plainYAML(file string, text []byte) []Problem {
	var out []Problem
	refuse := func(line int, code, say string) {
		if !slices.ContainsFunc(out, func(p Problem) bool { return p.Code == code }) {
			out = append(out, Problem{File: file, Line: line, Code: code, Text: say})
		}
	}
	n := 0
	for l := range bytes.Lines(text) {
		n++
		switch space := l[:len(l)-len(bytes.TrimLeft(l, " \t"))]; {
		case bytes.IndexByte(l, '\r') >= 0:
			refuse(n, "line-ends", "This line ends as on Windows. Save the file with plain line ends (LF).")
		case bytes.IndexByte(space, '\t') >= 0:
			refuse(n, "tab", "A tab stands before the text of this line. Use spaces.")
		case bytes.HasPrefix(l, []byte("---")), bytes.HasPrefix(l, []byte("...")), l[0] == '%':
			refuse(n, "marker", "A line cannot begin with ---, ... or % here. Take the line out.")
		}
	}
	return out
}

// whole says whether the installed file reads as its two parts do alone.
func whole(title string, text, setup []byte, set bool) bool {
	a, b := yamlRoot(text), yamlRoot(together(title, text, setup, set))
	if a == nil || b == nil || a.Style&yaml.FlowStyle != 0 || len(b.Content) != len(a.Content)+2 {
		return false
	}
	n := len(a.Content)
	block := b.Content[n+1]
	if !slices.EqualFunc(a.Content, b.Content[:n], sameNode) || b.Content[n].Value != Block || block.Kind != yaml.MappingNode || len(block.Content) < 2 || block.Content[1].Value != title {
		return false
	}
	if !set {
		return len(block.Content) == 2
	}
	return len(block.Content) == 4 && sameNode(yamlRoot(setup), block.Content[3])
}

func yamlRoot(text []byte) *yaml.Node {
	var doc yaml.Node
	if yaml.Unmarshal(text, &doc) != nil || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil
	}
	return doc.Content[0]
}

func sameNode(a, b *yaml.Node) bool {
	return a != nil && b != nil && a.Kind == b.Kind && a.Tag == b.Tag && a.Value == b.Value && a.Anchor == b.Anchor && slices.EqualFunc(a.Content, b.Content, sameNode)
}
