package role

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/machines/wire"
)

var (
	now  = time.Unix(1_800_000_000, 0)
	term = wire.Term{Number: 7, Proof: "m_a.x"}
)

func TestAMachineWithoutTheFileIsTheMainOne(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "machine")
	if r, err := Read(dir); err != nil || !r.Orders() {
		t.Fatal(r, err)
	}
	if err := Change(dir, Role{State: Frozen, Job: "j"}, false, now); err != nil {
		t.Fatal(err)
	}
	if r, err := Read(dir); err != nil || r.Orders() || r.Job != "j" || r.Since != now.Unix() {
		t.Fatal(r, err)
	}
	if err := Change(dir, Role{}, false, now); err != nil {
		t.Fatal(err)
	}
	if r, err := Read(dir); err != nil || !r.Orders() {
		t.Fatal(r, err)
	}
	if left, err := os.ReadDir(dir); err != nil || len(left) != 0 {
		t.Fatal(left, err)
	}
}

func TestAMachineBeginsAJobOnce(t *testing.T) {
	t.Parallel()
	for name, x := range map[string]struct {
		r    Role
		want bool
	}{
		"waits for it": {Role{State: Waits, Job: "a"}, true}, "waits for another": {Role{State: Waits, Job: "b"}, false},
		"failed or dropped": {Role{State: Waits, Job: "a", Code: "dropped"}, false}, "helps": {Role{}, false}, "frozen": {Role{State: Frozen, Job: "a"}, false},
	} {
		if got := x.r.MayBegin("a"); got != x.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestAFileThatSaysNothingClearGivesNoOrders(t *testing.T) {
	t.Parallel()
	for name, text := range map[string]string{
		"cut": `{"state":"giv`, "empty": ``, "the main one": `{"state":""}`, "another word": `{"state":"king"}`, "given without a term": `{"state":"given","since":1}`,
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, File), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Read(dir); !errors.Is(err, ErrBroken) {
			t.Errorf("%s: %v", name, err)
		}
		if err := Change(dir, Role{}, true, now); !errors.Is(err, ErrBroken) {
			t.Errorf("%s: the machine became the main one: %v", name, err)
		}
	}
}

func TestWhatWasGivenComesBackOnlyWithTheOwnersWord(t *testing.T) {
	t.Parallel()
	for _, from := range []State{Helps, Replaced} {
		if Next(from, Main, false) == nil {
			t.Errorf("%s becomes the main one by itself", from)
		}
		if err := Next(from, Main, true); err != nil {
			t.Errorf("%s: %v", from, err)
		}
	}
	if Next(Replaced, Waits, false) == nil || Next(Replaced, Waits, true) != nil {
		t.Error("a server that was replaced joins without a word of the owner, or never")
	}
	if Next(Main, Given, true) == nil || Next(Waits, Main, false) == nil || Next(Main, Begun, true) == nil {
		t.Error("a step is left out")
	}
	dir := t.TempDir()
	for _, r := range []Role{{State: Frozen}, {State: Given, Term: term, To: "m_b"}, {State: Helps, Term: term}} {
		if err := Change(dir, r, false, now); err != nil {
			t.Fatal(r.State, err)
		}
	}
	if err := Change(dir, Role{}, false, now); !errors.Is(err, ErrNext) {
		t.Fatal(err)
	}
}
