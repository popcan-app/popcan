package docker

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/settings"
)

func digestRef(repo, c string) string { return repo + "@sha256:" + strings.Repeat(c, 64) }

func (f *fakeEngine) have(ref, id string) {
	f.locked(func() { f.images[ref], f.images[id], f.imageIDs[ref] = true, true, id })
}

func (f *fakeEngine) has(ref string) (ok bool) {
	f.locked(func() { _, ok = f.image(ref) })
	return ok
}

func pull(t *testing.T, p *Provider, ref string) {
	t.Helper()
	_, e := p.config(t.Context())
	if err := p.ensureImage(t.Context(), e, ref); err != nil {
		t.Fatal(err)
	}
}

func TestPruneSparesWhatPopcanPinned(t *testing.T) {
	for name, here := range map[string]bool{"pulled now": false, "here from before": true} {
		t.Run(name, func(t *testing.T) {
			f, hs := startFake(t)
			p := provider(hs.URL, nil)
			runner := digestRef(agentsRepo, "a")
			if here {
				f.have(runner, "sha256:runner")
			}
			pull(t, p, runner)
			f.locked(f.prune)
			if !f.has(runner) {
				t.Fatal("the image skills run in went with image prune")
			}
			f.locked(func() { f.requests = nil })
			pull(t, p, runner)
			if slices.ContainsFunc(f.requests, func(r string) bool { return strings.HasPrefix(r, "POST ") }) {
				t.Fatal("pulled or tagged again", f.requests)
			}
		})
	}
}

func TestTagsAreLeftToTheirRegistry(t *testing.T) {
	f, hs := startFake(t)
	pull(t, provider(hs.URL, nil), "example.test/device:16")
	if slices.ContainsFunc(f.requests, func(r string) bool { return strings.HasSuffix(r, "/tag") }) {
		t.Fatal(f.requests)
	}
}

func TestKeepImages(t *testing.T) {
	f, hs := startFake(t)
	p := provider(hs.URL, nil)
	runner, shell, node := digestRef(agentsRepo, "a"), digestRef(agentsRepo, "b"), digestRef("node:22", "c")
	oldRunner, oldStray, used := digestRef(agentsRepo, "d"), digestRef(agentsRepo, "e"), digestRef(agentsRepo, "f")
	pull(t, p, oldRunner)
	pull(t, p, node)
	f.have(runner, "sha256:runner")
	f.have(shell, "sha256:shell")
	f.have(oldStray, "sha256:stray")
	f.have(used, "sha256:used")
	f.have("example.test/owner:1", "sha256:owner")
	f.have(digestRef("example.test/owner", "1"), "sha256:owners")
	f.have(digestRef(agentsRepo, "2"), "sha256:named")
	f.have("example.test/named:1", "sha256:named")
	f.locked(func() { f.containers["run"] = &fakeContainer{Name: "run", Image: "sha256:used"} })

	missing := digestRef(agentsRepo, "9")
	if err := p.KeepImages(t.Context(), []string{runner, shell, "", missing}); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(f.requests, "POST /images/create") && f.has(missing) {
		t.Fatal("keeping an image must not download it")
	}
	f.locked(func() {
		for _, id := range []string{"sha256:runner", "sha256:shell"} {
			if tags, _ := f.names(id); len(tags) != 1 || !pinned(tags[0]) {
				t.Errorf("%s has %v", id, tags)
			}
		}
	})
	for ref, want := range map[string]bool{
		runner: true, shell: true, node: false, oldRunner: false, oldStray: false, used: true,
		"example.test/owner:1": true, digestRef("example.test/owner", "1"): true, "example.test/named:1": true,
	} {
		if f.has(ref) != want {
			t.Errorf("%s here: %v, want %v", ref, !want, want)
		}
	}
}

func TestKeepImagesRemovesNothingWhenTheEngineIsAway(t *testing.T) {
	p := New(func(context.Context) Config { return Config{Socket: "http://127.0.0.1:1"} }, nil)
	if err := p.KeepImages(t.Context(), []string{settings.AgentsImage}); err == nil {
		t.Fatal("no error")
	}
}

func TestAReplacedSidecarTakesOnlyItsOwnImage(t *testing.T) {
	f, p := outdated(t, false, nil)
	was := f.containers["popcan-dold-sidecar"].Image
	f.retag(sidecarTag, newSidecar)
	owners := digestRef("example.test/owner", "1")
	f.have(owners, "sha256:owners")
	if err := p.Start(t.Context(), "dold"); err != nil {
		t.Fatal(err)
	}
	if f.has(was) || !f.has(owners) {
		t.Fatalf("old sidecar image here: %v, the owner's: %v", f.has(was), f.has(owners))
	}
	if slices.Contains(f.requests, "POST /images/prune") {
		t.Fatal("the server prunes every image without a tag")
	}
}

func TestADeviceImagePinnedByDigestCanGo(t *testing.T) {
	f, hs := startFake(t)
	p := provider(hs.URL, nil)
	ref := digestRef("example.test/device", "a")
	pull(t, p, ref)
	id, _ := f.image(ref)
	var r devices.ImageRemover = p
	if err := r.RemoveImage(t.Context(), id); err != nil || f.has(ref) {
		t.Fatal(err, f.has(ref))
	}
}
