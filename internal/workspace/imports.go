package workspace

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

var (
	// relative is every string literal that could name a file. It is wider than imports on purpose:
	// a run gets only the files found here, so a path it misses cannot be loaded at all.
	relative = regexp.MustCompile("[\"'`](\\.{1,2}/[^\"'`\\\\\\r\\n]{1,200})[\"'`]")
	imported = regexp.MustCompile(`(?:\bfrom|\bimport|\brequire)[ \t\r\n]*\(?[ \t\r\n]*["'](\.{1,2}/[^"'\\\r\n]{1,200})["']`)
	endings  = []string{"", ".ts", ".tsx", ".js", "/index.ts", ".json"}
)

func code(p string) bool {
	switch path.Ext(p) {
	case ".ts", ".tsx", ".mdx", ".js", ".mjs", ".cjs":
		return true
	}
	return false
}

// sharedOf resolves spec, written in the file at from (from the module's folder), to a path in shared/.
func sharedOf(from, spec string) (string, bool) {
	p, ok := strings.CutPrefix(path.Join(path.Dir(from), spec), strings.TrimSuffix(SharedUp, "/"))
	if !ok || p == "" || p[0] != '/' {
		return "", false
	}
	return p[1:], true
}

// Closure lists the files of shared/ (paths inside it) that code of a module can load, through other
// shared files too. files are the module's, shared reads one file of shared/. Every file an import
// could resolve to is listed, so one that appears later and takes its place changes the list.
func Closure(files map[string]string, shared func(p string) (string, bool)) map[string]string {
	out := map[string]string{}
	type item struct{ from, src string }
	var queue []item
	for p, src := range files {
		queue = append(queue, item{p, src})
	}
	for len(queue) > 0 {
		f := queue[0]
		queue = queue[1:]
		if !strings.Contains(f.src, "/") {
			continue
		}
		for _, m := range relative.FindAllStringSubmatch(f.src, -1) {
			base, ok := sharedOf(f.from, m[1])
			if !ok {
				continue
			}
			for _, end := range endings {
				p := base + end
				if _, seen := out[p]; seen {
					continue
				}
				if src, ok := shared(p); ok {
					out[p] = src
					queue = append(queue, item{SharedUp + p, src})
				}
			}
		}
	}
	return out
}

// Stray is an import that leaves the module's folder for something other than shared/.
type Stray struct {
	File string
	Line int
	Spec string
}

// Strays lists the imports of a module (or of shared/, when inShared) that reach another folder.
func Strays(files map[string]string, inShared bool) []Stray {
	var out []Stray
	for p, src := range files {
		if !code(p) {
			continue
		}
		for _, m := range imported.FindAllStringSubmatchIndex(src, -1) {
			spec := src[m[2]:m[3]]
			from := p
			if inShared && !strings.HasPrefix(p, "../") {
				from = SharedUp + p
			}
			to := path.Join(path.Dir(from), spec)
			_, shared := sharedOf(from, spec)
			own := !strings.HasPrefix(to, "../") && to != ".." && !strings.HasPrefix(from, SharedUp)
			if !shared && !own {
				out = append(out, Stray{File: p, Line: strings.Count(src[:m[2]], "\n") + 1, Spec: spec})
			}
		}
	}
	slices.SortFunc(out, func(a, b Stray) int {
		if c := strings.Compare(a.File, b.File); c != 0 {
			return c
		}
		return a.Line - b.Line
	})
	return out
}
