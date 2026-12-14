package backup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
)

func TestEncryptedBackups(t *testing.T) {
	svc, _, _, c := setup(t)
	ctx := t.Context()
	k, err := svc.CreateKey(ctx)
	if err != nil {
		t.Fatal(err)
	}
	it, err := svc.Create(ctx, "manual")
	if err != nil || !it.Encrypted || it.KeyID != k.KeyID {
		t.Fatalf("%+v %v", it, err)
	}
	b, _ := os.ReadFile(svc.file(it.ID))
	if !bytes.HasPrefix(b, []byte(cryptMagic)) || bytes.Contains(b, []byte("SQLite format 3")) {
		t.Fatal("archive is not encrypted")
	}
	if st := svc.Status(ctx, "off", 3); st.EncryptKeyID != k.KeyID {
		t.Fatalf("%+v", st)
	}
	other, _ := svc.CreateKey(ctx)
	for _, key := range []string{"", "nonsense", other.RecoveryKey} {
		if _, err := svc.Restore(ctx, it.ID, RestoreRequest{RecoveryKey: key}); !errors.Is(err, ErrKey) {
			t.Fatalf("%q: %v", key, err)
		}
	}
	if svc.Pending() != "" {
		t.Fatal("staged without the key")
	}
	r, err := svc.Restore(ctx, it.ID, RestoreRequest{RecoveryKey: strings.ToLower(k.RecoveryKey)})
	if err != nil || !r.NeedsRestart || svc.Pending() != it.ID {
		t.Fatalf("%+v %v", r, err)
	}
	if err := svc.CancelRestore(); err != nil {
		t.Fatal(err)
	}
	f, _ := os.OpenFile(svc.file(it.ID), os.O_WRONLY, 0)
	_, _ = f.WriteAt([]byte{0xff}, int64(headerLen+10))
	_ = f.Close()
	if _, err := svc.Restore(ctx, it.ID, RestoreRequest{RecoveryKey: k.RecoveryKey}); !errors.Is(err, ErrArchive) {
		t.Fatalf("tampered archive %v", err)
	}
	if err := svc.DeleteKey(ctx); err != nil {
		t.Fatal(err)
	}
	c.t = c.t.Add(time.Minute)
	plain, _ := svc.Create(ctx, "manual")
	if plain.Encrypted {
		t.Fatal("still encrypting")
	}
	if _, err := svc.Restore(ctx, plain.ID, RestoreRequest{}); err != nil {
		t.Fatal(err)
	}
}

func TestPinnedBackups(t *testing.T) {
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
	if _, err := svc.Prune(ctx, 1); err != nil {
		t.Fatal(err)
	}
	l, _ := svc.List(ctx, "", 50)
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
	svc.SetDevices(&FakeDevices{Err: errors.New("boom")})
	failed, _ := svc.Create(ctx, "manual")
	if _, err := svc.Pin(ctx, failed.ID, true); !errors.Is(err, ErrNotDone) {
		t.Fatal(err)
	}
	if _, err := svc.Pin(ctx, "bk_nope", true); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestPhoneBackups(t *testing.T) {
	svc, _, _, c := setup(t)
	ctx := t.Context()
	if _, err := svc.CreatePhone(ctx, "image"); !errors.Is(err, ErrInvalid) {
		t.Fatal("no devices wired")
	}
	devs := &FakeDevices{Snaps: []BackupDeviceSnapshot{{Device: "phone"}}}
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
	if r, err := svc.Restore(ctx, full.ID, RestoreRequest{PhoneOnly: true}); err != nil || !r.PhoneOnly || len(devs.Restored[1]) != 1 || devs.Restored[1][0].Device != "phone" {
		t.Fatalf("%+v %v %+v", r, err, devs.Restored)
	}
	svc.SetDevices(&FakeDevices{})
	empty, _ := svc.Create(ctx, "manual")
	if _, err := svc.Restore(ctx, empty.ID, RestoreRequest{PhoneOnly: true}); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	svc.SetDevices(devs)
	for range 3 {
		c.t = c.t.Add(time.Minute)
		_, _ = svc.CreatePhone(ctx, "image")
	}
	if _, err := svc.Prune(ctx, 2); err != nil {
		t.Fatal(err)
	}
	l, _ := svc.List(ctx, "", 50)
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
	svc, _, _, _ := setup(t)
	ctx := t.Context()
	devs := &FakeDevices{Snaps: []BackupDeviceSnapshot{{Device: "phone"}}}
	svc.SetDevices(devs)
	full, _ := svc.Create(ctx, "manual")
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
	if s := svc.Status(ctx, "off", 3); s.Restoring == nil || s.Restoring.ID != full.ID || !s.Running {
		t.Fatalf("%+v", s)
	}
	close(devs.Hold)
	svc.Wait()
	s := svc.Status(ctx, "off", 3)
	if s.Restoring != nil || s.LastRestore == nil || !s.LastRestore.PhoneOnly || s.LastRestore.Error != "" || s.Running {
		t.Fatalf("%+v", s)
	}
	devs.Hold = nil
	devs.Err = errors.New("boom")
	if _, err := svc.StartRestore(ctx, full.ID, RestoreRequest{}); err != nil {
		t.Fatal(err)
	}
	svc.Wait()
	if s := svc.Status(ctx, "off", 3); s.LastRestore == nil || s.LastRestore.Error != "failed" || s.LastRestore.NeedsRestart {
		t.Fatalf("%+v", s.LastRestore)
	}
}

func TestRestoreLegacyMultiDeviceManifest(t *testing.T) {
	svc, _, _, _ := setup(t)
	ctx := t.Context()
	devs := &FakeDevices{Snaps: []BackupDeviceSnapshot{{Device: "pixel-b", Size: 2}, {Device: "pixel-a", Size: 1}}}
	svc.SetDevices(devs)
	it, err := svc.Create(ctx, "manual")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Restore(ctx, it.ID, RestoreRequest{PhoneOnly: true}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("multi-device without phone snapshot: %v", err)
	}
	r, err := svc.Restore(ctx, it.ID, RestoreRequest{})
	if err != nil || !r.NeedsRestart || len(devs.Restored) != 1 || len(devs.Restored[0]) != 2 {
		t.Fatalf("full restore of multi-device manifest: %+v %v %+v", r, err, devs.Restored)
	}
}

func TestAPIPinKeyAndDevices(t *testing.T) {
	e := apitest.New(t)
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	svc := New(e.Store.DB, e.Store.Q, t.TempDir(), "test", func() time.Time { return now })
	si := &signIns{at: now}
	Register(e.API, svc, si, Settings{
		Schedule: func(context.Context) string { return "off" },
		Keep:     func(context.Context) int { return 3 },
		Window:   func(context.Context) time.Duration { return 10 * time.Minute },
	})
	e.Start()
	e.Owner()
	var k BackupKeyCreated
	c, body := e.Do(http.MethodPost, "/api/v1/backups-key", "")
	if c != 200 || json.Unmarshal([]byte(body), &k) != nil || !strings.HasPrefix(k.RecoveryKey, "PCBK1-") {
		t.Fatalf("%d %s", c, body)
	}
	_, body = e.Do(http.MethodPost, "/api/v1/backups", "")
	var it BackupItem
	_ = json.Unmarshal([]byte(body), &it)
	if !it.Encrypted {
		t.Fatalf("%s", body)
	}
	if c, b := e.Do(http.MethodPost, "/api/v1/backups/"+it.ID+"/restore", `{}`); c != 422 {
		t.Fatalf("restore without key %d %s", c, b)
	}
	if c, b := e.Do(http.MethodPost, "/api/v1/backups/"+it.ID+"/restore", `{"recoveryKey":"`+strings.Repeat("A", 300)+`"}`); c != 422 {
		t.Fatalf("oversized key %d %s", c, b)
	}
	if c, _ := e.Do(http.MethodPut, "/api/v1/backups/"+it.ID+"/pin", `{"pinned":true}`); c != 200 {
		t.Fatalf("pin %d", c)
	}
	if c, _ := e.Do(http.MethodDelete, "/api/v1/backups/"+it.ID, ""); c != 409 {
		t.Fatalf("delete pinned %d", c)
	}
	si.at = now.Add(-time.Hour)
	if c, _ := e.Do(http.MethodPost, "/api/v1/backups-key", ""); c != http.StatusPreconditionRequired {
		t.Fatalf("stale key %d", c)
	}
	if c, _ := e.Do(http.MethodDelete, "/api/v1/backups-key", ""); c != http.StatusPreconditionRequired {
		t.Fatalf("stale key delete %d", c)
	}
	si.at = now
	_, tok, _ := e.Auth.CreateAPIToken(t.Context(), "agent", []string{"backups.*"})
	owner := e.Token
	e.Token = tok
	for _, r := range [][3]string{{http.MethodPost, "/api/v1/backups-key", ""}, {http.MethodDelete, "/api/v1/backups-key", ""}, {http.MethodPut, "/api/v1/backups/" + it.ID + "/pin", `{"pinned":false}`}} {
		if c, _ := e.Do(r[0], r[1], r[2]); c != 403 {
			t.Fatalf("token %s %s: %d", r[0], r[1], c)
		}
	}
	e.Token = owner
	if c, b := e.Do(http.MethodPost, "/api/v1/backups/"+it.ID+"/restore", `{"recoveryKey":"`+k.RecoveryKey+`"}`); c != 200 {
		t.Fatalf("restore %d %s", c, b)
	}
	svc.Wait()
	if c, b := e.Do(http.MethodGet, "/api/v1/backups-status", ""); !strings.Contains(b, `"encryptKeyId":"`+k.KeyID) || !strings.Contains(b, `"pendingRestore"`) {
		t.Fatalf("%d %s", c, b)
	}
	if c, _ := e.Do(http.MethodDelete, "/api/v1/backups-key", ""); c != 204 && c != 200 {
		t.Fatalf("key delete %d", c)
	}
}
