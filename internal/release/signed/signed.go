// Package signed checks who built an image of Popcan before it is fetched, and finds the next release.
package signed

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/popcan-app/popcan/internal/attest"
	"github.com/popcan-app/popcan/internal/release"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

const (
	owner   = "ghcr.io/popcan-app/"
	ownerID = "364925383"
	about   = "https://slsa.dev/provenance/v1"
	mainRef = "refs/heads/main"

	// Server is the image of Popcan itself.
	Server = owner + "popcan"
)

// ErrRefused is an image that nobody of Popcan built, or not for this name. The text says why.
var ErrRefused = errors.New("the signature of the image does not fit")

// ErrOlder is a refusal too: what the registry calls the newest release is older than this one.
var ErrOlder = fmt.Errorf("%w: it is older than the version that runs", ErrRefused)

// builders names the workflow of each image. The numbers are GitHub's: gh api repos/popcan-app/<name> --jq .id
var builders = map[string]attest.Workflow{
	"popcan": {Repo: "popcan-app/popcan", RepoID: "1484310265", OwnerID: ownerID, File: "image.yml"},
	"device": {Repo: "popcan-app/device", RepoID: "1483868922", OwnerID: ownerID, File: "release.yml"},
	"agents": {Repo: "popcan-app/agents", RepoID: "1499844240", OwnerID: ownerID, File: "image.yml"},
	"voice":  {Repo: "popcan-app/voice", RepoID: "1517963297", OwnerID: ownerID, File: "release.yml"},
}

// Registry is where the images and what is signed about them are.
type Registry interface {
	Digest(ctx context.Context, i spec.Image) (string, error)
	Tags(ctx context.Context, i spec.Image) ([]string, error)
	Bundles(ctx context.Context, i spec.Image, about string) ([][]byte, error)
}

// Checker answers for the version that runs.
type Checker struct {
	registry Registry
	version  string
	check    func(raw []byte, source, digest string, by attest.Workflow) (attest.Built, error)
}

func New(r Registry, version string) *Checker {
	return &Checker{registry: r, version: version, check: attest.Check}
}

// Ours says whether an image has a name of Popcan. Every other one is the owner's own choice and is not checked.
func Ours(ref string) bool { return strings.HasPrefix(ref, owner) }

var digestForm = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

func parse(ref string) (i spec.Image, ok bool) {
	i.Source, i.Digest, _ = strings.Cut(ref, "@")
	if at := strings.LastIndexByte(i.Source, ':'); at > strings.LastIndexByte(i.Source, '/') {
		i.Source, i.Tag = i.Source[:at], i.Source[at+1:]
	}
	if i.Tag == "" && i.Digest == "" {
		i.Tag = "latest"
	}
	return i, !strings.Contains(ref, "@") || digestForm.MatchString(i.Digest)
}

// Find names the image that ref means now by its digest, after it checked who built it. An image with another name comes back
// as it is. An error that is no ErrRefused means that the registry did not answer.
func (c *Checker) Find(ctx context.Context, ref string) (string, error) {
	if !Ours(ref) {
		return ref, nil
	}
	i, ok := parse(ref)
	if !ok {
		return "", fmt.Errorf("%w: it has no such name", ErrRefused)
	}
	if i.Source == Server && i.Tag == "latest" && i.Digest == "" {
		next, err := c.Next(ctx)
		if err != nil {
			return "", err
		}
		return Server + "@" + next.Digest, nil
	}
	if i.Digest == "" {
		var err error
		if i.Digest, err = c.registry.Digest(ctx, spec.Image{Source: i.Source, Tag: i.Tag}); err != nil {
			return "", err
		}
		if !digestForm.MatchString(i.Digest) {
			return "", fmt.Errorf("%w: it has no digest", ErrRefused)
		}
	}
	if _, err := c.built(ctx, i); err != nil {
		return "", err
	}
	return i.Source + "@" + i.Digest, nil
}

func (c *Checker) built(ctx context.Context, i spec.Image) (attest.Built, error) {
	by, ok := builders[strings.TrimPrefix(i.Source, owner)]
	if !ok {
		return attest.Built{}, fmt.Errorf("%w: Popcan has no such image", ErrRefused)
	}
	all, err := c.registry.Bundles(ctx, spec.Image{Source: i.Source, Digest: i.Digest}, about)
	if err != nil {
		return attest.Built{}, err
	}
	why := fmt.Errorf("%w: nobody signed it, or not yet", ErrRefused)
	for _, raw := range all {
		b, err := c.check(raw, i.Source, i.Digest, by)
		if err != nil {
			why = fmt.Errorf("%w: %s", ErrRefused, strings.TrimPrefix(err.Error(), attest.ErrRefused.Error()+": "))
			continue
		}
		if fits(i.Tag, b) {
			return b, nil
		}
		why = fmt.Errorf("%w: it was built from %s", ErrRefused, b.Ref)
	}
	return attest.Built{}, why
}

var commit = regexp.MustCompile(`^[0-9a-f]{40}$`)

// fits says whether an image built from there may have this tag. Without it an older image could be passed off as a release.
func fits(tag string, b attest.Built) bool {
	version, tagged := strings.CutPrefix(b.Ref, "refs/tags/v")
	tagged = tagged && release.Is(version)
	switch {
	case b.Ref != mainRef && !tagged:
		return false
	case tag == "main":
		return b.Ref == mainRef
	case commit.MatchString(tag):
		return b.Commit == tag
	case release.Is(tag):
		return tagged && version == tag
	}
	return true
}

// Release is a release that was found and checked.
type Release struct {
	Version string
	Digest  string
}

// Next is the newest release, which may be the one that runs. A candidate is never taken.
func (c *Checker) Next(ctx context.Context) (Release, error) {
	tags, err := c.registry.Tags(ctx, spec.Image{Source: Server})
	if err != nil {
		return Release{}, err
	}
	var out Release
	for _, t := range tags {
		if release.Final(t) && (out.Version == "" || release.Newer(t, out.Version)) {
			out.Version = t
		}
	}
	if out.Version == "" {
		return Release{}, ErrNone
	}
	if release.Newer(c.version, out.Version) {
		return Release{}, ErrOlder
	}
	if out.Digest, err = c.registry.Digest(ctx, spec.Image{Source: Server, Tag: out.Version}); err != nil {
		return Release{}, err
	}
	if _, err := c.built(ctx, spec.Image{Source: Server, Tag: out.Version, Digest: out.Digest}); err != nil {
		return Release{}, err
	}
	return out, nil
}

// ErrNone says that Popcan has no release yet.
var ErrNone = errors.New("there is no release yet")
