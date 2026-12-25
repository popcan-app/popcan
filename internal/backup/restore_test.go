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
	one, err := svc.CreatePhone(ctx, "app:com.example.notes")
	if err != nil || one.Trigger != "before-update" || !one.PhoneOnly || len(one.Devices) != 1 || one.Devices[0].Device != "phone" || one.Devices[0].Name != "Phone" || one.Label != "app:com.example.notes" {
		t.Fatalf("%+v %v", one, err)
	}
	if _, err := svc.StartRestore(ctx, one.ID); err != nil {
		t.Fatal(err)
	}
	svc.Wait()
	if len(devs.Restored) != 1 || devs.Restored[0][0].Ref != one.ID+"/phone" || there(svc.staging()) {
		t.Fatalf("%+v", devs.Restored)
	}
	for range 3 {
		c.t = c.t.Add(time.Minute)
		_, _ = svc.CreatePhone(ctx, "image")
	}
	if _, err := svc.Prune(ctx, 2); err != nil {
		t.Fatal(err)
	}
	if n := len(listed(t, svc)); n != 2 {
		t.Fatal(n)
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
	st, err := svc.StartRestore(ctx, full.ID)
	if err != nil || !st.PhoneOnly {
		t.Fatalf("%+v %v", st, err)
	}
	if _, err := svc.StartRestore(ctx, full.ID); !errors.Is(err, ErrBusy) {
		t.Fatal("two restores at once")
	}
	if _, err := popcanOf(t, svc).CreateNow(ctx); !errors.Is(err, ErrBusy) {
		t.Fatal("backup during a restore")
	}
	if s := svc.Status(ctx, 3); s.Restoring == nil || s.Restoring.ID != full.ID || !s.Running {
		t.Fatalf("%+v", s)
	}
	close(devs.Hold)
	svc.Wait()
	s := svc.Status(ctx, 3)
	if s.Restoring != nil || s.LastRestore == nil || !s.LastRestore.PhoneOnly || s.LastRestore.Error != "" || s.Running {
		t.Fatalf("%+v", s)
	}
	devs.Hold = nil
	devs.Err = errors.New("boom")
	if _, err := svc.StartRestore(ctx, full.ID); err != nil {
		t.Fatal(err)
	}
	svc.Wait()
	if s := svc.Status(ctx, 3); s.LastRestore == nil || s.LastRestore.Error != "failed" {
		t.Fatalf("%+v", s.LastRestore)
	}
}

func TestAPI(t *testing.T) {
	t.Parallel()
	e := apitest.New(t)
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	svc := New(e.Store.DB, e.Store.Q, t.TempDir(), func() time.Time { return now })
	svc.SetDevices(&FakeDevices{})
	si := &signIns{at: now}
	Register(e.API, svc, si, Settings{Keep: func(context.Context) int { return 3 }, Window: func(context.Context) time.Duration { return 10 * time.Minute }})
	e.Start()
	e.Owner()
	owner := e.Token
	_, token, _ := e.Auth.CreateAPIToken(t.Context(), "agent", []string{"backups.*"})
	do := func(as, method, path, body string, want int) string {
		t.Helper()
		e.Token = as
		c, b := e.Do(method, "/api/v1/"+path, body)
		if c != want && (want != 200 || c != 204) {
			t.Fatalf("%s %s: %d %s", method, path, c, b)
		}
		return b
	}
	do(token, http.MethodPost, "backups", `{"phone":true}`, 403)
	for _, body := range []string{"", "{}", `{"phone":false}`} {
		do(owner, http.MethodPost, "backups", body, 422)
	}
	var it BackupItem
	if b := do(owner, http.MethodPost, "backups", `{"phone":true}`, 200); json.Unmarshal([]byte(b), &it) != nil || it.Status != "running" || !it.PhoneOnly {
		t.Fatal(b)
	}
	svc.Wait()
	if b := do(token, http.MethodGet, "backups?of=phone", "", 200); strings.Count(b, `"trigger":`) != 1 {
		t.Fatal(b)
	}
	do(token, http.MethodGet, "backups?of=server", "", 422)
	if b := do(token, http.MethodGet, "backups-status", "", 200); !strings.Contains(b, `"phoneCount":1`) {
		t.Fatal(b)
	}
	si.at = now.Add(-time.Hour)
	do(owner, http.MethodPost, "backups/"+it.ID+"/restore", "", http.StatusPreconditionRequired)
	si.at = now
	for _, r := range [][3]string{{http.MethodPost, "/restore", ""}, {http.MethodDelete, "", ""}, {http.MethodPut, "/pin", `{"pinned":true}`}} {
		do(token, r[0], "backups/"+it.ID+r[1], r[2], 403)
	}
	do(owner, http.MethodPost, "backups/"+it.ID+"/restore", "", 200)
	svc.Wait()
	if b := do(owner, http.MethodGet, "backups-status", "", 200); !strings.Contains(b, `"lastRestore":{`) || strings.Contains(b, `"restoring"`) {
		t.Fatal(b)
	}
	do(owner, http.MethodPut, "backups/"+it.ID+"/pin", `{"pinned":true}`, 200)
	do(owner, http.MethodDelete, "backups/"+it.ID, "", 409)
	do(owner, http.MethodPut, "backups/"+it.ID+"/pin", `{"pinned":false}`, 200)
	do(owner, http.MethodDelete, "backups/"+it.ID, "", 200)
	do(owner, http.MethodGet, "backups/bk_nope", "", 404)
}
