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
	if !errors.Is(err, errPack) || !strings.Contains(out, "parcels: 1 problems\n  workflows/parcels/index.ts:4: ") || !strings.Contains(out, "parcels: good") {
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
	if err := os.Symlink("/etc/passwd", filepath.Join(dir, "workflows", "link.ts")); err != nil {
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
	for _, args := range [][]string{nil, {"check"}, {"other"}, {"readme"}, {"readme", "--lists", "a", "b"}} {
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

func TestPackReadmeWritesWhatTheCheckWants(t *testing.T) {
	root := t.TempDir()
	at := filepath.Join(root, "packs", "parcels")
	if err := os.CopyFS(at, os.DirFS(badPacks+"/old-readme/packs/parcels")); err != nil {
		t.Fatal(err)
	}
	check := func() error {
		_, err := packCommand(t, "check", "--static", "--community", at)
		return err
	}
	if out, err := packCommand(t, "readme", "--check", at); err == nil || !strings.Contains(out, "README.md") || !errors.Is(check(), errPack) {
		t.Fatal("an old README passed", out, err)
	}
	if out, err := packCommand(t, "readme", at); err != nil {
		t.Fatal(out, err)
	}
	if out, err := packCommand(t, "readme", "--check", at); err != nil || out != "" || check() != nil {
		t.Fatal(out, err, check())
	}
	letters := filepath.Join(root, "packs", "letters")
	if err := os.CopyFS(letters, os.DirFS(badPacks+"/unknown-pack/packs/parcels")); err != nil {
		t.Fatal(err)
	}
	head := filepath.Join(letters, "pack.yaml")
	text, err := os.ReadFile(head)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(head, []byte(strings.Replace(strings.Replace(string(text), "name: Parcels", "name: Post", 1), "  letters:", "  parcels:", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := packCommand(t, "readme", letters); err != nil {
		t.Fatal(out, err)
	}
	main := filepath.Join(t.TempDir(), "packs")
	if err := os.CopyFS(filepath.Join(main, "parcels"), os.DirFS(at)); err != nil {
		t.Fatal(err)
	}
	beside := func() string {
		out, _ := packCommand(t, "check", "--static", "--community", "--against", filepath.Dir(main), letters)
		return out
	}
	if out := beside(); strings.Contains(out, "goes_with") || strings.Contains(out, "README.md") {
		t.Fatal(out)
	}
	if err := os.Rename(at, filepath.Join(t.TempDir(), "gone")); err != nil {
		t.Fatal(err)
	}
	if out := beside(); !strings.Contains(out, "pack.yaml:") || !strings.Contains(out, "goes_with names") {
		t.Fatal("a pack this change takes away counts as there", out)
	}
	if err := os.CopyFS(at, os.DirFS(filepath.Join(main, "parcels"))); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(letters); err != nil {
		t.Fatal(err)
	}
	if _, err := packCommand(t, "readme", "--lists", root); err == nil {
		t.Fatal("a repository without its texts")
	}
	for name, text := range map[string]string{
		"README.md": "# A\n\n<!-- packs: written by Popcan, do not edit -->\n<!-- end of packs -->\n",
		"NOTICE":    "-- icons: written by Popcan, do not edit --\n-- end of icons --\n",
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := packCommand(t, "readme", "--check", "--lists", root); err == nil {
		t.Fatal("old lists passed", out)
	}
	if out, err := packCommand(t, "readme", "--lists", root); err != nil {
		t.Fatal(out, err)
	}
	if b, err := os.ReadFile(filepath.Join(root, "README.md")); err != nil || !strings.Contains(string(b), "- [Parcels now](packs/parcels/README.md): ") {
		t.Fatal(string(b), err)
	}
}
