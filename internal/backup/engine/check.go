package engine

import (
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

var (
	named  = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
	hashed = regexp.MustCompile(`^[0-9a-f]{64}$`)
	open   = regexp.MustCompile(`://[^/@]*:[^/]*@`)
	owned  = []string{NameArea, NameFrom, NameData, NameKey, NameFromKey, NameNewKey}
)

// Sizes of packs the program takes, in MiB.
const (
	MinPack = 4
	MaxPack = 128
)

func invalid(what string) error { return fmt.Errorf("%w: %s", ErrInvalid, what) }

func (a Area) Check() error {
	if !named.MatchString(a.Name) {
		return invalid("name of the area")
	}
	if a.Key.Empty() {
		return invalid("no key")
	}
	return a.Reach.Check()
}

func (r Reach) Check() error {
	if (r.Folder == "") == (r.URL == "") {
		return invalid("an area is a folder or an address")
	}
	if r.Folder != "" && (!filepath.IsAbs(r.Folder) || len(r.Ends) > 0) {
		return invalid("folder of the area")
	}
	if open.MatchString(r.URL) {
		return invalid("a password in the address")
	}
	if r.URL != "" && len(r.Ends) == 0 {
		return invalid("an address without its ends")
	}
	if r.Pack != 0 && (r.Pack < MinPack || r.Pack > MaxPack) {
		return invalid("size of packs")
	}
	names := map[string]bool{}
	for _, f := range r.Files {
		if !named.MatchString(f.Name) || names[f.Name] || slices.Contains(owned, f.Name) {
			return invalid("name of a file")
		}
		names[f.Name] = true
	}
	return paths(names, r.Options, r.Env)
}

// CheckPair holds two areas of one run to one that is outside: the program takes the secrets of a single place.
func CheckPair(a, b Area) error {
	for _, x := range []Area{a, b} {
		if err := x.Check(); err != nil {
			return err
		}
	}
	if a.Reach.URL != "" && b.Reach.URL != "" {
		return invalid("two areas outside")
	}
	return nil
}

func (s Source) Check() error {
	n := 0
	for _, set := range []bool{s.Folder != "", s.Volume != "", s.Dump != nil} {
		if set {
			n++
		}
	}
	if n != 1 || s.Folder != "" && !filepath.IsAbs(s.Folder) {
		return invalid("source")
	}
	if d := s.Dump; d != nil && (d.Name == "" || strings.Contains(d.Name, "/") || path.Clean(d.Name) != d.Name || d.Name == ".." || len(d.Command) == 0) {
		return invalid("dump")
	}
	return nil
}

func (t Target) Check() error {
	if (t.Folder == "") == (t.Volume == "") || t.Folder != "" && !filepath.IsAbs(t.Folder) {
		return invalid("target")
	}
	return nil
}

// CheckIDs is for ids of snapshots, keys and packs: whole ones, no beginnings of them and no words like "latest".
func CheckIDs(ids ...string) error {
	for _, id := range ids {
		if !hashed.MatchString(id) {
			return invalid("id")
		}
	}
	return nil
}

// CheckTags refuses a comma, which the program takes for two tags.
func CheckTags(tags []string) error {
	for _, t := range tags {
		if strings.TrimSpace(t) != t || t == "" || strings.ContainsAny(t, ",\x00") {
			return invalid("tag")
		}
	}
	return nil
}

// Check is for runners: every name is given once and every path in a word is one of them.
func (c Command) Check() error {
	if !named.MatchString(c.Area) || len(c.Args) == 0 {
		return invalid("command")
	}
	names := map[string]bool{}
	for _, m := range c.Mounts {
		if !named.MatchString(m.Name) || names[m.Name] || (m.Folder == "") == (m.Volume == "") || m.Folder != "" && !filepath.IsAbs(m.Folder) {
			return invalid("mount")
		}
		names[m.Name] = true
	}
	if c.Dir != "" && !names[c.Dir] {
		return invalid("folder to start in")
	}
	for _, f := range c.Files {
		if !named.MatchString(f.Name) || names[f.Name] {
			return invalid("file")
		}
		names[f.Name] = true
	}
	for _, e := range c.Ends {
		if e.Host == "" || e.Port < 1 || e.Port > 65535 {
			return invalid("end")
		}
	}
	return paths(names, c.Args, c.Env)
}

func paths(names map[string]bool, words []Word, env []Var) error {
	for _, v := range env {
		if v.Name == "" || strings.ContainsAny(v.Name, "=\x00") {
			return invalid("variable")
		}
		words = append(slices.Clip(words), v.Value)
	}
	for _, w := range words {
		if w.Path != "" && !names[w.Path] {
			return invalid("a path that is not given")
		}
	}
	return nil
}
