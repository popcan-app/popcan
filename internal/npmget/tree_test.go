package npmget_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/npmget"
)

func TestATreeHasTheFilesAndLicencesOfEveryPackageAndIsKept(t *testing.T) {
	t.Parallel()
	e := newEnv(t, 0)
	licensed := func(name string) func(*version) {
		return func(v *version) { v.files["LICENSE"] = "The licence of " + name }
	}
	e.reg.add("top", "1.0.0", map[string]string{"low": "^2.0.0"}, licensed("top"))
	e.reg.add("low", "2.1.0", nil, licensed("low"))
	e.reg.add("bare", "1.0.0", nil)
	pins := npmget.Pins{"top": "1.0.0"}
	for range 2 {
		tree, err := e.svc.Tree(t.Context(), pins)
		if err != nil {
			t.Fatal(err)
		}
		if tree.Licences["top@1.0.0"] != "The licence of top" || tree.Licences["low@2.1.0"] != "The licence of low" {
			t.Fatalf("licences %v", tree.Licences)
		}
		if !strings.Contains(string(tree.Files["node_modules/low/index.js"]), "low@2.1.0") || tree.Files["node_modules/top/LICENSE"] != nil {
			t.Fatal("the files are not those the bundler needs")
		}
		e.reg.mu.Lock()
		e.reg.down = true
		e.reg.mu.Unlock()
	}
	if b, err := e.svc.Cached(t.Context(), pins); !errors.Is(err, npmget.ErrNotReady) {
		t.Fatalf("a tree is taken for a bundle: %d bytes, %v", len(b.Code), err)
	}
	e.reg.mu.Lock()
	e.reg.down = false
	e.reg.mu.Unlock()
	if _, err := e.svc.Tree(t.Context(), npmget.Pins{"bare": "1.0.0"}); !errors.Is(err, npmget.ErrLicence) {
		t.Fatalf("a package without its licence: %v", err)
	}
}
