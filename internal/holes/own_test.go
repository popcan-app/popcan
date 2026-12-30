package holes_test

import (
	"runtime/debug"
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/holes"
)

func TestPopcanIsWhatItsBinaryAndPanelSay(t *testing.T) {
	t.Parallel()
	read := func() (*debug.BuildInfo, bool) {
		return &debug.BuildInfo{GoVersion: "go1.27.5 X:x", Deps: []*debug.Module{
			{Path: "example.com/a", Version: "v1.2.3"},
			{Path: "example.com/old", Version: "v1.0.0", Replace: &debug.Module{Path: "example.com/new", Version: "v2.0.0"}},
			{Path: "example.com/local", Version: "(devel)"},
			{Path: "github.com/popcan-app/contracts", Version: "v0.0.1"},
		}}, true
	}
	ts, err := holes.Popcan(read, "react 19.0.0 MIT\n@x/y 1.0.0 (MIT OR ISC)\n\n", holes.Package{Ecosystem: holes.NPM, Name: "react", Version: "19.0.0"}).Things(t.Context())
	if err != nil || len(ts) != 1 {
		t.Fatal(ts, err)
	}
	want := []holes.Package{
		{Ecosystem: "Go", Name: "stdlib", Version: "1.27.5"},
		{Ecosystem: "Go", Name: "example.com/a", Version: "1.2.3"},
		{Ecosystem: "Go", Name: "example.com/new", Version: "2.0.0"},
		{Ecosystem: "npm", Name: "react", Version: "19.0.0"},
		{Ecosystem: "npm", Name: "@x/y", Version: "1.0.0"},
	}
	if !slices.Equal(ts[0].Packages, want) || !slices.Contains(ts[0].NotRead, "example.com/local") || !slices.Contains(ts[0].NotRead, "openvpn") {
		t.Fatalf("%+v", ts[0])
	}
	none, err := holes.Popcan(func() (*debug.BuildInfo, bool) { return nil, false }, "").Things(t.Context())
	if err != nil || len(none[0].Packages) != 0 || !slices.Contains(none[0].NotRead, "the server") {
		t.Fatalf("%+v %v", none, err)
	}
}
