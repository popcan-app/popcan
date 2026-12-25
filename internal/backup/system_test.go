package backup

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/fleet"
)

func TestPicturesGoIntoABackupAndComeBack(t *testing.T) {
	t.Parallel()
	svc, st, data, _ := setup(t)
	own := popcanOf(t, svc)
	name := strings.Repeat("ab", 32)
	at := filepath.Join(data, "assets", name)
	put(t, at, "picture")
	put(t, filepath.Join(data, "assets", "notes.txt"), "no")
	it, err := own.CreateNow(t.Context())
	if err != nil || !slices.Contains(it.Parts, "pictures") {
		t.Fatalf("%+v %v", it, err)
	}
	if err := os.RemoveAll(filepath.Dir(at)); err != nil {
		t.Fatal(err)
	}
	if _, err := own.back(t.Context(), it.ID); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()
	if _, err := ApplyPending(data); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(at); err != nil || string(b) != "picture" {
		t.Fatalf("%q %v", b, err)
	}
	if there(filepath.Join(data, "assets", "notes.txt")) {
		t.Fatal("a file that is no picture was kept")
	}
}

func TestTheDiskIsFullInEveryWord(t *testing.T) {
	t.Parallel()
	if !noRoom(errors.Join(errors.New("x"), fleet.ErrNoSpace)) || noRoom(errors.New("x")) {
		t.Fatal("wrong")
	}
}
