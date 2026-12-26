package compose

import (
	"errors"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func TestANewVersionChangesNothingButTheImage(t *testing.T) {
	t.Parallel()
	digest := "sha256:" + strings.Repeat("ab", 32)
	old := "sha256:" + strings.Repeat("cd", 32)
	next := spec.Image{Source: "docker.io/library/web", Tag: "1.3", Digest: digest}
	for name, x := range map[string]struct{ compose, override, want, second string }{
		"plain":         {"services:\n  web:\n    image: web:1.2 # keep me\n", "", "services:\n  web:\n    image: web:1.3 # keep me\n", ""},
		"quoted":        {"services: {'web': {image: \"docker.io/library/web:1.2\", init: true}}", "", "services: {'web': {image: \"docker.io/library/web:1.3\", init: true}}", ""},
		"windows":       {"services:\r\n  web:\r\n    image: 'web:1.2'\r\n", "", "services:\r\n  web:\r\n    image: 'web:1.3'\r\n", ""},
		"by its digest": {"services: {web: {image: web:1.2@" + old + "}}", "", "services: {web: {image: web:1.3@" + digest + "}}", ""},
		"a variable":    {"services:\n  web:\n    image: web:${TAG:-1.2}\n", "", "services:\n  web:\n    image: docker.io/library/web:1.3\n", ""},
		"other letters": {"services: {wéb: {init: true}, web: {labels: {näme: x}, image: web:1.2}}", "", "services: {wéb: {init: true}, web: {labels: {näme: x}, image: web:1.3}}", ""},
		"the second file wins": {
			"services: {web: {image: web:1.0}}", `{"services":{"web":{"image":"web:1.2"}}}`,
			"services: {web: {image: web:1.0}}", `{"services":{"web":{"image":"web:1.3"}}}`,
		},
		"the second file has another part": {
			"services: {web: {image: web:1.2}}", `{"services":{"web":{"mem_limit":"1G"}}}`,
			"services: {web: {image: web:1.3}}", `{"services":{"web":{"mem_limit":"1G"}}}`,
		},
	} {
		got, err := SetImages(Files{Compose: []byte(x.compose), Override: []byte(x.override)}, map[string]spec.Image{"web": next})
		if err != nil || string(got.Compose) != x.want || string(got.Override) != x.second {
			t.Errorf("%s: %v\n%s\n%s", name, err, got.Compose, got.Override)
		}
	}
	for _, file := range []string{
		"services: {web: {init: true}}", "x: &i web:1.2\nservices: {web: {image: *i}}", "x: &w {image: web:1.2}\nservices: {web: *w}",
		"services: {web: {image: &i web:1.2}}", "services:\n  web:\n    image: >-\n      web:1.2\n", "a: [", "",
	} {
		if got, err := SetImages(Files{Compose: []byte(file)}, map[string]spec.Image{"web": next}); !errors.Is(err, ErrByHand) {
			t.Errorf("%q became %q, %v", file, got.Compose, err)
		}
	}
	floating := "services: {web: {image: web}}"
	if got, err := SetImages(Files{Compose: []byte(floating)}, map[string]spec.Image{"web": {Source: next.Source, Tag: "latest", Digest: digest}}); err != nil || string(got.Compose) != floating {
		t.Errorf("%q, %v", got.Compose, err)
	}
}
