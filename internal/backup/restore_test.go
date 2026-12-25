package backup

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
)

func TestPinnedBackups(t *testing.T) {
	t.Parallel()
	svc, _, _, c := setup(t)
	ctx := t.Context()
	first, _ := svc.Create(ctx, "manual")
	if p, err := svc.Pin(ctx, first.ID, true); err != nil || !p.Pinned {
		t.Fatalf("%+v %v", p, err)
	}
	for range 3 {
		c.t = c.t.Add(time.Minute)
		_, _ = svc.Create(ctx, "schedule")
	}
	if _, err := svc.Prune(ctx, Keep{1, 1}); err != nil {
		t.Fatal(err)
	}
	l, _ := svc.List(ctx, OfAll, "", 50)
	if len(l.Items) != 2 || l.Items[1].ID != first.ID {
		t.Fatalf("%+v", l.Items)
	}
	if err := svc.Delete(ctx, first.ID); !errors.Is(err, ErrPinned) {
		t.Fatal(err)
	}
	if _, err := svc.Pin(ctx, first.ID, false); err != nil {
		t.Fatal(err)
	}
	if err := svc.Delete(ctx, first.ID); err != nil {
		t.Fatal(err)
	}
	svc.lim = Limits{Entries: 10, Bytes: 10}
	failed, _ := svc.Create(ctx, "manual")
	if _, err := svc.Pin(ctx, failed.ID, true); !errors.Is(err, ErrNotDone) {
		t.Fatal(err)
	}
	if _, err := svc.Pin(ctx, "bk_nope", true); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestPhoneBackups(t *testing.T) {
	t.Parallel()
	svc, _, _, c := setup(t)
	ctx := t.Context()
	if _, err := svc.CreatePhone(ctx, "image"); !errors.Is(err, ErrInvalid) {
		t.Fatal("no devices wired")
	}
	devs := &FakeDevices{}
	svc.SetDevices(devs)
	for _, bad := range []string{"", "app:", "app:../x", "app:com.example/x", "other", "app:" + strings.Repeat("a", 300), "app:com.example\u202e"} {
		if _, err := svc.CreatePhone(ctx, bad); !errors.Is(err, ErrInvalid) {
			t.Fatalf("label %q accepted", bad)
		}
	}
	full, _ := svc.Create(ctx, "manual")
	c.t = c.t.Add(time.Minute)
	one, err := svc.CreatePhone(ctx, "app:com.example.notes")
	if err != nil || one.Trigger != "before-update" || !one.PhoneOnly || len(one.Devices) != 1 || one.Devices[0].Device != "phone" || one.Devices[0].Name != "Phone" || one.Label != "app:com.example.notes" {
		t.Fatalf("%+v %v", one, err)
	}
	if _, _, err := svc.Open(ctx, one.ID); !errors.Is(err, ErrNoArchive) {
		t.Fatal(err)
	}
	if r, err := svc.Restore(ctx, one.ID, RestoreRequest{}); err != nil || !r.PhoneOnly || len(devs.Restored) != 1 || devs.Restored[0][0].Ref != one.ID+"/phone" {
		t.Fatalf("%+v %v %+v", r, err, devs.Restored)
	}
	if svc.Pending() != "" {
		t.Fatal("a phone restore staged the server")
	}
	_, _ = svc.Create(ctx, "manual")
	if _, err := svc.Restore(ctx, full.ID, RestoreRequest{PhoneOnly: true}); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	for range 3 {
		c.t = c.t.Add(time.Minute)
		_, _ = svc.CreatePhone(ctx, "image")
	}
	if _, err := svc.Prune(ctx, Keep{2, 2}); err != nil {
		t.Fatal(err)
	}
	l, _ := svc.List(ctx, OfAll, "", 50)
	var fullCount, phoneCount int
	for _, it := range l.Items {
		if it.PhoneOnly {
			phoneCount++
		} else {
			fullCount++
		}
	}
	if fullCount != 2 || phoneCount != 2 {
		t.Fatalf("full %d phone %d", fullCount, phoneCount)
	}
	devs.Err = errors.New("boom")
	var codes []string
	svc.OnFailure(func(_ context.Context, _, code string) { codes = append(codes, code) })
	if _, err := svc.CreatePhone(ctx, "image"); err == nil || len(codes) != 1 {
		t.Fatal("a failed phone backup must fail the update", err)
	}
}

func TestStartRestoreProgress(t *testing.T) {
	t.Parallel()
	svc, _, _, _ := setup(t)
	ctx := t.Context()
	devs := &FakeDevices{}
	svc.SetDevices(devs)
	full, _ := svc.CreatePhone(ctx, "image")
	devs.Hold = make(chan struct{})
	st, err := svc.StartRestore(ctx, full.ID, RestoreRequest{PhoneOnly: true})
	if err != nil || !st.PhoneOnly || st.Progress != nil {
		t.Fatalf("%+v %v", st, err)
	}
	if _, err := svc.StartRestore(ctx, full.ID, RestoreRequest{}); !errors.Is(err, ErrBusy) {
		t.Fatal("two restores at once")
	}
	if _, err := svc.Create(ctx, "manual"); !errors.Is(err, ErrBusy) {
		t.Fatal("backup during a restore")
	}
	if s := svc.Status(ctx, "off", Keep{3, 3}); s.Restoring == nil || s.Restoring.ID != full.ID || !s.Running {
		t.Fatalf("%+v", s)
	}
	close(devs.Hold)
	svc.Wait()
	s := svc.Status(ctx, "off", Keep{3, 3})
	if s.Restoring != nil || s.LastRestore == nil || !s.LastRestore.PhoneOnly || s.LastRestore.Error != "" || s.Running {
		t.Fatalf("%+v", s)
	}
	devs.Hold = nil
	devs.Err = errors.New("boom")
	if _, err := svc.StartRestore(ctx, full.ID, RestoreRequest{}); err != nil {
		t.Fatal(err)
	}
	svc.Wait()
	if s := svc.Status(ctx, "off", Keep{3, 3}); s.LastRestore == nil || s.LastRestore.Error != "failed" || s.LastRestore.NeedsRestart {
		t.Fatalf("%+v", s.LastRestore)
	}
}

func TestAPIPin(t *testing.T) {
	t.Parallel()
	e := apitest.New(t)
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	svc := New(e.Store.DB, e.Store.Q, t.TempDir(), "test", func() time.Time { return now })
	si := &signIns{at: now}
	Register(e.API, svc, si, Settings{
		Schedule: func(context.Context) string { return "off" },
		Keep:     func(context.Context) Keep { return Keep{3, 3} },
		Window:   func(context.Context) time.Duration { return 10 * time.Minute },
	})
	e.Start()
	e.Owner()
	c, body := e.Do(http.MethodPost, "/api/v1/backups", "")
	var it BackupItem
	if json.Unmarshal([]byte(body), &it) != nil || c != 200 {
		t.Fatalf("%d %s", c, body)
	}
	svc.Wait()
	if c, _ := e.Do(http.MethodPut, "/api/v1/backups/"+it.ID+"/pin", `{"pinned":true}`); c != 200 {
		t.Fatalf("pin %d", c)
	}
	if c, _ := e.Do(http.MethodDelete, "/api/v1/backups/"+it.ID, ""); c != 409 {
		t.Fatalf("delete pinned %d", c)
	}
	_, tok, _ := e.Auth.CreateAPIToken(t.Context(), "agent", []string{"backups.*"})
	e.Token = tok
	if c, _ := e.Do(http.MethodPut, "/api/v1/backups/"+it.ID+"/pin", `{"pinned":false}`); c != 403 {
		t.Fatalf("a token unpins: %d", c)
	}
}
