package serverapps

import (
	"context"
	"encoding/json"
	"maps"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// nextPage is the query of the page that follows. The address before it is not used.
var nextPage = regexp.MustCompile(`^<[^?>]*\?([^>]+)>; *rel="?next"?`)

const (
	maxTagPages = 50
	maxNotes    = 500

	sourceLabel = "org.opencontainers.image.source"
	urlLabel    = "org.opencontainers.image.url"
)

// forges have the notes of a project below its own address.
var forges = []string{"github.com", "codeberg.org"}

// Tags goes on from page to page. A list with no end is cut.
func (g *Registry) Tags(ctx context.Context, i spec.Image) ([]string, error) {
	ask, err := g.of(i.Source)
	if err != nil {
		return nil, err
	}
	out, query := []string{}, "n=1000"
	for range maxTagPages {
		res, err := ask(ctx, http.MethodGet, "/tags/list?"+query, maxManifest)
		if err == nil {
			err = res.refused()
		}
		if err != nil {
			return nil, err
		}
		var page struct {
			Tags []string `json:"tags"`
		}
		if json.Unmarshal(res.body, &page) != nil {
			return nil, run.ErrRegistry
		}
		out = append(out, page.Tags...)
		next := nextPage.FindStringSubmatch(res.head.Get("Link"))
		if len(page.Tags) == 0 || next == nil || next[1] == query {
			break
		}
		query = next[1]
	}
	return out, nil
}

type platform struct {
	Digest   string `json:"digest"`
	Platform struct {
		OS string `json:"os"`
	} `json:"platform"`
}

type manifest struct {
	Annotations map[string]string `json:"annotations"`
	Manifests   []platform        `json:"manifests"`
	Config      struct {
		Digest string `json:"digest"`
	} `json:"config"`
}

// Notes reads where an image says it comes from. The maker of the image wrote that.
func (g *Registry) Notes(ctx context.Context, i spec.Image) (string, error) {
	c, said, err := g.config(ctx, i, notesOf)
	if err != nil || said != "" {
		return said, err
	}
	return notesOf(c.Labels), nil
}

const maxVolumes = 1000

func (g *Registry) Volumes(ctx context.Context, i spec.Image) ([]string, error) {
	g.mu.Lock()
	out, ok := g.volumes[i.Digest]
	g.mu.Unlock()
	if ok {
		return out, nil
	}
	c, _, err := g.config(ctx, i, func(map[string]string) string { return "" })
	if err != nil {
		return nil, err
	}
	out = slices.Sorted(maps.Keys(c.Volumes))
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.volumes) >= maxVolumes {
		clear(g.volumes)
	}
	g.volumes[i.Digest] = out
	return out, nil
}

type imageSays struct {
	Labels  map[string]string   `json:"Labels"`
	Volumes map[string]struct{} `json:"Volumes"`
}

// config is what an image says about itself, or what enough finds in the notes on the way there.
func (g *Registry) config(ctx context.Context, i spec.Image, enough func(map[string]string) string) (says imageSays, said string, _ error) {
	ask, err := g.of(i.Source)
	if err != nil {
		return says, "", err
	}
	read := func(at string, into any) error {
		res, err := ask(ctx, http.MethodGet, at, maxManifest)
		if err == nil {
			err = res.refused()
		}
		if err == nil && json.Unmarshal(res.body, into) != nil {
			err = run.ErrRegistry
		}
		return err
	}
	digest := i.Digest
	for range 2 {
		var m manifest
		if err := read("/manifests/"+digest, &m); err != nil {
			return says, "", err
		}
		if at := enough(m.Annotations); at != "" {
			return says, at, nil
		}
		if n := slices.IndexFunc(m.Manifests, func(x platform) bool { return x.Platform.OS == "linux" }); n >= 0 && digestForm.MatchString(m.Manifests[n].Digest) {
			digest = m.Manifests[n].Digest
			continue
		}
		if !digestForm.MatchString(m.Config.Digest) {
			return says, "", nil
		}
		var c struct {
			Config imageSays `json:"config"`
		}
		err := read("/blobs/"+m.Config.Digest, &c)
		return c.Config, "", err
	}
	return says, "", nil
}

func notesOf(labels map[string]string) string {
	for _, name := range []string{sourceLabel, urlLabel} {
		if at := notesAt(labels[name]); at != "" {
			return at
		}
	}
	return ""
}

func notesAt(said string) string {
	u, err := url.Parse(said)
	if err != nil || len(said) > maxNotes || u.Scheme != "https" || u.User != nil || u.Port() != "" || !strings.Contains(u.Host, ".") || net.ParseIP(u.Hostname()) != nil {
		return ""
	}
	u.RawQuery, u.Fragment = "", ""
	if parts := strings.Split(strings.Trim(u.Path, "/"), "/"); slices.Contains(forges, strings.ToLower(u.Host)) && len(parts) >= 2 {
		u.Path = "/" + parts[0] + "/" + strings.TrimSuffix(parts[1], ".git") + "/releases"
		u.RawPath = ""
	}
	return u.String()
}
