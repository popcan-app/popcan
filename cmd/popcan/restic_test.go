package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestTheCacheOfResticHasALimit(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "area", "index"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "area", "index", "a"), make([]byte, 100), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := trimCache(dir, 100); err != nil {
		t.Fatal(err)
	}
	if left, _ := os.ReadDir(dir); len(left) != 1 {
		t.Fatal("emptied below the limit")
	}
	if err := trimCache(dir, 99); err != nil {
		t.Fatal(err)
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Fatal(left)
	}
	for _, none := range []string{"", filepath.Join(dir, "absent")} {
		if err := trimCache(none, 0); err != nil {
			t.Fatal(err)
		}
	}
}

func TestResticRunsWithoutACacheItCannotUse(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := withCache(filepath.Join(dir, "cache", "restic"), []string{"check"}); !slices.Equal(got, []string{"check"}) {
		t.Error(got)
	}
	if left, err := os.ReadDir(filepath.Join(dir, "cache", "restic")); err != nil || len(left) != 0 {
		t.Error(left, err)
	}
	for _, bad := range []string{"", file, filepath.Join(file, "below")} {
		if got := withCache(bad, []string{"check"}); !slices.Equal(got, []string{"--no-cache", "check"}) {
			t.Errorf("%q: %q", bad, got)
		}
	}
}

func TestACacheAPowerCutBrokeIsMadeAnew(t *testing.T) {
	t.Parallel()
	dir, now := t.TempDir(), time.Now()
	for name, x := range map[string]struct {
		text string
		old  time.Duration
	}{"whole": {"1", time.Hour}, "broken": {"", time.Hour}, "begun": {"", time.Second}} {
		at := filepath.Join(dir, name, "version")
		if err := os.Mkdir(filepath.Dir(at), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(at, []byte(x.text), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(at, now.Add(-x.old), now.Add(-x.old)); err != nil {
			t.Fatal(err)
		}
	}
	if got := withCache(dir, []string{"check"}); !slices.Equal(got, []string{"check"}) {
		t.Error(got)
	}
	left, err := filepath.Glob(filepath.Join(dir, "*"))
	if err != nil || !slices.Equal(left, []string{filepath.Join(dir, "begun"), filepath.Join(dir, "whole")}) {
		t.Error(left, err)
	}
}
