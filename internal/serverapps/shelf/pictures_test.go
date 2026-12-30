package shelf_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/image/webp"

	"github.com/popcan-app/popcan/internal/serverapps/shelf"
)

const (
	mostIcon     = 24 << 10
	mostPicture  = 128 << 10
	mostPictures = 9 << 20
)

func TestThePicturesAreOursAndSmall(t *testing.T) {
	t.Parallel()
	s, err := shelf.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	apps := []string{}
	for _, a := range s.Apps() {
		apps = append(apps, a.Name)
	}
	for _, o := range s.Offered() {
		apps = append(apps, o.Name)
	}
	known, total := map[string]bool{}, 0
	holds := func(at string, p shelf.Picture, most int) {
		t.Helper()
		known[at] = true
		b, err := os.ReadFile(at)
		if err != nil {
			t.Error(err)
			return
		}
		c, err := webp.DecodeConfig(bytes.NewReader(b))
		if err != nil || c.Width != p.Width || c.Height != p.Height || c.Width > shelf.PictureWidth || c.Height > shelf.PictureHeight || len(b) > most || shelf.Sum(string(b)) != p.Sum || p.From == "" || p.Licence == "" {
			t.Errorf("%s: %d bytes, %dx%d, %v", at, len(b), c.Width, c.Height, err)
		}
		total += len(b)
	}
	for _, app := range apps {
		p := s.Pictures(app)
		if p.Icon == nil {
			t.Errorf("%s has no icon", app)
			continue
		}
		holds(shelf.IconAt(app), *p.Icon, mostIcon)
		if b, ok := s.Icon(app); !ok || shelf.Sum(string(b)) != p.Icon.Sum {
			t.Errorf("%s: another icon in the binary", app)
		}
		for i, x := range p.Pictures {
			holds(shelf.PictureAt(app, i+1), x, mostPicture)
		}
	}
	for _, dir := range []string{"icons", "pictures"} {
		all, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range all {
			if at := filepath.ToSlash(filepath.Join(dir, f.Name())); !known[at] {
				t.Errorf("%s belongs to no app", at)
			}
		}
	}
	if total > mostPictures {
		t.Errorf("%d bytes of pictures", total)
	}
}

func TestTheOfferedFilesAreThoseOfTheList(t *testing.T) {
	t.Parallel()
	s, err := shelf.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range s.Offered() {
		file, _, err := s.Listed(o.Name)
		if err != nil {
			t.Error(err)
			continue
		}
		if o.Text == "" || len(o.Words) == 0 || !strings.HasSuffix(o.Text, ".") || strings.Contains(strings.Join(strings.Fields(file), " "), o.Text) {
			t.Errorf("%s: its sentence is missing or that of the list: %q", o.Name, o.Text)
		}
	}
	for _, name := range []string{"adguard-home", "nobody"} {
		if _, _, err := s.Listed(name); err == nil {
			t.Errorf("%s is given out", name)
		}
	}
}
