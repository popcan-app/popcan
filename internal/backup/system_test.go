package backup

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/fleet"
)

func TestPicturesGoIntoABackupAndComeBack(t *testing.T) {
	t.Parallel()
	svc, st, data, _ := setup(t)
	name := strings.Repeat("ab", 32)
	at := filepath.Join(data, "assets", name)
	put(t, at, "picture")
	put(t, filepath.Join(data, "assets", "notes.txt"), "no")
	it, err := svc.Create(t.Context(), "manual")
	if err != nil || !slices.Contains(it.Parts, "pictures") {
		t.Fatalf("%+v %v", it, err)
	}
	if err := os.RemoveAll(filepath.Dir(at)); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Restore(t.Context(), it.ID, RestoreRequest{}); err != nil {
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

func TestAFullDiskHasItsOwnCode(t *testing.T) {
	t.Parallel()
	svc, _, data, _ := setup(t)
	put(t, filepath.Join(data, nameDB+"-room"), "x")
	free := int64(10)
	svc.SetFree(func() (int64, error) { return free, nil })
	var told []string
	svc.OnFailure(func(_ context.Context, _, code string) { told = append(told, code) })
	it, err := svc.Create(t.Context(), "manual")
	if err != nil || it.Status != "failed" || it.Error != CodeNoRoom || !slices.Equal(told, []string{CodeNoRoom}) {
		t.Fatalf("%+v %v %v", it, err, told)
	}
	st := svc.Status(t.Context(), "off", Keep{1, 1})
	if st.Free != 10 || st.Needed <= 10 {
		t.Fatalf("%+v", st)
	}
	free = 1 << 40
	full, err := svc.Create(t.Context(), "manual")
	if err != nil || full.Status != "done" {
		t.Fatalf("%+v %v", full, err)
	}
	free = 10
	r, err := svc.Restore(t.Context(), full.ID, RestoreRequest{})
	if err != nil || r.Copy != "" || r.CopySkipped != CodeNoRoom || !r.NeedsRestart {
		t.Fatalf("%+v %v", r, err)
	}
	free = svc.Status(t.Context(), "off", Keep{1, 1}).Needed + full.Size - 1
	if r, err = svc.Restore(t.Context(), full.ID, RestoreRequest{}); err != nil || r.CopySkipped != CodeNoRoom {
		t.Fatalf("the copy takes the room of the restore: %+v %v", r, err)
	}
	devs := &FakeDevices{Err: fleet.ErrNoSpace}
	svc.SetDevices(devs)
	if _, err := svc.CreatePhone(t.Context(), "image"); err == nil || told[len(told)-1] != CodeNoRoom {
		t.Fatalf("%v %v", err, told)
	}
}

func TestARestoreBacksUpWhatIsHereFirst(t *testing.T) {
	t.Parallel()
	svc, _, _, c := setup(t)
	first, _ := svc.Create(t.Context(), "manual")
	c.t = c.t.Add(time.Minute)
	r, err := svc.Restore(t.Context(), first.ID, RestoreRequest{})
	if err != nil || r.Copy == "" || r.CopySkipped != "" {
		t.Fatalf("%+v %v", r, err)
	}
	if it, err := svc.Get(t.Context(), r.Copy); err != nil || it.Trigger != triggerRestore || it.Status != "done" || !there(svc.file(r.Copy)) {
		t.Fatalf("%+v %v", it, err)
	}
	if err := os.WriteFile(svc.file(first.ID), []byte("cut"), 0o600); err != nil {
		t.Fatal(err)
	}
	before := len(listed(t, svc))
	if _, err := svc.Restore(t.Context(), first.ID, RestoreRequest{}); err == nil {
		t.Fatal("a damaged archive was restored")
	}
	if got := len(listed(t, svc)); got != before {
		t.Fatalf("a restore that failed left its copy: %d, want %d", got, before)
	}
}

func TestPhoneCopiesHaveTheirOwnNumber(t *testing.T) {
	t.Parallel()
	svc, _, _, c := setup(t)
	svc.SetDevices(&FakeDevices{})
	for range 4 {
		c.t = c.t.Add(time.Minute)
		_, _ = svc.CreatePhone(t.Context(), "image")
		_, _ = svc.Create(t.Context(), "schedule")
	}
	c.t = c.t.Add(time.Minute)
	if _, err := svc.Start(t.Context(), true, nil); err != nil {
		t.Fatal(err)
	}
	svc.Wait()
	if _, err := svc.Prune(t.Context(), Keep{Server: 1, Phone: 3}); err != nil {
		t.Fatal(err)
	}
	of := func(o Of) int {
		l, err := svc.List(t.Context(), o, "", 50)
		if err != nil {
			t.Fatal(err)
		}
		return len(l.Items)
	}
	if s, p, all := of(OfServer), of(OfPhone), of(OfAll); s != 1 || p != 4 || all != 5 {
		t.Fatalf("%d of the server, %d of the phone, %d in all", s, p, all)
	}
	if st := svc.Status(t.Context(), "off", Keep{1, 3}); st.PhoneCount != 4 || st.Count != 5 || st.PhoneKeep != 3 {
		t.Fatalf("%+v", st)
	}
}

func TestADownloadedArchiveAndLooseCopiesAreListed(t *testing.T) {
	t.Parallel()
	svc, _, _, c := setup(t)
	it, _ := svc.Create(t.Context(), "manual")
	away := filepath.Join(svc.dir(), "popcan-"+it.ID+".tar.gz.pcbk")
	if err := os.Rename(svc.file(it.ID), away); err != nil {
		t.Fatal(err)
	}
	if err := svc.q.BackupDelete(t.Context(), it.ID); err != nil {
		t.Fatal(err)
	}
	svc.SetDevices(&FakeDevices{Loose: []PhoneCopy{{Ref: "snap1", Name: "Before the trip", Created: c.t.Add(-time.Hour)}}})
	for range 2 {
		if err := svc.Adopt(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	got := listed(t, svc)
	if len(got) != 2 || got[it.ID].Status != "done" || there(away) || !there(svc.file(it.ID)) {
		t.Fatalf("%+v", got)
	}
	l, _ := svc.List(t.Context(), OfPhone, "", 5)
	if len(l.Items) != 1 || l.Items[0].Devices[0].Ref != "snap1" || l.Items[0].Devices[0].Name != "Before the trip" || l.Items[0].Trigger != triggerManual {
		t.Fatalf("%+v", l.Items)
	}
}

func TestAClosingServerCutsABackupOff(t *testing.T) {
	t.Parallel()
	svc, _, _, _ := setup(t)
	svc.OnFailure(func(context.Context, string, string) { t.Error("the owner is told of a restart") })
	svc.stop()
	it, err := svc.Start(t.Context(), false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Close(); err != nil {
		t.Fatal(err)
	}
	if got, err := svc.Get(t.Context(), it.ID); err != nil || got.Status != "failed" || got.Error != codeInterrupted || there(svc.file(it.ID)) || svc.Running() {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestAPIPhoneCopiesAndTheSavedKey(t *testing.T) {
	t.Parallel()
	e := apitest.New(t)
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	svc := New(e.Store.DB, e.Store.Q, t.TempDir(), "test", func() time.Time { return now })
	svc.SetDevices(&FakeDevices{})
	saved := ""
	Register(e.API, svc, &signIns{at: now}, Settings{
		Schedule: func(context.Context) string { return "off" },
		Keep:     func(context.Context) Keep { return Keep{3, 3} },
		Window:   func(context.Context) time.Duration { return 10 * time.Minute },
		SavedKey: func(context.Context) string { return saved },
		SaveKey:  func(_ context.Context, id string) error { saved = id; return nil },
	})
	e.Start()
	e.Owner()
	k := keyOf(t, svc)
	if c, b := e.Do(http.MethodPost, "/api/v1/backups-key-check", `{"recoveryKey":"`+k.RecoveryKey+`"}`); c != 200 || saved != k.KeyID {
		t.Fatalf("%d %s", c, b)
	}
	if _, b := e.Do(http.MethodGet, "/api/v1/backups-status", ""); !strings.Contains(b, `"saved":true`) {
		t.Fatal(b)
	}
	_, tok, _ := e.Auth.CreateAPIToken(t.Context(), "agent", []string{"backups.*"})
	owner := e.Token
	e.Token = tok
	if c, _ := e.Do(http.MethodPost, "/api/v1/backups", `{"phone":true}`); c != http.StatusForbidden {
		t.Fatalf("a token stops the phone: %d", c)
	}
	e.Token = owner
	if c, b := e.Do(http.MethodPost, "/api/v1/backups", `{"phone":true}`); c != 200 || !strings.Contains(b, `"phoneOnly":true`) {
		t.Fatalf("%d %s", c, b)
	}
	svc.Wait()
	for of, want := range map[string]int{"phone": 1, "server": 0} {
		if c, b := e.Do(http.MethodGet, "/api/v1/backups?of="+of, ""); c != 200 || strings.Count(b, `"trigger":`) != want {
			t.Fatalf("%s: %d %s", of, c, b)
		}
	}
	if c, _ := e.Do(http.MethodGet, "/api/v1/backups?of=other", ""); c != 422 {
		t.Fatal(c)
	}
}

func TestTheDiskIsFullInEveryWord(t *testing.T) {
	t.Parallel()
	if !noRoom(errors.Join(errors.New("x"), fleet.ErrNoSpace)) || noRoom(errors.New("x")) {
		t.Fatal("wrong")
	}
}
