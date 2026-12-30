package shelf

import (
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// Known is a first login that an image brings and no setting changes, so everybody knows it. Login is empty for an app that
// asks for a password alone.
type Known struct{ Login, Password string }

// knownOf goes by the name without its registry, since several have the same image.
var knownOf = map[string]Known{
	"linuxserver/calibre-web": {"admin", "admin123"},
	"linuxserver/deluge":      {"", "deluge"},
	"linuxserver/pyload-ng":   {"pyload", "pyload"},
	"wallabag/wallabag":       {"wallabag", "wallabag"},
	"xjxjin/alist-sync":       {"admin", "admin"},
	"swingmx/swingmusic":      {"admin", "admin"},
}

// KnownOf goes by the images of a plan, so it holds for a file of the owner too.
func KnownOf(p spec.Plan) *Known {
	for _, s := range p.Services {
		_, name, _ := strings.Cut(s.Image.Source, "/")
		if k, ok := knownOf[name]; ok {
			return &k
		}
	}
	return nil
}

// KnownImages are the images KnownOf goes by, without their registry.
func KnownImages() []string {
	out := []string{}
	for image := range knownOf {
		out = append(out, image)
	}
	slices.Sort(out)
	return out
}
