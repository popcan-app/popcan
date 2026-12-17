package gitpack

import (
	"bytes"
	"encoding/hex"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
)

const (
	MaxCommit  = 64 << 10
	maxParents = 16
	maxName    = 255
)

// Commit is what matters of a commit that was pushed.
type Commit struct {
	Tree    plumbing.Hash
	Parents []plumbing.Hash
	Message string
}

func encoded(t plumbing.ObjectType, data []byte) plumbing.EncodedObject {
	o := &plumbing.MemoryObject{}
	o.SetType(t)
	_, _ = o.Write(data)
	return o
}

func id(line []byte, key string) (plumbing.Hash, bool) {
	rest, ok := bytes.CutPrefix(line, []byte(key+" "))
	if !ok || len(rest) != 40 || !bytes.Equal(rest, bytes.ToLower(rest)) {
		return plumbing.ZeroHash, false
	}
	b, err := hex.DecodeString(string(rest))
	if err != nil {
		return plumbing.ZeroHash, false
	}
	return plumbing.Hash(b), true
}

// ParseCommit reads a commit and refuses one git would read in another way than the server does.
func ParseCommit(data []byte) (Commit, error) {
	if len(data) > MaxCommit {
		return Commit{}, ErrTooBig
	}
	var c Commit
	head, message, ok := bytes.Cut(data, []byte("\n\n"))
	if !ok && !bytes.HasSuffix(data, []byte("\n")) || bytes.IndexByte(data, 0) >= 0 {
		return c, ErrCorrupt
	}
	lines := bytes.Split(head, []byte("\n"))
	if c.Tree, ok = id(lines[0], "tree"); !ok {
		return c, ErrCorrupt
	}
	lines = lines[1:]
	for len(lines) > 0 {
		h, ok := id(lines[0], "parent")
		if !ok {
			break
		}
		if c.Parents = append(c.Parents, h); len(c.Parents) > maxParents {
			return c, ErrCorrupt
		}
		lines = lines[1:]
	}
	if len(lines) < 2 || !bytes.HasPrefix(lines[0], []byte("author ")) || !bytes.HasPrefix(lines[1], []byte("committer ")) {
		return c, ErrCorrupt
	}
	for _, l := range lines[2:] {
		for _, key := range []string{"tree ", "parent ", "author ", "committer "} {
			if bytes.HasPrefix(l, []byte(key)) {
				return c, ErrCorrupt
			}
		}
	}
	c.Message = string(message)
	var again object.Commit
	if again.Decode(encoded(plumbing.CommitObject, data)) != nil || again.TreeHash != c.Tree || !slices.Equal(again.ParentHashes, c.Parents) {
		return c, ErrCorrupt
	}
	return c, nil
}

type Entry struct {
	Name string
	Mode filemode.FileMode
	Hash plumbing.Hash
}

// ParseTree reads a folder: names in git's order, each once, and none that leads somewhere else.
func ParseTree(data []byte) ([]Entry, error) {
	var out []Entry
	seen := map[string]bool{}
	last := ""
	for len(data) > 0 {
		mode, rest, ok := bytes.Cut(data, []byte(" "))
		if !ok {
			return nil, ErrCorrupt
		}
		name, rest, ok := bytes.Cut(rest, []byte{0})
		if !ok || len(rest) < 20 || !utf8.Valid(name) {
			return nil, ErrCorrupt
		}
		e := Entry{Name: string(name), Hash: plumbing.Hash(rest[:20])}
		data = rest[20:]
		switch string(mode) {
		case "40000":
			e.Mode = filemode.Dir
		case "100644":
			e.Mode = filemode.Regular
		case "100755":
			e.Mode = filemode.Executable
		case "100664":
			e.Mode = filemode.Deprecated
		case "120000":
			e.Mode = filemode.Symlink
		case "160000":
			e.Mode = filemode.Submodule
		default:
			return nil, ErrCorrupt
		}
		if e.Name == "" || len(e.Name) > maxName || strings.Contains(e.Name, "/") || e.Name == "." || e.Name == ".." || strings.EqualFold(e.Name, ".git") || seen[e.Name] {
			return nil, ErrCorrupt
		}
		seen[e.Name] = true
		key := e.Name
		if e.Mode == filemode.Dir {
			key += "/"
		}
		if key <= last {
			return nil, ErrCorrupt
		}
		last = key
		out = append(out, e)
	}
	return out, nil
}
