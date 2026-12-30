package spec

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// The limits of the owner's own files beside a compose file. They are kept in git, so every version of them stays.
const (
	MaxFile       = 2 << 20
	MaxFiles      = 500
	MaxFilesBytes = 10 << 20
	// MaxFill is the largest file that gets values: the engine keeps such a text as a secret, which has a limit too.
	MaxFill   = 256 << 10
	MaxStarts = 100

	maxFileChanges = 50
)

// File is one of the owner's own files that the plan uses. What is in it travels beside the plan, by its sum.
type File struct {
	// Path is below server/<app>/files/.
	Path string `json:"path"`
	// Sum is the SHA-256 of the file as the owner wrote it, in hex.
	Sum  string `json:"sum"`
	Size int64  `json:"size"`
	Run  bool   `json:"run,omitzero"`
	// Fill is the whole text of a file that gets values. The machine writes it instead of the file.
	Fill Text `json:"fill,omitempty"`
}

// StartCopy is a file or folder that is copied into the app's own folder while nothing is there.
type StartCopy struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// ValidSum says that a text can be File.Sum.
func ValidSum(sum string) bool { return sumForm.MatchString(sum) }

// FilesVersion names what the files of the plan are, whatever else the plan says. Values of Fill are not in it.
func (p Plan) FilesVersion() string {
	if len(p.Files) == 0 {
		return ""
	}
	h := sha256.New()
	for _, f := range p.Files {
		_, _ = fmt.Fprintf(h, "%s\x00%s\x00%t\n", f.Path, f.Sum, f.Run)
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

var sumForm = regexp.MustCompile(`^[0-9a-f]{64}$`)

// FilesAt are the files a name stands for: one file, all below a folder, or all for ".".
func FilesAt(files []File, name string) []File {
	var out []File
	for _, f := range files {
		if name == "." || f.Path == name || strings.HasPrefix(f.Path, name+"/") {
			out = append(out, f)
		}
	}
	return out
}

func (p Plan) filesOK(folders map[string]bool) bool {
	var size int64
	last := ""
	for _, f := range p.Files {
		if f.Path <= last || f.Path == "." || !below(f.Path) || !sumForm.MatchString(f.Sum) || f.Size < 0 || f.Size > MaxFile || len(f.Fill) > 0 && f.Size > MaxFill {
			return false
		}
		last, size = f.Path, size+f.Size
	}
	if len(p.Files) > MaxFiles || size > MaxFilesBytes || len(p.Start) > MaxStarts {
		return false
	}
	for i, s := range p.Start {
		own := slices.ContainsFunc(p.Folders, func(f Folder) bool {
			return f.Kind == Own && folders[string(Own)+":"+f.Name] && (f.Name == "." || s.To == f.Name || strings.HasPrefix(s.To, f.Name+"/"))
		})
		if !own || !below(s.To) || s.To == KeptDir || strings.HasPrefix(s.To, KeptDir+"/") || path.Clean(s.From) != s.From || len(FilesAt(p.Files, s.From)) == 0 ||
			slices.ContainsFunc(p.Start[:i], func(o StartCopy) bool { return Overlap(o.To, s.To) }) {
			return false
		}
	}
	return true
}

// Overlap says that two names are the same or that one is in the other.
func Overlap(a, b string) bool {
	return a == b || a == "." || b == "." || strings.HasPrefix(a, b+"/") || strings.HasPrefix(b, a+"/")
}

func files(old, new Plan, steers Weight, add func(Change)) {
	read := func(p Plan) map[string]File {
		m := map[string]File{}
		for _, f := range p.Files {
			m[f.Path] = f
		}
		return m
	}
	size := func(f File, there bool) string {
		if !there {
			return ""
		}
		return strconv.FormatInt(f.Size, 10)
	}
	was, now := read(old), read(new)
	changed := 0
	for _, name := range union(was, now) {
		o, had := was[name]
		n, has := now[name]
		if had == has && equal(o, n) {
			continue
		}
		if changed++; changed <= maxFileChanges {
			add(Change{What: OwnFile, Weight: steers, Subject: name, Old: size(o, had), New: size(n, has)})
		}
	}
	if more := changed - maxFileChanges; more > 0 {
		add(Change{What: MoreFiles, Weight: steers, New: strconv.Itoa(more)})
	}
	starts := func(p Plan) map[string]StartCopy {
		m := map[string]StartCopy{}
		for _, s := range p.Start {
			m[s.To] = s
		}
		return m
	}
	before, after := starts(old), starts(new)
	for _, to := range union(before, after) {
		if before[to] != after[to] {
			add(Change{What: StartFile, Weight: steers, Subject: to, Old: before[to].From, New: after[to].From})
		}
	}
}
