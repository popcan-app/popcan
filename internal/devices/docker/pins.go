package docker

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// pinRepo names the images Popcan pulls by digest. Those have no tag, and image prune takes images without one. install.sh makes the same names.
const pinRepo = "localhost/popcan/pinned"

type imageInfo struct {
	ID          string   `json:"Id"`
	RepoTags    []string `json:"RepoTags"`
	RepoDigests []string `json:"RepoDigests"`
}

func pinTag(ref string) string {
	_, digest, _ := strings.Cut(ref, "@sha256:")
	if len(digest) < 16 {
		return ""
	}
	return digest[:16]
}

func pinned(tag string) bool { return strings.HasPrefix(tag, pinRepo+":") }

func (p *Provider) pin(ctx context.Context, e *engine, ref string, has []string) {
	tag := pinTag(ref)
	if tag == "" || slices.Contains(has, pinRepo+":"+tag) {
		return
	}
	if err := e.do(ctx, http.MethodPost, "/images/"+ref+"/tag", url.Values{"repo": {pinRepo}, "tag": {tag}}, nil, nil); err != nil {
		c, _ := p.config(ctx)
		c.Log.Debug("image not pinned", "err", mapErr(err))
	}
}

// onlyAgents tells an image of skills or of agents' commands that nobody gave a name. Podman lists digests among the tags.
func (i imageInfo) onlyAgents() bool {
	named := func(tag string) bool { return !strings.Contains(tag, "@") && !strings.HasPrefix(tag, "<none>") }
	return !slices.ContainsFunc(i.RepoTags, named) &&
		slices.ContainsFunc(i.RepoDigests, func(d string) bool { return strings.HasPrefix(d, agentsRepo+"@") })
}

// KeepImages pins those of refs that are here and removes the images Popcan pinned before that are not among them.
func (p *Provider) KeepImages(ctx context.Context, refs []string) error {
	_, e := p.config(ctx)
	keep := map[string]bool{}
	for _, ref := range refs {
		if !validImageRef(ref) {
			continue
		}
		var img imageInfo
		err := e.do(ctx, http.MethodGet, "/images/"+ref+"/json", nil, nil, &img)
		if errors.Is(err, errMissing) {
			continue
		}
		if err != nil {
			return mapErr(err)
		}
		p.pin(ctx, e, ref, img.RepoTags)
		keep[imageKey(img.ID)] = true
	}
	var all []imageInfo
	if err := e.do(ctx, http.MethodGet, "/images/json", nil, nil, &all); err != nil {
		return mapErr(err)
	}
	for _, img := range all {
		if !keep[imageKey(img.ID)] && (slices.ContainsFunc(img.RepoTags, pinned) || img.onlyAgents()) {
			_ = dropImage(ctx, e, img.ID)
		}
	}
	return nil
}
