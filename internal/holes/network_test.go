//go:build network

package holes_test

import (
	"context"
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/holes"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/storetest"
)

func TestTheRealDatabaseKnowsOldHoles(t *testing.T) {
	st, err := store.Open(t.Context(), storetest.File(t))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	thing := holes.Thing{Kind: holes.KindWidget, ID: "old", Packages: []holes.Package{
		{Ecosystem: holes.NPM, Name: "lodash", Version: "4.17.20", Pinned: true},
		{Ecosystem: holes.NPM, Name: "event-stream", Version: "3.3.6"},
		{Ecosystem: holes.Go, Name: "stdlib", Version: "1.22.0"},
		{Ecosystem: holes.Go, Name: "golang.org/x/crypto", Version: "0.16.0"},
	}}
	svc := holes.New(holes.Options{Q: st.Q, Sources: []holes.Source{holes.SourceFunc(func(context.Context) ([]holes.Thing, error) { return []holes.Thing{thing}, nil })}})
	if err := svc.Tick(t.Context()); err != nil {
		t.Fatal(err)
	}
	r, err := svc.Report(t.Context())
	if err != nil || r.Checked == 0 || r.Attacks == 0 {
		t.Fatalf("%+v %v", r, err)
	}
	for _, h := range r.Things[0].Holes {
		t.Logf("%s %s %s %s attacked=%v fixed=%s", h.Package, h.ID, h.Severity, h.Aliases, h.Attacked, h.Fixed)
	}
	has := func(pkg, name, fixed string) bool {
		return slices.ContainsFunc(r.Things[0].Holes, func(h holes.Hole) bool {
			return h.Package == pkg && (h.ID == name || slices.Contains(h.Aliases, name)) && h.Fixed == fixed
		})
	}
	if !has("lodash", "CVE-2021-23337", "4.17.21") || !has("stdlib", "CVE-2024-24783", "1.22.1") || !has("golang.org/x/crypto", "CVE-2023-48795", "0.17.0") {
		t.Fatal("a known hole is missing")
	}
	if !svc.Closes(t.Context(), "lodash", "4.17.21") || svc.Closes(t.Context(), "lodash", "4.17.19") {
		t.Fatal("the wrong version closes the hole of lodash")
	}
}
