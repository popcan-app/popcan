// Package enginetest is the conformance suite of internal/backup/engine and its fake in memory.
package enginetest

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
)

// Fixture is an engine and what the suite needs around it.
type Fixture struct {
	Engine engine.Engine
	// Area describes an area that is not made yet; the same name is the same area.
	Area func(name string) engine.Area
	// Near describes an area on this server when those of Area are not: copies have one of their two areas here.
	Near func(name string) engine.Area
	// Damage loses the largest file of data of an area.
	Damage func(a engine.Area)
	// Rot changes a byte in it.
	Rot func(a engine.Area)
	// Spoil breaks the file that names a snapshot.
	Spoil func(a engine.Area, snapshot string)
	// LoseKey takes a key file away and answers how to put it back.
	LoseKey func(a engine.Area, id string) (back func())
}

// Run checks an engine. factory starts a fresh one for every case.
func Run(t *testing.T, factory func(t *testing.T) Fixture) {
	t.Helper()
	for name, f := range map[string]func(*testing.T, Fixture){
		"round trip": roundTrip, "parts": parts, "look": look, "sources": sources, "unreadable": unreadable, "dump": dump,
		"list": list, "areas": areas, "keys": keys, "lost key": lostKey, "copy": copies, "damage": damage, "spoilt": spoilt,
		"rot": rot, "lost for good": gone, "forget": forget, "ended": ended, "ended halfway": halfway, "invalid": invalid,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f(t, factory(t))
		})
	}
}

// Trip makes the area if it is not there, fills it, checks all its data and restores it, wherever it lies.
func Trip(t *testing.T, e engine.Engine, a engine.Area) {
	t.Helper()
	if err := e.Init(t.Context(), a, nil); !errors.Is(err, engine.ErrExists) {
		must(t, err)
	}
	f, src := Fixture{Engine: e}, sample(t)
	write(t, filepath.Join(src, "large"), strings.Repeat(hash([]byte("large")), 50_000), 0o600)
	first := f.backup(t, a, src, "why:trip")
	write(t, filepath.Join(src, "a.db"), "other", 0o600)
	second := f.backup(t, a, src)
	f.listed(t, a, first.ID, second.ID)
	must(t, e.Forget(t.Context(), a, []string{first.ID}))
	must(t, e.Prune(t.Context(), a))
	_, err := e.Check(t.Context(), a, 1, 1)
	must(t, err)
	b, err := e.Read(t.Context(), a, second.ID, "a.db", 100)
	must(t, err)
	if string(b) != "other" {
		t.Fatalf("%q", b)
	}
	f.same(t, a, second.ID, "", tree(t, src))
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func want(t *testing.T, err, is error) {
	t.Helper()
	if !errors.Is(err, is) {
		t.Fatalf("got %v, want %v", err, is)
	}
}

func (f Fixture) made(t *testing.T, name string) engine.Area {
	t.Helper()
	a := f.Area(name)
	must(t, f.Engine.Init(t.Context(), a, nil))
	return a
}

func (f Fixture) backup(t *testing.T, a engine.Area, folder string, tags ...string) engine.Snapshot {
	t.Helper()
	s, err := f.Engine.Backup(t.Context(), a, engine.Source{Folder: folder}, tags, nil)
	must(t, err)
	if s.ID == "" || s.At.IsZero() {
		t.Fatalf("%+v", s)
	}
	return s
}

func (f Fixture) same(t *testing.T, a engine.Area, snapshot, folder string, with map[string]string) {
	t.Helper()
	to := filepath.Join(t.TempDir(), "to")
	must(t, f.Engine.Restore(t.Context(), a, snapshot, folder, engine.Target{Folder: to}, nil))
	if got := tree(t, to); !maps.Equal(got, with) {
		t.Fatalf("restored %v\nwant %v", got, with)
	}
}

func tree(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	must(t, filepath.WalkDir(root, func(at string, _ fs.DirEntry, err error) error {
		if err != nil || at == root {
			return err
		}
		in, err := os.Lstat(at)
		if err != nil {
			return err
		}
		name, err := filepath.Rel(root, at)
		if err != nil {
			return err
		}
		said := in.Mode().String()
		switch {
		case in.Mode().IsRegular():
			b, err := os.ReadFile(at)
			if err != nil {
				return err
			}
			said += " " + in.ModTime().UTC().Format(time.RFC3339Nano) + " " + hash(b)
		case in.Mode()&fs.ModeSymlink != 0:
			to, err := os.Readlink(at)
			if err != nil {
				return err
			}
			said = "link " + to
		}
		out[name] = said
		return nil
	}))
	return out
}

func write(t *testing.T, at, text string, mode fs.FileMode) {
	t.Helper()
	must(t, os.MkdirAll(filepath.Dir(at), 0o700))
	must(t, os.WriteFile(at, []byte(text), mode))
	must(t, os.Chmod(at, mode))
}

func sample(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	write(t, filepath.Join(root, "a.db"), strings.Repeat("rows ", 5000), 0o600)
	write(t, filepath.Join(root, "skills", "one", "run.sh"), "#!/bin/sh\n", 0o750)
	write(t, filepath.Join(root, "skills", "empty"), "", 0o644)
	must(t, os.Mkdir(filepath.Join(root, "nothing in it"), 0o700))
	must(t, os.Symlink("../a.db", filepath.Join(root, "skills", "link")))
	at := time.Date(2026, 3, 1, 10, 0, 0, 123456000, time.UTC)
	must(t, os.Chtimes(filepath.Join(root, "a.db"), at, at))
	return root
}

func roundTrip(t *testing.T, f Fixture) {
	a, src := f.made(t, "one"), sample(t)
	first := f.backup(t, a, src, "why:test")
	if first.Files != 3 || first.Size != 25010 || first.Added == 0 || first.Unread != 0 {
		t.Fatalf("%+v", first)
	}
	before := tree(t, src)
	f.same(t, a, first.ID, "", before)
	write(t, filepath.Join(src, "a.db"), "other", 0o600)
	second := f.backup(t, a, src)
	f.same(t, a, first.ID, "", before)
	f.same(t, a, second.ID, "", tree(t, src))

	to := t.TempDir()
	for range 2 {
		must(t, f.Engine.Restore(t.Context(), a, first.ID, "", engine.Target{Folder: to}, func(engine.Progress) {}))
	}
	if !maps.Equal(tree(t, to), before) {
		t.Fatal("a second restore into the same folder")
	}
}

func parts(t *testing.T, f Fixture) {
	a, src := f.made(t, "one"), sample(t)
	s := f.backup(t, a, src)
	f.same(t, a, s.ID, "skills", tree(t, filepath.Join(src, "skills")))
	f.same(t, a, s.ID, "skills/one", tree(t, filepath.Join(src, "skills", "one")))
	b, err := f.Engine.Read(t.Context(), a, s.ID, "skills/one/run.sh", 10)
	must(t, err)
	if string(b) != "#!/bin/sh\n" {
		t.Fatalf("%q", b)
	}
	_, err = f.Engine.Read(t.Context(), a, s.ID, "skills/one/run.sh", 9)
	want(t, err, engine.ErrTooLarge)
	_, err = f.Engine.Read(t.Context(), a, s.ID, "skills/two", 10)
	want(t, err, engine.ErrNotFound)
	to := engine.Target{Folder: t.TempDir()}
	want(t, f.Engine.Restore(t.Context(), a, s.ID, "two", to, nil), engine.ErrNotFound)
	want(t, f.Engine.Restore(t.Context(), a, strings.Repeat("0", 64), "", to, nil), engine.ErrNotFound)
}

func look(t *testing.T, f Fixture) {
	l, ok := f.Engine.(engine.Looker)
	if !ok {
		t.Skip("this engine cannot look into a snapshot")
	}
	a, src := f.made(t, "look"), t.TempDir()
	write(t, filepath.Join(src, "apps", "one", "data", "a"), "12345", 0o600)
	write(t, filepath.Join(src, "apps", "two [x]", "b"), "1", 0o600)
	write(t, filepath.Join(src, "apps", "list"), "123", 0o600)
	s := f.backup(t, a, src)
	for folder, want := range map[string]string{"": "apps/", "/": "apps/", "apps": "list=3 one/ two [x]/", "/apps/one/": "data/", "apps/one/data": "a=5"} {
		got, err := l.Look(t.Context(), a, s.ID, folder, 10)
		must(t, err)
		var names []string
		for _, e := range got {
			if e.Dir {
				names = append(names, e.Name+"/")
			} else {
				names = append(names, e.Name+"="+strconv.FormatInt(e.Size, 10))
			}
		}
		slices.Sort(names)
		if strings.Join(names, " ") != want {
			t.Fatalf("%q has %q, want %q", folder, names, want)
		}
	}
	for folder, is := range map[string]error{"gone": engine.ErrNotFound, "apps/list": engine.ErrNotFound, "apps/on": engine.ErrNotFound} {
		_, err := l.Look(t.Context(), a, s.ID, folder, 10)
		want(t, err, is)
	}
	_, err := l.Look(t.Context(), a, s.ID, "apps", 2)
	want(t, err, engine.ErrTooLarge)
	_, err = l.Look(t.Context(), a, strings.Repeat("0", 64), "apps", 2)
	want(t, err, engine.ErrNotFound)
	_, err = l.Look(t.Context(), a, "latest", "apps", 2)
	want(t, err, engine.ErrInvalid)
}

func sources(t *testing.T, f Fixture) {
	a := f.made(t, "one")
	for _, folder := range []string{t.TempDir(), filepath.Join(t.TempDir(), "gone")} {
		_, err := f.Engine.Backup(t.Context(), a, engine.Source{Folder: folder}, nil, nil)
		want(t, err, engine.ErrSource)
	}
	f.listed(t, a)
}

func unreadable(t *testing.T, f Fixture) {
	if os.Getuid() == 0 {
		t.Skip("root reads everything")
	}
	a, src := f.made(t, "one"), sample(t)
	must(t, os.Chmod(filepath.Join(src, "skills", "one", "run.sh"), 0))
	s, err := f.Engine.Backup(t.Context(), a, engine.Source{Folder: src}, nil, nil)
	want(t, err, engine.ErrPartly)
	if s.ID == "" || s.Unread != 1 {
		t.Fatalf("%+v", s)
	}
	f.listed(t, a, s.ID)
	_, err = f.Engine.Read(t.Context(), a, s.ID, "a.db", 1<<20)
	must(t, err)
}

func dump(t *testing.T, f Fixture) {
	a := f.made(t, "one")
	s, err := f.Engine.Backup(t.Context(), a, engine.Source{Dump: &engine.Dump{Name: "app.sql", Command: []string{"sh", "-c", "echo whole"}}}, nil, nil)
	must(t, err)
	b, err := f.Engine.Read(t.Context(), a, s.ID, "app.sql", 100)
	must(t, err)
	if string(b) != "whole\n" {
		t.Fatalf("%q", b)
	}
	_, err = f.Engine.Backup(t.Context(), a, engine.Source{Dump: &engine.Dump{Name: "app.sql", Command: []string{"sh", "-c", "echo part; exit 3"}}}, nil, nil)
	want(t, err, engine.ErrSource)
	f.listed(t, a, s.ID)
}

func (f Fixture) listed(t *testing.T, a engine.Area, ids ...string) []engine.Snapshot {
	t.Helper()
	all, err := f.Engine.List(t.Context(), a)
	must(t, err)
	var got []string
	for _, s := range all {
		got = append(got, s.ID)
	}
	if !slices.Equal(got, ids) {
		t.Fatalf("listed %v, want %v", got, ids)
	}
	return all
}

func list(t *testing.T, f Fixture) {
	a, src := f.made(t, "one"), sample(t)
	first := f.backup(t, a, src, "id:1", "why:test")
	write(t, filepath.Join(src, "a.db"), "other", 0o600)
	second := f.backup(t, a, src, "id:2")
	got := f.listed(t, a, first.ID, second.ID)[0]
	slices.Sort(got.Tags)
	if !slices.Equal(got.Tags, []string{"id:1", "why:test"}) || got.Files != first.Files || got.Size != first.Size || !got.At.Equal(first.At) {
		t.Fatalf("%+v, made as %+v", got, first)
	}
	for range 2 {
		must(t, f.Engine.Forget(t.Context(), a, []string{first.ID}))
		must(t, f.Engine.Prune(t.Context(), a))
	}
	must(t, f.Engine.Forget(t.Context(), a, nil))
	f.listed(t, a, second.ID)
	f.same(t, a, second.ID, "", tree(t, src))
	_, err := f.Engine.Check(t.Context(), a, 1, 1)
	must(t, err)
}

func areas(t *testing.T, f Fixture) {
	a := f.Area("one")
	_, err := f.Engine.List(t.Context(), a)
	want(t, err, engine.ErrNoArea)
	_, err = f.Engine.Backup(t.Context(), a, engine.Source{Folder: sample(t)}, nil, nil)
	want(t, err, engine.ErrNoArea)
	must(t, f.Engine.Init(t.Context(), a, nil))
	want(t, f.Engine.Init(t.Context(), a, nil), engine.ErrExists)
	a.Key = engine.NewSecret("wrong")
	_, err = f.Engine.List(t.Context(), a)
	want(t, err, engine.ErrKey)
	must(t, f.Engine.Unlock(t.Context(), f.Area("one")))
}

func current(t *testing.T, f Fixture, a engine.Area) string {
	t.Helper()
	all, err := f.Engine.Keys(t.Context(), a)
	must(t, err)
	i := slices.IndexFunc(all, func(k engine.Key) bool { return k.Current })
	if i < 0 {
		t.Fatalf("%+v", all)
	}
	return all[i].ID
}

func keys(t *testing.T, f Fixture) {
	old := f.made(t, "one")
	src := sample(t)
	s := f.backup(t, old, src)
	old.Hint = current(t, f, old)
	next := old
	next.Key = engine.NewSecret("the next key")
	id, err := f.Engine.AddKey(t.Context(), old, next.Key, "common")
	must(t, err)
	next.Hint = id
	if current(t, f, next) != id || current(t, f, old) != old.Hint {
		t.Fatal("which key is in use")
	}
	all, err := f.Engine.Keys(t.Context(), next)
	must(t, err)
	if len(all) != 2 || !slices.ContainsFunc(all, func(k engine.Key) bool { return k.ID == id && k.Name == "common" }) {
		t.Fatalf("%+v", all)
	}
	want(t, f.Engine.RemoveKey(t.Context(), next, id), engine.ErrRefused)
	for range 2 {
		must(t, f.Engine.RemoveKey(t.Context(), next, old.Hint))
	}
	_, err = f.Engine.List(t.Context(), old)
	want(t, err, engine.ErrKey)
	f.same(t, next, s.ID, "", tree(t, src))
}

func lostKey(t *testing.T, f Fixture) {
	a := f.made(t, "one")
	back := f.LoseKey(a, current(t, f, a))
	_, err := f.Engine.List(t.Context(), a)
	want(t, err, engine.ErrKey)
	back()
	f.listed(t, a)
}

func copies(t *testing.T, f Fixture) {
	near := f
	if f.Near != nil {
		near.Area = f.Near
	}
	from, src := near.made(t, "one"), sample(t)
	to := f.Area("two")
	want(t, f.Engine.Copy(t.Context(), from, to, []string{strings.Repeat("0", 64)}), engine.ErrNoArea)
	must(t, f.Engine.Init(t.Context(), to, &from))
	first := f.backup(t, from, src, "id:1")
	f.backup(t, from, src, "id:2")
	for range 2 {
		must(t, f.Engine.Copy(t.Context(), from, to, []string{first.ID}))
	}
	got, err := f.Engine.List(t.Context(), to)
	must(t, err)
	if len(got) != 1 || !slices.Equal(got[0].Tags, []string{"id:1"}) || !got[0].At.Equal(first.At) {
		t.Fatalf("%+v", got)
	}
	f.same(t, to, got[0].ID, "", tree(t, src))
	back := near.made(t, "back")
	must(t, f.Engine.Copy(t.Context(), to, back, []string{got[0].ID}))
	all, err := f.Engine.List(t.Context(), back)
	must(t, err)
	f.same(t, back, all[0].ID, "", tree(t, src))
	for _, a := range []engine.Area{from, to} {
		if n, err := f.Engine.Size(t.Context(), a); err != nil || n <= 0 {
			t.Fatalf("%s takes %d %v", a.Name, n, err)
		}
	}
}

func heap(t *testing.T) string {
	t.Helper()
	src := t.TempDir()
	for i := range 8 {
		write(t, filepath.Join(src, strconv.Itoa(i)), string(bytes.Repeat([]byte(hash([]byte{byte(i)})), 2000*(i+1))), 0o600)
	}
	return src
}

func rot(t *testing.T, f Fixture) {
	a, src := f.made(t, "one"), heap(t)
	s := f.backup(t, a, src)
	f.Rot(a)
	var r engine.Report
	for i := range 3 {
		got, err := f.Engine.Check(t.Context(), a, i+1, 3)
		if err != nil {
			want(t, err, engine.ErrDamaged)
			r.Packs = append(r.Packs, got.Packs...)
			if !slices.Equal(got.Snapshots, []string{s.ID}) {
				t.Fatalf("%+v", got)
			}
		}
	}
	if len(r.Packs) != 1 {
		t.Fatalf("%+v", r)
	}
	want(t, f.Engine.Restore(t.Context(), a, s.ID, "", engine.Target{Folder: t.TempDir()}, nil), engine.ErrDamaged)
	broken := 0
	for i := range 8 {
		if _, err := f.Engine.Read(t.Context(), a, s.ID, strconv.Itoa(i), 1<<30); err != nil {
			want(t, err, engine.ErrDamaged)
			broken++
		}
	}
	if broken == 0 {
		t.Fatal("no file is broken")
	}
	must(t, f.Engine.Repair(t.Context(), a, r))
	_, err := f.Engine.Backup(t.Context(), a, engine.Source{Folder: src, Anew: true}, nil, nil)
	must(t, err)
	_, err = f.Engine.Check(t.Context(), a, 1, 1)
	must(t, err)
	f.same(t, a, s.ID, "", tree(t, src))
}

func gone(t *testing.T, f Fixture) {
	a, src := f.made(t, "one"), heap(t)
	lost := f.backup(t, a, src)
	f.Damage(a)
	r, err := f.Engine.Check(t.Context(), a, 0, 0)
	want(t, err, engine.ErrDamaged)
	must(t, f.Engine.Repair(t.Context(), a, r))
	whole := f.backup(t, a, sample(t))
	r, err = f.Engine.Check(t.Context(), a, 0, 0)
	want(t, err, engine.ErrDamaged)
	if !slices.Equal(r.Snapshots, []string{lost.ID}) || len(r.Packs) > 0 {
		t.Fatalf("%+v, lost %s", r, lost.ID)
	}
	must(t, f.Engine.Repair(t.Context(), a, r))
	must(t, f.Engine.Forget(t.Context(), a, r.Snapshots))
	must(t, f.Engine.Prune(t.Context(), a))
	_, err = f.Engine.Check(t.Context(), a, 1, 1)
	must(t, err)
	f.listed(t, a, whole.ID)
}

func forget(t *testing.T, f Fixture) {
	a, src := f.made(t, "one"), sample(t)
	first, second := f.backup(t, a, src), f.backup(t, a, src)
	must(t, f.Engine.Forget(t.Context(), a, []string{strings.Repeat("0", 64), first.ID}))
	f.listed(t, a, second.ID)
	must(t, f.Engine.RemoveKey(t.Context(), a, strings.Repeat("0", 64)))
}

func halfway(t *testing.T, f Fixture) {
	a, src := f.made(t, "one"), heap(t)
	first, with := f.backup(t, a, src), tree(t, src)
	write(t, filepath.Join(src, "8"), hash([]byte("8")), 0o600)
	cutting := func(do func(ctx context.Context, said func(engine.Progress)) error) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		if err := do(ctx, func(engine.Progress) { cancel() }); err != nil {
			want(t, err, engine.ErrInterrupted)
			want(t, err, context.Canceled)
		}
		must(t, f.Engine.Unlock(t.Context(), a))
	}
	cutting(func(ctx context.Context, said func(engine.Progress)) error {
		_, err := f.Engine.Backup(ctx, a, engine.Source{Folder: src}, nil, said)
		return err
	})
	to := engine.Target{Folder: t.TempDir()}
	cutting(func(ctx context.Context, said func(engine.Progress)) error {
		return f.Engine.Restore(ctx, a, first.ID, "", to, said)
	})
	must(t, f.Engine.Restore(t.Context(), a, first.ID, "", to, nil))
	if !maps.Equal(tree(t, to.Folder), with) {
		t.Fatal("a restore again after one that was cut")
	}
	_, err := f.Engine.Check(t.Context(), a, 1, 1)
	must(t, err)
}

func damage(t *testing.T, f Fixture) {
	a, src := f.made(t, "one"), heap(t)
	first := f.backup(t, a, src)
	r, err := f.Engine.Check(t.Context(), a, 0, 0)
	must(t, err)
	if !r.Clean() {
		t.Fatalf("%+v", r)
	}
	f.Damage(a)
	r, err = f.Engine.Check(t.Context(), a, 0, 0)
	want(t, err, engine.ErrDamaged)
	if r.Clean() {
		t.Fatal("nothing named")
	}
	want(t, f.Engine.Restore(t.Context(), a, first.ID, "", engine.Target{Folder: t.TempDir()}, nil), engine.ErrDamaged)
	must(t, f.Engine.Repair(t.Context(), a, r))
	_, err = f.Engine.Backup(t.Context(), a, engine.Source{Folder: src, Anew: true}, nil, nil)
	must(t, err)
	_, err = f.Engine.Check(t.Context(), a, 1, 1)
	must(t, err)
	f.same(t, a, first.ID, "", tree(t, src))
}

func spoilt(t *testing.T, f Fixture) {
	a, src := f.made(t, "one"), sample(t)
	first := f.backup(t, a, src, "id:1")
	write(t, filepath.Join(src, "a.db"), "other", 0o600)
	lost, second := f.backup(t, a, src), f.backup(t, a, src)
	f.Spoil(a, lost.ID)
	got, err := f.Engine.List(t.Context(), a)
	// An engine that kept the file may not notice.
	if err != nil {
		if want(t, err, engine.ErrDamaged); len(got) != 2 || got[0].ID != first.ID || got[1].ID != second.ID {
			t.Fatalf("%+v", got)
		}
	}
	f.same(t, a, second.ID, "", tree(t, src))
	r, err := f.Engine.Check(t.Context(), a, 1, 1)
	if want(t, err, engine.ErrDamaged); !slices.Equal(r.Lost, []string{lost.ID}) || !slices.Contains(r.Snapshots, lost.ID) || len(r.Packs) > 0 {
		t.Fatalf("%+v", r)
	}
	r.Lost = append(r.Lost, first.ID)
	for range 2 {
		must(t, f.Engine.Repair(t.Context(), a, r))
	}
	f.listed(t, a, first.ID, second.ID)
	_, err = f.Engine.Check(t.Context(), a, 1, 1)
	must(t, err)
}

func ended(t *testing.T, f Fixture) {
	a, src := f.made(t, "one"), sample(t)
	why := errors.New("the owner stopped it")
	ctx, cancel := context.WithCancelCause(t.Context())
	cancel(why)
	_, err := f.Engine.Backup(ctx, a, engine.Source{Folder: src}, nil, nil)
	want(t, err, engine.ErrInterrupted)
	want(t, err, why)
	must(t, f.Engine.Unlock(t.Context(), a))
	f.listed(t, a)
	f.backup(t, a, src)
}

func invalid(t *testing.T, f Fixture) {
	a := f.made(t, "one")
	_, err := f.Engine.List(t.Context(), engine.Area{})
	want(t, err, engine.ErrInvalid)
	_, err = f.Engine.Backup(t.Context(), a, engine.Source{}, nil, nil)
	want(t, err, engine.ErrInvalid)
	want(t, f.Engine.Restore(t.Context(), a, "latest", "", engine.Target{}, nil), engine.ErrInvalid)
	_, err = f.Engine.AddKey(t.Context(), a, engine.Secret{}, "")
	want(t, err, engine.ErrInvalid)
	for _, x := range [][2]int{{3, 2}, {0, 2}, {1, -1}, {1, engine.MostParts + 1}} {
		_, err = f.Engine.Check(t.Context(), a, x[0], x[1])
		want(t, err, engine.ErrInvalid)
	}
	for _, id := range []string{"", "latest", "0123abcd", "--all", strings.Repeat("A", 64)} {
		to := engine.Target{Folder: t.TempDir()}
		_, err = f.Engine.Read(t.Context(), a, id, "a", 1)
		want(t, err, engine.ErrInvalid)
		want(t, f.Engine.Restore(t.Context(), a, id, "", to, nil), engine.ErrInvalid)
		want(t, f.Engine.Forget(t.Context(), a, []string{id}), engine.ErrInvalid)
		want(t, f.Engine.RemoveKey(t.Context(), a, id), engine.ErrInvalid)
		want(t, f.Engine.Repair(t.Context(), a, engine.Report{Packs: []string{id}}), engine.ErrInvalid)
	}
	_, err = f.Engine.Backup(t.Context(), a, engine.Source{Folder: sample(t)}, []string{"one,two"}, nil)
	want(t, err, engine.ErrInvalid)
}
