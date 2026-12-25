package backup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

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

func TestCopiesBeforeUpdatesHaveANumber(t *testing.T) {
	t.Parallel()
	svc, _, _, c := setup(t)
	svc.SetDevices(&FakeDevices{})
	for range 4 {
		c.t = c.t.Add(time.Minute)
		_, _ = svc.CreatePhone(t.Context(), "image")
	}
	c.t = c.t.Add(time.Minute)
	if _, err := svc.Start(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	svc.Wait()
	if _, err := svc.Prune(t.Context(), 3); err != nil {
		t.Fatal(err)
	}
	if n := len(listed(t, svc)); n != 4 {
		t.Fatal(n)
	}
	if st := svc.Status(t.Context(), 3); st.PhoneCount != 4 || st.PhoneKeep != 3 {
		t.Fatalf("%+v", st)
	}
}

func TestNoRoomForACopyOfThePhone(t *testing.T) {
	t.Parallel()
	svc, _, _, _ := setup(t)
	var told []string
	svc.OnFailure(func(_ context.Context, _, code string) { told = append(told, code) })
	svc.SetDevices(&FakeDevices{Err: fleet.ErrNoSpace})
	if _, err := svc.CreatePhone(t.Context(), "image"); err == nil || !slices.Equal(told, []string{CodeNoRoom}) {
		t.Fatalf("%v %v", err, told)
	}
}

func TestLooseCopiesAreListed(t *testing.T) {
	t.Parallel()
	svc, _, _, c := setup(t)
	svc.SetDevices(&FakeDevices{Loose: []PhoneCopy{{Ref: "snap1", Name: "Before the trip", Created: c.t.Add(-time.Hour)}}})
	for range 2 {
		if err := svc.AdoptCopies(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	l, _ := svc.List(t.Context(), "", 5)
	if len(l.Items) != 1 || l.Items[0].Devices[0].Ref != "snap1" || l.Items[0].Devices[0].Name != "Before the trip" || l.Items[0].Trigger != triggerManual {
		t.Fatalf("%+v", l.Items)
	}
}

func TestTheDiskIsFullInEveryWord(t *testing.T) {
	t.Parallel()
	if !noRoom(errors.Join(errors.New("x"), fleet.ErrNoSpace)) || noRoom(errors.New("x")) {
		t.Fatal("wrong")
	}
}
