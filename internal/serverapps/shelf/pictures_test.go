package shelf_test

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"golang.org/x/image/webp"

	"github.com/popcan-app/popcan/internal/serverapps/shelf"
)

const (
	mostIcon  = 24 << 10
	mostIcons = 2 << 20
)

func TestTheIconsAreOursAndSmall(t *testing.T) {
	t.Parallel()
	s := did[*shelf.Shelf](t)(shelf.Embedded())
	known, total := map[string]bool{}, 0
	about := map[string]shelf.Icon{}
	if err := json.Unmarshal(did[[]byte](t)(os.ReadFile(shelf.IconsFile)), &about); err != nil {
		t.Fatal(err)
	}
	apps := []string{}
	for _, a := range s.Apps() {
		apps = append(apps, a.Name)
	}
	for _, o := range s.Offered() {
		apps = append(apps, o.Name)
	}
	for _, app := range apps {
		known[app+".webp"] = true
		b, ok := s.Icon(app)
		c, err := webp.DecodeConfig(bytes.NewReader(b))
		if i := about[app]; !ok || err != nil || c.Width != shelf.IconSide || c.Height != shelf.IconSide || len(b) > mostIcon || shelf.Sum(string(b)) != i.Sum || i.From == "" || i.Licence == "" {
			t.Errorf("%s: %d bytes, %dx%d, %v", app, len(b), c.Width, c.Height, err)
		}
		total += len(b)
	}
	for _, f := range did[[]os.DirEntry](t)(os.ReadDir("icons")) {
		if !known[f.Name()] {
			t.Errorf("%s belongs to no app", f.Name())
		}
	}
	if total > mostIcons || len(about) != len(known) {
		t.Errorf("%d bytes of %d icons, %d are known", total, len(about), len(known))
	}
}

func did[T any](t *testing.T) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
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
