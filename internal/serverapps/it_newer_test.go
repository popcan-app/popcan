//go:build it

package serverapps

import (
	"encoding/json"
	"errors"
	"flag"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps/compose"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

var (
	shelfApp = flag.String("app", "", "an app of the shelf")
	shelfOut = flag.String("out", "", "the folder for its file with newer images")
)

// TestITShelfNewer writes the file of a checked app with the newest images, and nothing when it has them. The main version
// of a database stays.
func TestITShelfNewer(t *testing.T) {
	s, err := shelf.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	a, ok := s.App(*shelfApp)
	if !ok {
		t.Fatalf("no app %q on the shelf", *shelfApp)
	}
	p, _ := compose.Read(compose.Files{Compose: []byte(a.Compose)}, compose.Vars{Answers: s.Test(a.Name).Answers})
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
	a.Earlier = append([]string{shelf.Sum(a.Compose)}, a.Earlier...)
	about, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	for name, b := range map[string][]byte{"compose.yaml": f.Compose, "app.json": about} {
		if err := os.WriteFile(filepath.Join(*shelfOut, name), b, 0o600); err != nil {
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
