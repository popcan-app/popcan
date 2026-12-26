package shelf_test

import (
	"crypto/rand"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

var kinds = []string{
	"photos", "films", "files", "documents", "audiobooks", "books", "music", "notes", "news", "bookmarks", "passwords",
	"people", "money", "downloads", "games", "ai", "home", "network", "work",
}

func TestTheListIsTheOneThatIsRead(t *testing.T) {
	t.Parallel()
	s, err := shelf.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile("../compose/testdata/catalogue.txt")
	if err != nil {
		t.Fatal(err)
	}
	read := strings.Split(strings.TrimSpace(string(b)), "\n")
	names := map[string]bool{}
	for _, o := range s.Others() {
		if app, ok := strings.CutSuffix(o.Path, "/docker-compose.yml"); !ok || !slices.Contains(read, o.Sum+" "+app) {
			t.Errorf("%s: not a file of the list the reader is tested with", o.Name)
		}
		if names[o.Name] || !spec.ValidApp(o.Name) || !slices.Contains(kinds, o.Kind) {
			t.Errorf("%s: name or kind %s", o.Name, o.Kind)
		}
		names[o.Name] = true
	}
	if src := s.Source(); len(names) == 0 || !strings.HasSuffix(src.Files, "/"+src.Commit+"/Apps/") {
		t.Errorf("%d apps from %s", len(names), src.Files)
	}
}

// Laravel starts with a key of 32 characters and no other.
func TestAMadeKeyIsAsLongAsLaravelWants(t *testing.T) {
	t.Parallel()
	for _, app := range []string{"2fauth", "monica"} {
		b, err := os.ReadFile("mends/" + app + ".yaml")
		if err != nil {
			t.Fatal(err)
		}
		_, after, _ := strings.Cut(string(b), "APP_KEY: ")
		line, _, _ := strings.Cut(after, "\n")
		if key := strings.Replace(line, "${APP_KEY}", rand.Text(), 1); len(key) != 32 {
			t.Errorf("%s: %d characters", app, len(key))
		}
	}
}
