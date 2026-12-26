package compose

import (
	"errors"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// ErrByHand is a file whose image can only be changed by who wrote it: it stands behind an anchor, or in several lines.
var ErrByHand = errors.New("serverapps: the image of a service has to be changed by hand")

// SetImages writes other images of services into the files and leaves everything else as it is. The second file wins, so
// an image it names is changed there.
func SetImages(f Files, images map[string]spec.Image) (Files, error) {
	for name, i := range images {
		part := &f.Override
		at, err := imageNode(f.Override, name)
		if err == nil && at == nil {
			part = &f.Compose
			at, err = imageNode(f.Compose, name)
		}
		if err != nil {
			return f, err
		}
		if at == nil {
			return f, ErrByHand
		}
		text := i.Source
		m := imageForm.FindStringSubmatch(at.Value)
		if m != nil {
			text = m[1] + m[2]
		}
		if i.Tag != "" {
			text += ":" + i.Tag
		}
		if m != nil && m[4] != "" {
			text += "@" + i.Digest
		}
		if m != nil && m[3] == "" && m[4] == "" && i.Tag == "latest" {
			continue
		}
		if *part, err = rewritten(*part, at, text); err != nil {
			return f, err
		}
	}
	return f, nil
}

func imageNode(file []byte, service string) (*yaml.Node, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(file, &doc); err != nil || doc.Kind == yaml.DocumentNode && len(doc.Content) != 1 {
		return nil, ErrByHand
	}
	if doc.Kind == 0 {
		return nil, nil
	}
	at := doc.Content[0]
	for _, name := range []string{"services", service, "image"} {
		if at.Kind != yaml.MappingNode {
			return nil, nil
		}
		var next *yaml.Node
		for i := 0; i+1 < len(at.Content); i += 2 {
			if at.Content[i].Value == name {
				next = at.Content[i+1]
			}
		}
		if next == nil {
			return nil, nil
		}
		at = next
	}
	if at.Kind != yaml.ScalarNode {
		return nil, ErrByHand
	}
	return at, nil
}

func rewritten(file []byte, at *yaml.Node, text string) ([]byte, error) {
	lines := strings.SplitAfter(string(file), "\n")
	if at.Line < 1 || at.Line > len(lines) {
		return nil, ErrByHand
	}
	line := []rune(lines[at.Line-1])
	if at.Column < 1 || at.Column > len(line) {
		return nil, ErrByHand
	}
	quote := ""
	switch at.Style {
	case yaml.DoubleQuotedStyle:
		quote = `"`
	case yaml.SingleQuotedStyle:
		quote = "'"
	case 0:
	default:
		return nil, ErrByHand
	}
	rest, ok := strings.CutPrefix(string(line[at.Column-1:]), quote+at.Value+quote)
	if !ok {
		return nil, ErrByHand
	}
	lines[at.Line-1] = string(line[:at.Column-1]) + quote + text + quote + rest
	return []byte(strings.Join(lines, "")), nil
}
