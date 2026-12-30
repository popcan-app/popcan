package shelf_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	"golang.org/x/image/webp"

	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/serverapps/shelf/shelftest"
)

const (
	mostIcon  = 24 << 10
	mostIcons = 2 << 20
	mostOwn   = 6 << 20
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

func TestOurPicturesAreThoseOfCheckedApps(t *testing.T) {
	t.Parallel()
	s := did[*shelf.Shelf](t)(shelf.Embedded())
	known, total := map[string]bool{}, 0
	for _, a := range s.Apps() {
		for n := range s.Pictures(a.Name) {
			b, ok := s.Picture(a.Name, n+1)
			if !ok {
				t.Error(a.Name, n)
			}
			known[a.Name+"/"+strconv.Itoa(n+1)+".webp"] = true
			total += len(b)
		}
	}
	err := fs.WalkDir(os.DirFS("own"), ".", func(at string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && at != "README.md" && !known[at] {
			t.Errorf("%s is shown nowhere", at)
		}
		return err
	})
	if err != nil || total > mostOwn {
		t.Error(total, err)
	}
}

func TestAMissingPictureIsNoFault(t *testing.T) {
	t.Parallel()
	from := shelftest.Files(t, nil)
	one := from["own/demo/1.webp"]
	for name, x := range map[string]struct {
		files map[string]*fstest.MapFile
		want  int
	}{
		"none":        {nil, 0},
		"one":         {map[string]*fstest.MapFile{"1": one}, 1},
		"a gap":       {map[string]*fstest.MapFile{"1": one, "3": one}, 1},
		"three":       {map[string]*fstest.MapFile{"1": one, "2": one, "3": one, "4": one}, 3},
		"no picture":  {map[string]*fstest.MapFile{"1": {Data: []byte("<svg/>")}}, -1},
		"a large one": {map[string]*fstest.MapFile{"1": {Data: append(bytes.Clone(one.Data), make([]byte, shelf.PictureBytes)...)}}, -1},
	} {
		with := maps.Clone(from)
		delete(with, "own/demo/1.webp")
		for n, file := range x.files {
			with["own/demo/"+n+".webp"] = file
		}
		s, err := shelf.Load(with)
		if x.want < 0 {
			if !errors.Is(err, shelf.ErrShelf) {
				t.Error(name, err)
			}
			continue
		}
		if err != nil {
			t.Error(name, err)
			continue
		}
		if got := s.Pictures("demo"); len(got) != x.want {
			t.Error(name, got)
		}
		if _, ok := s.Picture("demo", x.want+1); ok {
			t.Error(name, "one more")
		}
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
