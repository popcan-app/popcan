package packfile

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"

	"github.com/popcan-app/popcan/internal/serverapps/compose"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/workspace"
)

func (p *pack) server() {
	if t, ok := p.files[testFile]; ok {
		var is map[string]json.RawMessage
		if json.Unmarshal(t, &is) != nil || is == nil {
			p.at(testFile, 0, "bad-test", "This is not a JSON object. Look at test.json of another pack.")
		}
	}
	if len(p.servers) != 1 {
		return
	}
	app := p.servers[0]
	dir := FilesFolder + "/" + workspace.Server + "/" + app + "/"
	file := dir + workspace.ComposeFile
	if p.h.ID != "" && app != p.h.ID {
		p.at(dir, 0, "wrong-folder", "The folder of the app must have the name of the pack, %s.", shown(p.h.ID))
	}
	text, ok := p.files[file]
	if !ok {
		p.at(file, 0, "missing-file", "The app has no compose.yaml.")
		return
	}
	own := map[string]compose.Own{}
	for at, b := range below(p.files, strings.TrimSuffix(dir, "/")+"/"+workspace.ServerOwn) {
		sum := sha256.Sum256(b)
		o := compose.Own{Sum: hex.EncodeToString(sum[:]), Size: int64(len(b)), Binary: !utf8.Valid(b) || strings.ContainsRune(string(b), 0)}
		if !o.Binary && len(b) <= spec.MaxFill {
			o.Text = string(b)
		}
		own[at] = o
	}
	_, lines := compose.Read(compose.Files{Compose: text, Own: own}, compose.Vars{App: app, TZ: "UTC", PUID: "1000", PGID: "1000"})
	refused := false
	for _, l := range lines {
		if l.Answer != spec.Refused {
			continue
		}
		refused = true
		detail := string(l.Code)
		if l.Detail != "" {
			detail += ", " + shown(l.Detail)
		}
		p.at(file, l.Line, "compose", "Popcan does not run an app with this line: %s.", detail)
	}
	if !refused {
		p.images(app, file, text)
	}
}

// images wants every image with its tag and its digest, so that what was tested is what is installed.
func (p *pack) images(app, file string, text []byte) {
	var doc struct {
		Name     string `yaml:"name"`
		Services map[string]struct {
			Image string `yaml:"image"`
		} `yaml:"services"`
	}
	if yaml.Unmarshal(text, &doc) != nil {
		p.at(file, 0, "compose", "Popcan cannot find the images in this file.")
		return
	}
	if doc.Name != "" && doc.Name != app {
		p.at(file, lineWith(text, "name:"), "wrong-folder", "The name in this file must be the one of the pack, %s.", app)
	}
	for _, name := range slices.Sorted(maps.Keys(doc.Services)) {
		image := doc.Services[name].Image
		whole, digest, _ := strings.Cut(image, "@")
		_, tag, _ := strings.Cut(whole[strings.LastIndex(whole, "/")+1:], ":")
		line := lineWith(text, image)
		switch {
		case strings.Contains(image, "$"):
			p.at(file, line, "image", "The image of %s must be written out, without a variable.", shown(name))
		case tag == "" || tag == "latest":
			p.at(file, line, "image", "The image of %s needs the tag of one version, such as :1.38.0, and not latest.", shown(name))
		case !strings.HasPrefix(digest, "sha256:") || !sumForm.MatchString(strings.TrimPrefix(digest, "sha256:")):
			p.at(file, line, "image", "The image of %s needs its digest after the tag, as @sha256: and 64 digits.", shown(name))
		}
	}
}

func lineWith(text []byte, what string) int {
	n := 0
	for l := range strings.SplitSeq(string(text), "\n") {
		if n++; what != "" && strings.Contains(l, what) {
			return n
		}
	}
	return 0
}
