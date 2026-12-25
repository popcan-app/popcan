package errtext

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestNoPackageNameIsLeft(t *testing.T) {
	t.Parallel()
	errScript := errors.New("scripthost: script error")
	missing := errors.New("wallet: not found")
	for want, err := range map[string]error{
		"the garden is closed":                        fmt.Errorf("%w: the garden is closed", errScript),
		"mail: the post is closed":                    fmt.Errorf("%w: mail: the post is closed", errScript),
		"script error":                                errScript,
		"not found":                                   missing,
		"could not be drawn: not found (card)":        fmt.Errorf("views: could not be drawn: %w (card)", missing),
		"not found; the garden is closed":             fmt.Errorf("%w; %w", missing, fmt.Errorf("%w: the garden is closed", errScript)),
		"not found\nstorage failed":                   errors.Join(missing, errors.New("store: storage failed")),
		"example.com: no answer":                      errors.New("example.com: no answer"),
		"the owner does not let agents do this: mail": errors.New("the owner does not let agents do this: mail"),
		"invalid: params: x must be a number":         fmt.Errorf("skills: %w", errors.New("scripthost: invalid: params: x must be a number")),
	} {
		if got := Of(err); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
	for _, s := range []string{"", "wallet: ", "wallet", "script error: "} {
		if got := Plain(s); got != s {
			t.Errorf("%q became %q", s, got)
		}
	}
}

func TestEveryPackageIsKnown(t *testing.T) {
	t.Parallel()
	if !slices.IsSorted(packages) {
		t.Error("packages is not sorted")
	}
	begins := regexp.MustCompile("(?:errors\\.New|fmt\\.Errorf)\\([\"`]([a-z0-9]+): ")
	root, folders, found := filepath.Join("..", ".."), map[string]bool{}, map[string]string{}
	for _, dir := range []string{"internal", "cmd"} {
		if err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				folders[d.Name()] = true
				return nil
			}
			if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			b, err := os.ReadFile(path) //nolint:gosec // the sources of this module
			for _, m := range begins.FindAllSubmatch(b, -1) {
				found[string(m[1])] = path
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	for name, path := range found {
		if folders[name] && !slices.Contains(packages, name) {
			t.Errorf("%s has an error that begins with %q, which is not in packages", path, name)
		}
	}
}
