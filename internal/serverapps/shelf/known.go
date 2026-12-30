package shelf

import (
	"slices"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// Known is a first login that an image brings and no setting changes, so everybody knows it. Login is empty for an app that
// asks for a password alone.
type Known struct{ Login, Password string }

var knownOf = map[string]Known{
	"docker.io/linuxserver/calibre-web": {"admin", "admin123"},
	"docker.io/linuxserver/deluge":      {"", "deluge"},
	"docker.io/linuxserver/pyload-ng":   {"pyload", "pyload"},
	"docker.io/wallabag/wallabag":       {"wallabag", "wallabag"},
	"docker.io/xjxjin/alist-sync":       {"admin", "admin"},
	"ghcr.io/swingmx/swingmusic":        {"admin", "admin"},
}

// KnownOf goes by the images of a plan, so it holds for a file of the owner too.
func KnownOf(p spec.Plan) *Known {
	for _, s := range p.Services {
		if k, ok := knownOf[s.Image.Source]; ok {
			return &k
		}
	}
	return nil
}

// KnownImages are the images KnownOf goes by.
func KnownImages() []string {
	out := []string{}
	for image := range knownOf {
		out = append(out, image)
	}
	slices.Sort(out)
	return out
}
