package fetch_test

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agenttools/fetch"
)

// TestReadablePages compares pages in the shapes of real sites with what an agent gets of them. UPDATE_GOLDEN=1 writes it anew.
func TestReadablePages(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("testdata/pages/*.html")
	if err != nil || len(files) < 4 {
		t.Fatal(files, err)
	}
	base, _ := url.Parse("https://docs.example/install/sqlite/")
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		page := fetch.Readable(string(src), base, false)
		got := page.Title + "\n\n" + page.Text + "\n"
		golden := strings.TrimSuffix(f, ".html") + ".txt"
		if os.Getenv("UPDATE_GOLDEN") != "" {
			if err := os.WriteFile(golden, []byte(got), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if want, err := os.ReadFile(golden); err != nil || string(want) != got {
			t.Errorf("%s: %v\n%s", f, err, got)
		}
		if all := fetch.Readable(string(src), base, true); len(all.Text) < len(page.Text) || all.Menus != 0 {
			t.Errorf("%s: with menus it is shorter", f)
		}
	}
}

func TestAMenuThatNeverEndsHidesNothing(t *testing.T) {
	t.Parallel()
	words := strings.Repeat("words of the page ", 40)
	if got := fetch.Readable("<nav><a href=/x>x</a><p>"+words, nil, false).Text; !strings.Contains(got, "words of the page") {
		t.Fatalf("%q", got)
	}
}
