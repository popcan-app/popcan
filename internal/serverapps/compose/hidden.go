package compose

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/textcap"
)

const maxUnseen = 20

type unseen struct {
	char         rune
	line, column int
}

// Visible takes the characters nobody sees out of the block x-casaos, where they came with a copied text and mean
// nothing. Anywhere else they stay, and Read refuses them.
func Visible(file []byte) []byte {
	if len(file) > MaxFile || !utf8.Valid(file) {
		return file
	}
	if _, found := sift(string(file), nil); len(found) == 0 {
		return file
	}
	first, last := casaLines(file)
	out, _ := sift(string(file), func(line int) bool { return line >= first && line < last })
	return []byte(out)
}

func (r *reader) unseen(file string, data []byte) {
	if len(data) > MaxFile {
		return
	}
	_, found := sift(string(data), nil)
	for _, u := range found[:min(len(found), maxUnseen)] {
		r.refuse(&node{file: file, line: u.line, column: u.column}, spec.HiddenCharacter, fmt.Sprintf("U+%04X", u.char))
	}
}

// sift finds the hidden characters of a text, whose lines it counts as YAML does, and leaves them out where drop says so.
func sift(s string, drop func(line int) bool) (string, []unseen) {
	var out strings.Builder
	var found []unseen
	line, column := 1, 1
	if strings.HasPrefix(s, "\ufeff") {
		column = 0
	}
	var before, prev rune
	for i := 0; i < len(s); {
		c, size := utf8.DecodeRuneInString(s[i:])
		next, _ := utf8.DecodeRuneInString(s[i+size:])
		gone := false
		if (c != 0xfeff || i > 0) && textcap.Hidden(prev, c, next) {
			found = append(found, unseen{c, line, column})
			gone = drop != nil && drop(line)
		}
		if !gone {
			prev = c
			out.WriteString(s[i : i+size])
		}
		switch c {
		case '\r', 0x85, 0x2028, 0x2029:
			line, column = line+1, 1
		case '\n':
			if before != '\r' {
				line++
			}
			column = 1
		default:
			column++
		}
		before = c
		i += size
	}
	return out.String(), found
}

// casaLines are the first line of the block x-casaos and the one after its last.
func casaLines(file []byte) (first, last int) {
	defer func() {
		if recover() != nil {
			first, last = 0, 0
		}
	}()
	var doc yaml.Node
	if yaml.Unmarshal(file, &doc) != nil || len(doc.Content) != 1 {
		return 0, 0
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode || root.Style&yaml.FlowStyle != 0 {
		return 0, 0
	}
	for i := 0; i < len(root.Content); i += 2 {
		switch {
		case first > 0:
			return first, root.Content[i].Line
		case root.Content[i].Value == "x-casaos":
			first = root.Content[i].Line
		}
	}
	if first > 0 {
		last = len(file) + 2
	}
	return first, last
}
