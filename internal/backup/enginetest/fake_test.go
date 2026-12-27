package enginetest

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/popcan-app/popcan/internal/backup/engine"
)

func fixture(t *testing.T) (*Fake, Fixture) {
	t.Helper()
	f, root := NewFake(), t.TempDir()
	return f, Fixture{
		Engine: f, Damage: f.Damage, Rot: f.Rot, Spoil: f.Spoil, LoseKey: f.LoseKey,
		Area: func(name string) engine.Area {
			return engine.Area{Name: name, Key: engine.NewSecret("key of all"), Reach: engine.Reach{Folder: filepath.Join(root, name)}}
		},
	}
}

func TestTheFakeIsAnEngine(t *testing.T) {
	Run(t, func(t *testing.T) Fixture {
		_, x := fixture(t)
		return x
	})
}

func TestEveryErrorCanBeAsked(t *testing.T) {
	f, x := fixture(t)
	a, src := x.made(t, "one"), sample(t)
	for _, err := range []error{engine.ErrNoSpace, engine.ErrPlaceGone, engine.ErrRefused, engine.ErrCannotRun} {
		f.Fail("one", Backup, err)
		s, got := f.Backup(t.Context(), a, engine.Source{Folder: src}, nil, nil)
		if want(t, got, err); s.ID != "" {
			t.Fatal(s)
		}
	}
	x.listed(t, a)
	f.Fail("one", Backup, engine.ErrPartly)
	s, err := f.Backup(t.Context(), a, engine.Source{Folder: src}, nil, nil)
	if want(t, err, engine.ErrPartly); s.Unread != 1 {
		t.Fatal(s)
	}
	f.Fail("one", Backup, nil)
	x.backup(t, a, src)
	f.Fail("", Any, engine.ErrPlaceGone)
	_, err = f.List(t.Context(), a)
	want(t, err, engine.ErrPlaceGone)
}

func TestAStopAtAnyCall(t *testing.T) {
	src := sample(t)
	run := func(f *Fake, a engine.Area) error {
		ctx := t.Context()
		s, err := f.Backup(ctx, a, engine.Source{Folder: src}, nil, nil)
		if err != nil {
			return err
		}
		return errors.Join(f.Restore(ctx, a, s.ID, "", engine.Target{Folder: t.TempDir()}, nil), f.Forget(ctx, a, []string{s.ID}), f.Prune(ctx, a))
	}
	for _, stop := range []func(*Fake, int){(*Fake).StopBefore, (*Fake).StopAfter} {
		for n := 1; n <= 4; n++ {
			f, x := fixture(t)
			a := x.made(t, "one")
			stop(f, n)
			want(t, run(f, a), engine.ErrInterrupted)
			_, err := f.List(t.Context(), a)
			want(t, err, engine.ErrInterrupted)
			f.Start()
			must(t, f.Unlock(t.Context(), a))
			must(t, run(f, a))
		}
	}
}

func TestAStopLeavesALockAndHalfARestore(t *testing.T) {
	f, x := fixture(t)
	a, src := x.made(t, "one"), sample(t)
	s := x.backup(t, a, src)
	to := t.TempDir()
	f.StopBefore(1)
	want(t, f.Restore(t.Context(), a, s.ID, "", engine.Target{Folder: to}, nil), engine.ErrInterrupted)
	if n := len(tree(t, to)); n == 0 || n >= len(tree(t, src)) {
		t.Fatal(n)
	}
	f.Start()
	must(t, f.Prune(t.Context(), a))
	f.StopBefore(1)
	_, err := f.Backup(t.Context(), a, engine.Source{Folder: src}, nil, nil)
	want(t, err, engine.ErrInterrupted)
	f.Start()
	want(t, f.Prune(t.Context(), a), engine.ErrLocked)
	x.backup(t, a, src)
	must(t, f.Unlock(t.Context(), a))
	must(t, f.Prune(t.Context(), a))
}

func TestASlowPlace(t *testing.T) {
	f, x := fixture(t)
	a, other := x.made(t, "one"), x.made(t, "two")
	release := f.Hold("one")
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error)
	go func() {
		_, err := f.List(ctx, a)
		done <- err
	}()
	x.listed(t, other)
	cancel()
	want(t, <-done, context.Canceled)
	go func() {
		_, err := f.List(t.Context(), a)
		done <- err
	}()
	release()
	must(t, <-done)
}

func TestAChangedByteIsFoundByReadingItsPart(t *testing.T) {
	f, x := fixture(t)
	a := x.made(t, "one")
	x.backup(t, a, sample(t))
	f.Rot(a)
	_, err := f.Check(t.Context(), a, 0, 0)
	must(t, err)
	found := 0
	for part := 1; part <= 4; part++ {
		if _, err := f.Check(t.Context(), a, part, 4); errors.Is(err, engine.ErrDamaged) {
			found++
		}
	}
	if found != 1 {
		t.Fatal(found)
	}
}

func TestVolumes(t *testing.T) {
	f, x := fixture(t)
	a, src, to := x.made(t, "one"), sample(t), t.TempDir()
	_, err := f.Backup(t.Context(), a, engine.Source{Volume: "v"}, nil, nil)
	want(t, err, engine.ErrCannotRun)
	f.Volume("v", src)
	f.Volume("w", to)
	s, err := f.Backup(t.Context(), a, engine.Source{Volume: "v"}, nil, nil)
	must(t, err)
	must(t, f.Restore(t.Context(), a, s.ID, "", engine.Target{Volume: "w"}, nil))
	if _, err := os.Stat(filepath.Join(to, "a.db")); err != nil {
		t.Fatal(err)
	}
}
