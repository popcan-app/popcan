package app

import (
	"context"
	"errors"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

type someTags struct {
	tags []string
	err  error
}

func (s someTags) Tags(context.Context, spec.Image) ([]string, error) { return s.tags, s.err }

func (s someTags) Digest(_ context.Context, i spec.Image) (string, error) {
	return "sha256:of-" + i.Tag, nil
}

func TestTheNewestVoiceIsAVersionByItsDigest(t *testing.T) {
	v, image, err := voiceReleases{someTags{tags: []string{"latest", "1.2.0", "1.10.0", "v2.0.0", "2.0.0-rc.1", "main"}}}.Newest(t.Context())
	if err != nil || v != "1.10.0" || image != "ghcr.io/popcan-app/voice@sha256:of-1.10.0" {
		t.Fatal(v, image, err)
	}
	if _, _, err := (voiceReleases{someTags{tags: []string{"latest"}}}).Newest(t.Context()); err == nil {
		t.Fatal("a tag that is no version was taken")
	}
	if _, _, err := (voiceReleases{someTags{err: errors.New("offline")}}).Newest(t.Context()); err == nil {
		t.Fatal("no error")
	}
}
