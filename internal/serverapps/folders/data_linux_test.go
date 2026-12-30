package folders

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/popcan-app/popcan/internal/serverapps/run"
)

func TestAFileOfTheOwnerFollowsNoLinkOfAnApp(t *testing.T) {
	t.Parallel()
	tr := ground(t)
	home, away := filepath.Join(tr.apps, "one"), t.TempDir()
	if err := errors.Join(os.MkdirAll(filepath.Join(home, "sub"), 0o755), os.Symlink(away, filepath.Join(home, "out")), os.Symlink(filepath.Join(away, "x"), filepath.Join(home, "sub/link"))); err != nil {
		t.Fatal(err)
	}
	id := strings.Repeat("A", 26)
	do := func(o run.DataOrder) (run.DataAnswer, error) {
		part := string(o.Part)
		o.Part = nil
		return tr.data(Data{App: "one", DataOrder: o, Length: int64(len(part))}, strings.NewReader(part))
	}
	send := func(name string, over bool) error {
		if _, err := do(run.DataOrder{Do: run.DataBegin, ID: id, Path: name, Size: 1, Over: over}); err != nil {
			return err
		}
		if _, err := do(run.DataOrder{Do: run.DataPart, ID: id, Part: []byte("x")}); err != nil {
			return err
		}
		_, err := do(run.DataOrder{Do: run.DataFinish, ID: id})
		_, _ = do(run.DataOrder{Do: run.DataDrop, ID: id})
		return err
	}
	for name, want := range map[string]error{"out/x": ErrLink, "sub/link": ErrThere, "sub": ErrThere} {
		if err := send(name, true); !errors.Is(err, want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if list, _ := os.ReadDir(away); len(list) != 0 {
		t.Fatal("a link led out")
	}
	// The app puts a link where the file goes after the upload began.
	if _, err := do(run.DataOrder{Do: run.DataBegin, ID: id, Path: "late/x"}); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(away, filepath.Join(home, "late")); err != nil {
		t.Fatal(err)
	}
	if _, err := do(run.DataOrder{Do: run.DataFinish, ID: id}); !errors.Is(err, ErrLink) {
		t.Fatal(err)
	}
	a, err := do(run.DataOrder{Do: run.DataList, Path: "."})
	if err != nil || len(a.Entries) != 1 || a.Entries[0].Name != "sub" || a.Free <= 0 {
		t.Fatalf("%+v %v", a, err)
	}
	if _, err := do(run.DataOrder{Do: run.DataList, Path: "out"}); !errors.Is(err, ErrLink) {
		t.Fatal(err)
	}

	old := time.Now().Add(-25 * time.Hour)
	if err := os.Chtimes(filepath.Join(tr.apps, "one"+uploads, id), old, old); err != nil {
		t.Fatal(err)
	}
	if r := tr.run(Job{Measure: true}); r.Error != "" {
		t.Fatal(r.Error)
	}
	if list, _ := os.ReadDir(filepath.Join(tr.apps, "one"+uploads)); len(list) != 0 {
		t.Fatal("a look at the sizes left it", list)
	}
	if _, err := do(run.DataOrder{Do: run.DataState, ID: id}); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("an upload stayed longer than a day", err)
	}
	if _, err := do(run.DataOrder{Do: run.DataBegin, ID: id, Path: "huge", Size: 1 << 60}); !errors.Is(err, ErrFull) {
		t.Fatal(err)
	}
}

func TestAFileOfTheOwnerBelongsToWhoHasTheFolder(t *testing.T) {
	t.Parallel()
	tr := ground(t)
	home := filepath.Join(tr.apps, "one")
	if err := errors.Join(os.MkdirAll(home, 0o755), os.WriteFile(filepath.Join(home, "old"), []byte("old"), 0o600)); err != nil {
		t.Fatal(err)
	}
	if os.Getuid() == 0 {
		if err := errors.Join(os.Chown(home, 1234, 1234), os.Chown(filepath.Join(home, "old"), 4321, 4321)); err != nil {
			t.Fatal(err)
		}
	}
	for name, want := range map[string]struct {
		uid  uint32
		mode uint32
	}{"new/deep/x": {1234, 0o644}, "old": {4321, 0o600}} {
		id := strings.Repeat("B", 26)
		for _, j := range []Data{
			{DataOrder: run.DataOrder{Do: run.DataBegin, ID: id, Path: name, Size: 1, Over: true}},
			{DataOrder: run.DataOrder{Do: run.DataPart, ID: id}, Length: 1},
			{DataOrder: run.DataOrder{Do: run.DataFinish, ID: id}},
		} {
			j.App = "one"
			if _, err := tr.data(j, strings.NewReader("x")); err != nil {
				t.Fatal(name, j.Do, err)
			}
		}
		var st unix.Stat_t
		if err := unix.Lstat(filepath.Join(home, name), &st); err != nil || uint32(st.Mode)&0o777 != want.mode || os.Getuid() == 0 && st.Uid != want.uid {
			t.Errorf("%s: %+v %v", name, st, err)
		}
	}
}
