package move

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
)

func (r *rig) fill(n int) map[string]string {
	r.t.Helper()
	want := map[string]string{}
	for i := range n {
		name := fmt.Sprintf("d%d/file %d+ü", i%7, i)
		want[name] = strings.Repeat(name, 1+i%60)
		r.put(name, want[name])
	}
	return want
}

func TestAMoveThereAndBackWhileTheAppWrites(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	a := r.app()
	time.Sleep(300 * time.Millisecond)
	r.start(cloud)
	m := r.wait("the switch", func(m objects.BucketMove) bool { return m.Step == objects.MoveOpen })
	if at := r.side(); at.Storage != cloud || m.Uses != "to" || !m.OldFiles || !m.NoBackup || m.Until-m.Switched != 7*24*3600 || m.Files == 0 {
		t.Fatalf("%+v %+v", at, m)
	}
	if len(r.stores[home].Files(files)) == 0 || r.stores[home].Files(files)[objects.Mark+m.ID] == "" {
		t.Fatal("the old side has no files or no mark")
	}
	time.Sleep(200 * time.Millisecond)
	a.r.turn.Lock()
	a.same(shown(r.stores[cloud].Files(r.side().Bucket)))
	a.r.turn.Unlock()
	back, err := r.mover.LookBack(t.Context(), files)
	r.must(err)
	if back.Dead || !back.Room || back.New+back.Changed+back.Deleted == 0 {
		t.Fatalf("%+v", back)
	}
	_, err = r.mover.Back(t.Context(), files, false)
	r.must(err)
	m = r.until(objects.MoveOver)
	if at := r.side(); at.Storage != home || at.Bucket != files || !m.Back || m.Lossy || m.Uses != "to" || m.From.Storage != cloud || !m.OldFiles || m.NoBackup {
		t.Fatalf("%+v %+v", at, m)
	}
	time.Sleep(100 * time.Millisecond)
	a.check()
	r.wait("the marks", func(objects.BucketMove) bool {
		return r.stores[home].Files(files)[objects.Mark+m.ID] == "" && r.stores[cloud].Files(r.moved(m))[objects.Mark+m.ID] != ""
	})
	r.noLists()
	_, err = r.mover.Clean(t.Context(), files, m.ID, true)
	r.must(err)
	r.until(objects.MoveEnded)
	if left, _ := r.stores[cloud].Buckets(t.Context()); len(left) != 0 {
		t.Fatal(left)
	}
	a.same(r.here())
}

// moved is the real name at the side a move left.
func (r *rig) moved(m objects.BucketMove) string {
	r.t.Helper()
	row, err := r.st.Q.StorageMoveGet(r.t.Context(), m.ID)
	r.must(err)
	return row.FromBucket
}
