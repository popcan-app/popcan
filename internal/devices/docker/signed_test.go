package docker

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/devices"
)

func TestOnlyACheckedImageIsFetched(t *testing.T) {
	t.Parallel()
	const tag, repo = "ghcr.io/popcan-app/device:16", "ghcr.io/popcan-app/device"
	pinned := repo + "@sha256:" + strings.Repeat("a", 64)
	for name, c := range map[string]struct {
		ref, found string
		err, want  error
		pulled     string
	}{
		"a tag":              {tag, pinned, nil, nil, pinned},
		"a digest":           {pinned, pinned, nil, nil, pinned},
		"one of the owner":   {"localhost/device:mine", "localhost/device:mine", nil, nil, "localhost/device:mine"},
		"a false signature":  {tag, "", devices.ErrUnsigned, devices.ErrUnsigned, ""},
		"a registry is away": {tag, "", errors.New("no route"), devices.ErrDownload, ""},
	} {
		f, hs := startFake(t)
		asked := ""
		p := provider(hs.URL, func(cfg *Config) {
			cfg.Image = c.ref
			cfg.Find = func(_ context.Context, ref string) (string, error) {
				asked = ref
				return c.found, c.err
			}
		})
		if err := p.FetchImage(t.Context(), nil); !errors.Is(err, c.want) || errors.Is(err, devices.ErrDownload) != (c.want == devices.ErrDownload) { //nolint:errorlint // the very one
			t.Errorf("%s: %v", name, err)
		}
		f.mu.Lock()
		if asked != c.ref || c.pulled == "" && slices.Contains(f.requests, "POST /images/create") || c.pulled != "" && !f.images[c.pulled] {
			t.Errorf("%s: asked for %q, has %v", name, asked, f.images)
		}
		f.mu.Unlock()
		if has, err := p.HasImage(t.Context()); err != nil || has != (c.pulled != "") {
			t.Errorf("%s: the image has its name: %v %v", name, has, err)
		}
	}
}
