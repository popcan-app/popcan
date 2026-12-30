package serverapps

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

const (
	bundleType    = "application/vnd.dev.sigstore.bundle.v0.3+json"
	bundleAbout   = "dev.sigstore.bundle.predicateType"
	maxBundles    = 8
	maxBundleSize = 1 << 20
)

type described struct {
	Digest      string            `json:"digest"`
	MediaType   string            `json:"mediaType"`
	Artifact    string            `json:"artifactType"`
	Annotations map[string]string `json:"annotations"`
}

// Bundles are the signed statements of that kind about an image by digest, as Sigstore wrote them. Nothing in them is checked here.
// The newest come first.
func (g *Registry) Bundles(ctx context.Context, i spec.Image, about string) ([][]byte, error) {
	if !digestForm.MatchString(i.Digest) {
		return nil, ErrNotFound
	}
	ask, err := g.of(i.Source)
	if err != nil {
		return nil, err
	}
	read := func(at string, most int64) ([]byte, error) {
		res, err := ask(ctx, http.MethodGet, at, most+1)
		if err == nil {
			err = res.refused()
		}
		if err == nil && int64(len(res.body)) > most {
			err = run.ErrRegistry
		}
		return res.body, err
	}
	// ghcr.io has no list of referrers, so what was pushed there stands under a tag made of the digest.
	var all []described
	for _, at := range []string{"/referrers/" + i.Digest, "/manifests/" + strings.Replace(i.Digest, ":", "-", 1)} {
		b, err := read(at, maxManifest)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		var list struct {
			Manifests []described `json:"manifests"`
		}
		if json.Unmarshal(b, &list) != nil {
			return nil, run.ErrRegistry
		}
		all = append(all, list.Manifests...)
	}
	out, seen := [][]byte{}, map[string]bool{}
	for n := len(all) - 1; n >= 0 && len(out) < maxBundles; n-- {
		m := all[n]
		if m.Artifact != bundleType || m.Annotations[bundleAbout] != about || !digestForm.MatchString(m.Digest) || seen[m.Digest] {
			continue
		}
		seen[m.Digest] = true
		b, err := read("/manifests/"+m.Digest, maxManifest)
		if err != nil {
			return nil, err
		}
		var one struct {
			Layers []described `json:"layers"`
		}
		if json.Unmarshal(b, &one) != nil || len(one.Layers) != 1 || one.Layers[0].MediaType != bundleType || !digestForm.MatchString(one.Layers[0].Digest) {
			continue
		}
		if b, err = read("/blobs/"+one.Layers[0].Digest, maxBundleSize); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, nil
}
