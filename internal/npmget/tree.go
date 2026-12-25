package npmget

import (
	"context"
	"encoding/json"
	"fmt"
	"path"
	"slices"
	"strings"
	"unicode/utf8"
)

const maxLicenceText = 64 << 10

// Tree is the vetted packages of pins as files, for a bundler that builds them together with other code.
type Tree struct {
	// Files are the code and JSON of the packages under node_modules/<name>/.
	Files map[string][]byte `json:"files"`
	// Licences are the licence texts of each package by its name and version.
	Licences map[string]string `json:"licences"`
}

// Tree gives the files of pins, resolved, vetted and kept as Get does with a bundle. A package without the text of its
// licence is refused, since whoever hands its code on has to hand on that text too.
func (s *Service) Tree(ctx context.Context, pins Pins) (Tree, error) {
	b, err := s.get(ctx, "tree:"+pins.Key(), pins, s.tree)
	if err != nil {
		return Tree{}, err
	}
	var t Tree
	if json.Unmarshal([]byte(b.Code), &t) != nil {
		return Tree{}, fmt.Errorf("%w: the kept packages cannot be read", ErrRefused)
	}
	return t, nil
}

func (s *Service) tree(ctx context.Context, lock Lock) (string, error) {
	t := Tree{Files: map[string][]byte{}, Licences: map[string]string{}}
	versions := map[string]string{}
	for _, e := range lock.Packages {
		versions[e.Name] = e.Version
	}
	if err := s.fetch(ctx, lock, func(name string, u Unpacked) error {
		text := licenceText(u)
		if text == "" {
			return fmt.Errorf("%w: %s comes without the text of its licence", ErrLicence, name)
		}
		t.Licences[name+"@"+versions[name]] = text
		forBundle(name, u, t.Files)
		return nil
	}); err != nil {
		return "", err
	}
	out, err := json.Marshal(t)
	return string(out), err
}

// licenceText is the licence and notice files at the top of a package.
func licenceText(u Unpacked) string {
	var names []string
	for p := range u.Files {
		base, _, _ := strings.Cut(strings.ToLower(p), ".")
		switch path.Ext(p) {
		case "", ".md", ".txt":
			if slices.Contains([]string{"license", "licence", "copying", "notice"}, base) {
				names = append(names, p)
			}
		}
	}
	slices.Sort(names)
	var out []string
	for _, p := range names {
		text := strings.TrimSpace(string(u.Files[p]))
		if text != "" && len(text) <= maxLicenceText && utf8.ValidString(text) {
			out = append(out, text)
		}
	}
	return strings.Join(out, "\n\n")
}
