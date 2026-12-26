package serverapps

import (
	"context"
	"encoding/json"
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
	ask, err := g.of(i.Source)
	if err != nil {
		return "", err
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
			return "", err
		}
		if at := notesOf(m.Annotations); at != "" {
			return at, nil
		}
		if n := slices.IndexFunc(m.Manifests, func(x platform) bool { return x.Platform.OS == "linux" }); n >= 0 && digestForm.MatchString(m.Manifests[n].Digest) {
			digest = m.Manifests[n].Digest
			continue
		}
		if !digestForm.MatchString(m.Config.Digest) {
			return "", nil
		}
		var c struct {
			Config struct {
				Labels map[string]string `json:"Labels"`
			} `json:"config"`
		}
		if err := read("/blobs/"+m.Config.Digest, &c); err != nil {
			return "", err
		}
		return notesOf(c.Config.Labels), nil
	}
	return "", nil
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
