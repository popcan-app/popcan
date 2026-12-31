//go:build it

package serverapps

import (
	"errors"
	"flag"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/serverapps/compose"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

var (
	newerApp = flag.String("app", "", "the server app of a pack")
	newerIn  = flag.String("packs", "", "the folder with packs/")
	newerOut = flag.String("out", "", "the folder for its files with newer images")
)

// TestITShelfNewer writes the next version of a pack with the newest images, and nothing when it has them. The main version
// of a database stays.
func TestITShelfNewer(t *testing.T) {
	packs, err := shelf.FromPacks(os.DirFS(*newerIn))
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(packs, func(p shelf.Packed) bool { return p.App.Name == *newerApp })
	if i < 0 {
		t.Fatalf("no pack has the app %q", *newerApp)
	}
	a := packs[i].App
	from := os.DirFS(filepath.Join(*newerIn, packfile.Folder, a.Name))
	files := map[string][]byte{}
	if err := fs.WalkDir(from, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		files[name], err = fs.ReadFile(from, name)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	p, _ := compose.Read(compose.Files{Compose: []byte(a.Compose), Override: packfile.AllOn(files), Own: packfile.OwnFiles(files)}, compose.Vars{Answers: packs[i].Test.Answers})
	if len(p.Services) == 0 {
		t.Fatal("the file has no plan")
	}
	r, newer, together := NewRegistry(), map[string]spec.Image{}, map[string]string{}
	for _, x := range p.Services {
		tags, err := r.Tags(t.Context(), x.Image)
		if err != nil {
			t.Fatalf("%s: %v", x.Image, err)
		}
		next := x.Image
		next.Digest = ""
		if tag := nextTag(tags, next.Tag, !isDatabase(p, x)); tag != "" {
			next.Tag, together[maker(x.Image)] = tag, tag
		}
		if next.Digest, err = r.Digest(t.Context(), next); err != nil {
			t.Fatalf("%s: %v", next, err)
		}
		if next != x.Image {
			t.Logf("%s: %s, now %s", x.Name, next, x.Image.Tag)
			newer[x.Name] = next
		}
	}
	// Images of one maker under one tag go together. The list of tags of a large one is cut, so its newest may be missing.
	for _, x := range p.Services {
		next, tag := x.Image, together[maker(x.Image)]
		if tag == "" || newer[x.Name].Tag == tag {
			continue
		}
		next.Tag, next.Digest = tag, ""
		if next.Digest, err = r.Digest(t.Context(), next); err != nil {
			t.Fatalf("%s: %v", next, err)
		}
		t.Logf("%s: %s, now %s", x.Name, next, x.Image.Tag)
		newer[x.Name] = next
	}
	if len(newer) == 0 {
		return
	}
	f, err := compose.SetImages(compose.Files{Compose: []byte(a.Compose)}, newer)
	if err != nil {
		t.Fatal(err)
	}
	h, problems := packfile.Parse(a.Name, files[packfile.File])
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	h.Version, h.News = h.Version+1, "It has the newest images."
	packed, err := packfile.Packed(a.Name, map[string][]byte{packfile.ComposeAt(a.Name): f.Compose})
	if err != nil {
		t.Fatal(err)
	}
	maps.Copy(files, packed)
	if files[packfile.File], err = packfile.Write(h); err != nil {
		t.Fatal(err)
	}
	names := map[string]string{}
	for _, x := range packs {
		names[x.App.Name] = x.App.Title
	}
	files[packfile.ReadmeFile] = packfile.Readme(h, files, names)
	for name, b := range files {
		at := filepath.Join(*newerOut, name)
		if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(at, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func maker(i spec.Image) string { return path.Dir(i.Source) + ":" + i.Tag }

// TestITImagesOfTheList asks whether the images of the public list still exist. It fetches none, and a registry that says
// nothing now says nothing about the image.
func TestITImagesOfTheList(t *testing.T) {
	s, err := shelf.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	r, asked := NewRegistry(), map[string]bool{}
	for _, o := range s.Others() {
		if o.Why != "" {
			continue
		}
		file, err := listed(t, s.Source().Files+o.Path)
		if err != nil {
			t.Logf("%s: not asked: %v", o.Name, err)
			continue
		}
		if shelf.Sum(string(file)) != o.Sum {
			t.Errorf("%s: another file than the one that is known", o.Name)
			continue
		}
		_, mend, _ := s.Mend(string(file))
		vars := compose.Vars{Answers: map[string]string{}}
		files := compose.Files{Compose: compose.Visible(file), Override: []byte(mend)}
		p, lines := compose.Read(files, vars)
		for _, name := range spec.Unanswered(lines) {
			vars.Answers[name] = "x"
		}
		if p.App == "" {
			p, lines = compose.Read(files, vars)
		}
		if spec.Blocked(lines) {
			t.Errorf("%s: refused: %v", o.Name, lines)
		}
		for _, x := range p.Services {
			if asked[x.Image.String()] {
				continue
			}
			asked[x.Image.String()] = true
			if x.Image.Tag == "" {
				x.Image.Tag = x.Image.Digest
			}
			x.Image.Digest = ""
			switch _, err := r.Digest(t.Context(), x.Image); {
			case errors.Is(err, ErrNotFound):
				t.Errorf("%s: %s is gone", o.Name, x.Image)
			case err != nil:
				t.Logf("%s: %s: not asked: %v", o.Name, x.Image, err)
			}
		}
	}
	t.Logf("%d images", len(asked))
}

func listed(t *testing.T, at string) ([]byte, error) {
	t.Helper()
	q, err := http.NewRequestWithContext(t.Context(), http.MethodGet, at, http.NoBody)
	if err != nil {
		return nil, err
	}
	res, err := http.DefaultClient.Do(q)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, errors.New(res.Status)
	}
	return io.ReadAll(io.LimitReader(res.Body, 1<<20))
}
