package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/packs/check"
	"github.com/popcan-app/popcan/internal/packs/packfile"
)

const (
	badPacks = "../../internal/packs/check/testdata/bad"
	badRuns  = "../../internal/packs/check/testdata/bad-run"
)

func packCommand(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := run(t.Context(), append([]string{"pack"}, args...), &out, &out)
	return out.String(), err
}

func TestPackCheckEndsWithAnErrorOnAProblem(t *testing.T) {
	out, err := packCommand(t, "check", "--static", "--community", badPacks+"/secret/packs/parcels", badRuns+"/take-fails/packs/parcels")
	if !errors.Is(err, errPack) || !strings.Contains(out, "parcels: 1 problems\n  files/workflows/parcels/index.ts:4: ") || !strings.Contains(out, "parcels: good") {
		t.Fatal(out, err)
	}
	out, err = packCommand(t, "check", "--static", "--community", "--json", badRuns+"/take-fails/packs/parcels")
	var reps []check.Report
	if err != nil || json.Unmarshal([]byte(out), &reps) != nil || len(reps) != 1 || reps[0].Pack != "parcels" || reps[0].Problems == nil || reps[0].Look == nil {
		t.Fatal(out, err)
	}
}

func TestPackCheckComparesWithTheRepositoryBefore(t *testing.T) {
	dir := badRuns + "/migration"
	if out, err := packCommand(t, "check", "--static", "--community", "--against", dir+"/main", dir+"/packs/parcels"); err != nil {
		t.Fatal(out, err)
	}
	if out, err := packCommand(t, "check", "--static", "--community", "--against", dir, dir+"/main/packs/parcels"); !errors.Is(err, errPack) {
		t.Fatal("a lower version passed", out, err)
	}
}

func TestPackCheckFollowsNoLink(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "parcels")
	if err := os.CopyFS(dir, os.DirFS(badRuns+"/take-fails/packs/parcels")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/etc/passwd", filepath.Join(dir, "files", "link.ts")); err != nil {
		t.Fatal(err)
	}
	if out, err := packCommand(t, "check", "--static", dir); err == nil || !strings.Contains(err.Error(), "is a link") {
		t.Fatal(out, err)
	}
}

func TestPackCheckNeedsAnEngineForCode(t *testing.T) {
	out, err := packCommand(t, "check", "--community", "--socket", filepath.Join(t.TempDir(), "none.sock"), badRuns+"/take-fails/packs/parcels")
	if err == nil || errors.Is(err, errPack) || strings.Contains(out, "good") {
		t.Fatal(out, err)
	}
}

func TestPackSchemaAndUsage(t *testing.T) {
	if out, err := packCommand(t, "schema"); err != nil || !json.Valid([]byte(out)) {
		t.Fatal(out, err)
	}
	for _, args := range [][]string{nil, {"check"}, {"other"}} {
		if _, err := packCommand(t, args...); err == nil || !strings.Contains(err.Error(), "usage") {
			t.Fatal(args, err)
		}
	}
}

func TestAPackWritesNoLinesOfItsOwn(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	printReport(&b, check.Report{Pack: "a", Look: []string{"x\n::warning::forged\nother: good\x1b[2J\u202e"}, Problems: []packfile.Problem{{File: "b\rc", Code: "code", Text: "y\nz"}}})
	if out := b.String(); strings.Count(out, "\n") != 3 || strings.ContainsAny(out, "\r\x1b\u202e") || !strings.Contains(out, `x\u000a::warning::forged`) {
		t.Fatalf("%q", out)
	}
}

func TestPackCheckFindsTheEngineThatIsThere(t *testing.T) {
	dir, err := os.MkdirTemp("", "engine") //nolint:usetesting // the path of a socket has to be short
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	at := filepath.Join(dir, "s")
	l, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", at)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if got := engineSocket([]string{filepath.Join(dir, "none"), at}); got != at {
		t.Error(got)
	}
	if got := engineSocket([]string{filepath.Join(dir, "none"), filepath.Join(dir, "gone")}); got != filepath.Join(dir, "none") {
		t.Error(got)
	}
}
