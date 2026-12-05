package app

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/blocklist"
	"github.com/popcan-app/popcan/internal/netplan"
)

func TestSavedListsCheckTheHash(t *testing.T) {
	dir := blocklist.Dir{Path: t.TempDir()}
	l, err := blocklist.Parse(strings.NewReader("0.0.0.0 ads.example.com\n"))
	if err != nil {
		t.Fatal(err)
	}
	if err := dir.Save("ads", l); err != nil {
		t.Fatal(err)
	}
	s := savedLists{dir: dir}
	r, err := s.Open(context.Background(), netplan.BlocklistRef{ID: "ads", SHA256: l.SHA256})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(r)
	if string(b) != "ads.example.com\n" {
		t.Fatal(string(b))
	}
	if _, err := s.Open(context.Background(), netplan.BlocklistRef{ID: "ads", SHA256: strings.Repeat("0", 64)}); err == nil {
		t.Fatal("stale hash served")
	}
	if _, err := s.Open(context.Background(), netplan.BlocklistRef{ID: "adult", SHA256: l.SHA256}); err == nil {
		t.Fatal("missing list served")
	}
}
