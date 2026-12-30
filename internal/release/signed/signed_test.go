package signed

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/attest"
	"github.com/popcan-app/popcan/internal/release"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

var errAway = errors.New("away")

type shelf struct {
	tags    map[string]string
	bundles map[string][]string
	away    bool
}

func (s shelf) Digest(_ context.Context, i spec.Image) (string, error) {
	if s.away {
		return "", errAway
	}
	return s.tags[i.Source+":"+i.Tag], nil
}

func (s shelf) Tags(_ context.Context, i spec.Image) (out []string, _ error) {
	if s.away {
		return nil, errAway
	}
	for t := range s.tags {
		if name, tag, _ := strings.Cut(t, ":"); name == i.Source {
			out = append(out, tag)
		}
	}
	return out, nil
}

func (s shelf) Bundles(_ context.Context, i spec.Image, kind string) (out [][]byte, _ error) {
	if kind != about {
		return nil, errAway
	}
	for _, b := range s.bundles[i.Digest] {
		out = append(out, []byte(b))
	}
	return out, nil
}

func sum(s string) string { return "sha256:" + strings.Repeat(s, 64) }

// said stands for the attestations of a release, which do not exist yet: "ref commit".
func said(raw []byte, _, _ string, _ attest.Workflow) (attest.Built, error) {
	ref, commit, ok := strings.Cut(string(raw), " ")
	if !ok {
		return attest.Built{}, attest.ErrRefused
	}
	return attest.Built{Ref: ref, Commit: commit}, nil
}

const recorded = owner + "device@sha256:7d10aed6f6b159e56849096da3ed4bb1d446e15f1ef7f4fc4534ebe7d19c1d13"

func TestARealImageIsFoundByItsTag(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile("../../attest/testdata/device.json")
	if err != nil {
		t.Fatal(err)
	}
	s := shelf{tags: map[string]string{owner + "device:16": strings.TrimPrefix(recorded, owner+"device@")}, bundles: map[string][]string{}}
	for _, digest := range s.tags {
		s.bundles[digest] = []string{"{}", string(b)}
	}
	for _, ref := range []string{owner + "device:16", recorded, owner + "device:16@" + s.tags[owner+"device:16"]} {
		if got, err := New(s, "dev").Find(t.Context(), ref); err != nil || got != recorded {
			t.Errorf("%s: %q %v", ref, got, err)
		}
	}
	if got, err := New(s, "dev").Find(t.Context(), strings.Replace(recorded, "device", "voice", 1)); !errors.Is(err, ErrRefused) || got != "" {
		t.Errorf("another name: %q %v", got, err)
	}
}

func TestATagSaysWhereItWasBuilt(t *testing.T) {
	t.Parallel()
	made := strings.Repeat("ab", 20)
	for _, c := range []struct {
		tag, ref string
		want     bool
	}{
		{"main", mainRef, true},
		{"main", "refs/tags/v1.0.0", false},
		{"1.0.0", "refs/tags/v1.0.0", true},
		{"1.0.0", "refs/tags/v1.0.0-rc.1", false},
		{"1.0.0", "refs/tags/v0.9.0", false},
		{"1.0.0", mainRef, false},
		{"1.0.0-rc.1", "refs/tags/v1.0.0-rc.1", true},
		{"1.0", "refs/tags/v1.0.0", true},
		{"16", mainRef, true},
		{"16", "refs/heads/trial", false},
		{"16", "refs/pull/7/merge", false},
		{"16", "refs/tags/trial", false},
		{made, mainRef, true},
		{strings.Repeat("cd", 20), mainRef, false},
	} {
		s := shelf{tags: map[string]string{Server + ":" + c.tag: sum("a")}, bundles: map[string][]string{sum("a"): {c.ref + " " + made}}}
		k := New(s, "dev")
		k.check = said
		got, err := k.Find(t.Context(), Server+":"+c.tag)
		if c.want && (err != nil || got != Server+"@"+sum("a")) || !c.want && !errors.Is(err, ErrRefused) {
			t.Errorf("%s from %s: %q %v", c.tag, c.ref, got, err)
		}
	}
}

func TestTheNextRelease(t *testing.T) {
	t.Parallel()
	tag := func(v string) string { return "refs/tags/v" + v + " x" }
	s := shelf{
		tags: map[string]string{
			Server + ":main": sum("0"), Server + ":0.1.0": sum("1"), Server + ":0.2.0": sum("2"), Server + ":0.10.0": sum("3"), Server + ":0.11.0-rc.1": sum("4"), Server + ":latest": sum("1"),
		},
		bundles: map[string][]string{sum("1"): {tag("0.1.0")}, sum("3"): {tag("0.10.0")}},
	}
	find := func(s shelf, version string) (string, error) {
		k := New(s, version)
		k.check = said
		return k.Find(t.Context(), Server+":latest")
	}
	for _, runs := range []string{"dev", "main-0123456789ab", "0.1.0", "0.10.0-rc.2", "0.10.0"} {
		if got, err := find(s, runs); err != nil || got != Server+"@"+sum("3") {
			t.Errorf("%s: %q %v", runs, got, err)
		}
	}
	if got, err := find(s, "0.11.0-rc.1"); !errors.Is(err, ErrOlder) || !errors.Is(err, ErrRefused) {
		t.Errorf("a step back: %q %v", got, err)
	}
	s.tags[Server+":0.12.0"] = sum("1")
	if got, err := find(s, "0.10.0"); !errors.Is(err, ErrRefused) {
		t.Errorf("an old release under a new name: %q %v", got, err)
	}
	if _, err := find(shelf{tags: map[string]string{Server + ":main": sum("0")}}, "dev"); !errors.Is(err, ErrNone) || errors.Is(err, ErrRefused) {
		t.Errorf("no release: %v", err)
	}
}

func TestWhatIsNotFetched(t *testing.T) {
	t.Parallel()
	s := shelf{tags: map[string]string{Server + ":main": sum("a"), owner + "device:16": "junk"}, bundles: map[string][]string{sum("a"): {"junk"}}}
	for _, ref := range []string{Server + ":main", Server + "@" + sum("b"), Server + "@sha256:12", Server + "@", owner + "device:16", owner + "nothing@" + sum("a"), owner + "popcan/more@" + sum("a")} {
		if got, err := New(s, "dev").Find(t.Context(), ref); !errors.Is(err, ErrRefused) || got != "" {
			t.Errorf("%s: %q %v", ref, got, err)
		}
	}
	if _, err := New(shelf{away: true}, "dev").Find(t.Context(), Server+":main"); !errors.Is(err, errAway) || errors.Is(err, ErrRefused) {
		t.Errorf("a registry that is away: %v", err)
	}
}

func TestAnImageOfTheOwnerIsNotChecked(t *testing.T) {
	t.Parallel()
	for _, ref := range []string{"localhost/device:mine", "example.com/popcan-app/device:16", "docker.io/library/alpine:3", "ghcr.io/somebody/popcan:main", "sha256:" + strings.Repeat("a", 64)} {
		if got, err := New(shelf{away: true}, "dev").Find(t.Context(), ref); err != nil || got != ref {
			t.Errorf("%s: %q %v", ref, got, err)
		}
	}
}

func TestEveryPartOfAReleaseHasABuilder(t *testing.T) {
	t.Parallel()
	b, err := json.Marshal(release.Tested)
	if err != nil {
		t.Fatal(err)
	}
	var list map[string]any
	if err := json.Unmarshal(b, &list); err != nil {
		t.Fatal(err)
	}
	for name, v := range list {
		ref, ok := v.(string)
		if !ok {
			continue
		}
		i, ok := parse(ref)
		if _, known := builders[strings.TrimPrefix(i.Source, owner)]; !ok || !known {
			t.Errorf("%s: %s", name, ref)
		}
	}
}
