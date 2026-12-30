package holes

import (
	"context"
	"runtime/debug"
	"strings"
)

// ownModules is where Popcan's own modules live. Their names are never sent.
const ownModules = "github.com/popcan-app/"

// Beside are the programs and systems that come with Popcan and are not made of packages it knows.
var Beside = []string{"openvpn", "rsync", "restic", "TypeScript", "the program that runs skills", "the phone's system", "the machine's system"}

// Popcan is Popcan itself: the Go modules the binary says it is built from, Go's own library, and the packages of the
// panel, one "name version licence" to a line as in web/THIRD-PARTY.
func Popcan(read func() (*debug.BuildInfo, bool), panel string, more ...Package) Source {
	return SourceFunc(func(context.Context) ([]Thing, error) {
		t := Thing{Kind: KindPopcan, ID: KindPopcan, Name: "Popcan", NotRead: append([]string{}, Beside...)}
		seen := map[key]bool{}
		add := func(p Package) {
			if !seen[keyOf(p)] {
				seen[keyOf(p)] = true
				t.Packages = append(t.Packages, p)
			}
		}
		info, ok := read()
		if !ok {
			t.NotRead = append(t.NotRead, "the server")
		} else {
			if v, _, _ := strings.Cut(strings.TrimPrefix(info.GoVersion, "go"), " "); v != "" && v[0] >= '0' && v[0] <= '9' {
				add(Package{Ecosystem: Go, Name: "stdlib", Version: v})
			}
			for _, d := range info.Deps {
				if d.Replace != nil {
					d = d.Replace
				}
				if strings.HasPrefix(d.Path, ownModules) {
					continue
				}
				if !strings.HasPrefix(d.Version, "v") {
					t.NotRead = append(t.NotRead, d.Path)
					continue
				}
				add(Package{Ecosystem: Go, Name: d.Path, Version: strings.TrimPrefix(d.Version, "v")})
			}
		}
		for line := range strings.Lines(panel) {
			if f := strings.Fields(line); len(f) >= 2 {
				add(Package{Ecosystem: NPM, Name: f[0], Version: f[1]})
			}
		}
		for _, p := range more {
			add(p)
		}
		return []Thing{t}, nil
	})
}
