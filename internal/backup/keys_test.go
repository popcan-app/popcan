package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
)

func keyOf(t *testing.T, svc *Service) BackupKeyShown {
	t.Helper()
	if err := svc.EnsureKey(t.Context()); err != nil {
		t.Fatal(err)
	}
	keys, err := svc.keys.list()
	if err != nil || !keys[0].Current {
		t.Fatalf("%+v %v", keys, err)
	}
	k, err := svc.ShowKey(keys[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestABackupIsEncryptedWithoutBeingAsked(t *testing.T) {
	t.Parallel()
	svc, _, data, _ := setup(t)
	it, err := svc.Create(t.Context(), "manual")
	if err != nil || it.Status != "done" || it.KeyID == "" || !it.KeyHere {
		t.Fatalf("%+v %v", it, err)
	}
	if k := keyOf(t, svc); k.KeyID != it.KeyID {
		t.Fatal("encrypted to another key")
	}
	b, _ := os.ReadFile(svc.file(it.ID))
	if !bytes.HasPrefix(b, []byte(cryptMagic)) || bytes.Contains(b, []byte("SQLite format 3")) {
		t.Fatal("the archive is readable")
	}
	files, _ := os.ReadDir(filepath.Join(data, dirKeys))
	if len(files) != 3 {
		t.Fatalf("%v", files)
	}
	for _, f := range files {
		if info, err := f.Info(); err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("%s: %v %v", f.Name(), info.Mode(), err)
		}
	}
	if r, err := svc.Restore(t.Context(), it.ID, RestoreRequest{}); err != nil || !r.NeedsRestart {
		t.Fatalf("a restore on the same server asks for the key: %+v %v", r, err)
	}
}

func TestNoBackupHoldsTheKey(t *testing.T) {
	t.Parallel()
	svc, _, data, _ := setup(t)
	svc.SetSource(packed{t: t})
	put(t, filepath.Join(data, nameKey), "stash")
	put(t, filepath.Join(data, dirSkills, "a.md"), "skill")
	k := keyOf(t, svc)
	if err := os.Symlink(filepath.Join(data, dirKeys), filepath.Join(data, dirSkills, "keys")); err != nil {
		t.Fatal(err)
	}
	it, err := svc.Create(t.Context(), "manual")
	if err != nil || it.Status != "done" {
		t.Fatalf("%+v %v", it, err)
	}
	f, _ := os.Open(svc.file(it.ID))
	defer f.Close()
	var plain bytes.Buffer
	if err := Decrypt(&plain, f, k.RecoveryKey); err != nil {
		t.Fatal(err)
	}
	gz, err := gzip.NewReader(&plain)
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	seen := 0
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}
		seen++
		if strings.Contains(h.Name, dirKeys) || strings.Contains(h.Name, "/keys") || bytes.Contains(b, []byte(k.RecoveryKey)) || bytes.Contains(b, []byte("backup_key")) {
			t.Fatalf("%s holds the backup key", h.Name)
		}
	}
	if seen < 5 {
		t.Fatalf("only %d files were looked at", seen)
	}
}

func TestAKeyThatCannotBeReadFailsTheBackup(t *testing.T) {
	t.Parallel()
	for name, spoil := range map[string]func(dir, id string) error{
		"no current key":       func(dir, _ string) error { return os.Remove(filepath.Join(dir, fileCurrent)) },
		"junk as current":      func(dir, _ string) error { return os.WriteFile(filepath.Join(dir, fileCurrent), []byte("../x"), 0o600) },
		"no public half":       func(dir, id string) error { return os.Remove(filepath.Join(dir, id+extPublic)) },
		"damaged public half":  func(dir, id string) error { return os.WriteFile(filepath.Join(dir, id+extPublic), []byte("{}"), 0o600) },
		"damaged private half": func(dir, id string) error { return os.WriteFile(filepath.Join(dir, id+extPrivate), nil, 0o600) },
		"private half too long": func(dir, id string) error {
			return os.WriteFile(filepath.Join(dir, id+extPrivate), make([]byte, 1<<20), 0o600)
		},
		"the folder is gone": func(dir, _ string) error { return os.RemoveAll(dir) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			svc, _, data, c := setup(t)
			ctx := t.Context()
			var codes []string
			svc.OnFailure(func(_ context.Context, _, code string) { codes = append(codes, code) })
			if it, err := svc.Create(ctx, "manual"); err != nil || it.Status != "done" {
				t.Fatalf("%+v %v", it, err)
			}
			if err := spoil(filepath.Join(data, dirKeys), keyOf(t, svc).KeyID); err != nil {
				t.Fatal(err)
			}
			c.t = c.t.Add(time.Minute)
			it, err := svc.Create(ctx, "schedule")
			if err != nil || it.Status != "failed" || it.Error != CodeKey || len(codes) != 1 || codes[0] != CodeKey {
				t.Fatalf("%+v %v %v", it, err, codes)
			}
			if left, _ := filepath.Glob(filepath.Join(data, "backups", "*")); len(left) != 1 {
				t.Fatalf("written anyway: %v", left)
			}
			if st := svc.Status(ctx, "off", Keep{3, 3}); !st.KeyBroken {
				t.Fatalf("%+v", st)
			}
			if _, err := svc.CreateKey(); err != nil {
				t.Fatal(err)
			}
			if it, err := svc.Create(ctx, "manual"); err != nil || it.Status != "done" || svc.Status(ctx, "off", Keep{3, 3}).KeyBroken {
				t.Fatalf("a new key does not mend it: %+v %v", it, err)
			}
		})
	}
}

func TestANewKeyKeepsTheOldOne(t *testing.T) {
	t.Parallel()
	svc, _, _, c := setup(t)
	ctx := t.Context()
	first, err := svc.Create(ctx, "manual")
	if err != nil {
		t.Fatal(err)
	}
	old := keyOf(t, svc)
	c.t = c.t.Add(time.Minute)
	made, err := svc.CreateKey()
	if err != nil {
		t.Fatal(err)
	}
	second, _ := svc.Create(ctx, "manual")
	if first.KeyID != old.KeyID || second.KeyID != made.KeyID || first.KeyID == second.KeyID {
		t.Fatal("the backups do not say which key they use")
	}
	keys := svc.Status(ctx, "off", Keep{3, 3}).Keys
	if len(keys) != 2 || keys[0].ID != made.KeyID || !keys[0].Current || keys[1].ID != old.KeyID || keys[1].Current || !keys[1].OnServer {
		t.Fatalf("%+v", keys)
	}
	for _, tc := range []struct {
		typed string
		want  BackupKeyCheck
	}{
		{strings.ToLower(old.RecoveryKey), BackupKeyCheck{Valid: true, KeyID: old.KeyID, Backups: 1}},
		{" " + made.RecoveryKey + "\n", BackupKeyCheck{Valid: true, KeyID: made.KeyID, Current: true, Backups: 1}},
		{made.RecoveryKey[:len(made.RecoveryKey)-1], BackupKeyCheck{}},
		{"", BackupKeyCheck{}},
	} {
		if got, err := svc.CheckKey(ctx, tc.typed); err != nil || got != tc.want {
			t.Fatalf("%+v %v, want %+v", got, err, tc.want)
		}
	}
	if _, err := svc.Restore(ctx, first.ID, RestoreRequest{}); err != nil {
		t.Fatal("the old key was lost:", err)
	}
	if err := svc.HideKey(old.KeyID, old.RecoveryKey); err != nil {
		t.Fatal(err)
	}
	if keys := svc.Status(ctx, "off", Keep{3, 3}).Keys; len(keys) != 1 {
		t.Fatalf("%+v", keys)
	}
}

func TestAHiddenKeyIsGone(t *testing.T) {
	t.Parallel()
	svc, _, data, c := setup(t)
	ctx := t.Context()
	before, err := svc.Create(ctx, "manual")
	if err != nil {
		t.Fatal(err)
	}
	k := keyOf(t, svc)
	other, _, _ := GenerateKey(svc.rand)
	for _, wrong := range []string{"", "nonsense", other, k.RecoveryKey[:len(k.RecoveryKey)-1], k.RecoveryKey[len(k.RecoveryKey)-8:]} {
		if err := svc.HideKey(k.KeyID, wrong); !errors.Is(err, ErrKey) {
			t.Fatalf("hidden with a wrong copy: %v", err)
		}
	}
	if err := svc.HideKey("../../stash", k.RecoveryKey); !errors.Is(err, ErrKeyHidden) {
		t.Fatal(err)
	}
	if _, err := svc.ShowKey(k.KeyID); err != nil {
		t.Fatal("a wrong copy took the key away:", err)
	}
	if err := svc.HideKey(k.KeyID, strings.ToLower(k.RecoveryKey)); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ShowKey(k.KeyID); !errors.Is(err, ErrKeyHidden) {
		t.Fatal(err)
	}
	if err := filepath.WalkDir(data, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if b, err := os.ReadFile(p); err != nil || bytes.Contains(b, []byte(k.RecoveryKey)) {
			t.Errorf("%s still holds the key: %v", p, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	c.t = c.t.Add(time.Minute)
	after, err := svc.Create(ctx, "manual")
	if err != nil || after.Status != "done" || after.KeyID != k.KeyID || after.KeyHere {
		t.Fatalf("%+v %v", after, err)
	}
	if err := svc.EnsureKey(ctx); err != nil {
		t.Fatal(err)
	}
	if keys := svc.Status(ctx, "off", Keep{3, 3}).Keys; len(keys) != 1 || keys[0].ID != k.KeyID || keys[0].OnServer {
		t.Fatalf("%+v", keys)
	}
	for _, id := range []string{before.ID, after.ID} {
		for _, wrong := range []string{"", "nonsense", other} {
			if _, err := svc.Restore(ctx, id, RestoreRequest{RecoveryKey: wrong}); !errors.Is(err, ErrKey) {
				t.Fatalf("%q: %v", wrong, err)
			}
		}
		if svc.Pending() != "" {
			t.Fatal("staged without the key")
		}
		if _, err := svc.Restore(ctx, id, RestoreRequest{RecoveryKey: k.RecoveryKey}); err != nil || svc.Pending() != id {
			t.Fatal(err)
		}
		if err := svc.CancelRestore(); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile(svc.file(after.ID))
	if err != nil {
		t.Fatal(err)
	}
	raw[headerLen+10] ^= 0xff
	if err := os.WriteFile(svc.file(after.ID), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Restore(ctx, after.ID, RestoreRequest{RecoveryKey: k.RecoveryKey}); !errors.Is(err, ErrArchive) {
		t.Fatalf("tampered archive %v", err)
	}
}

func TestKeysHaveALimit(t *testing.T) {
	t.Parallel()
	svc, _, data, _ := setup(t)
	k := keyOf(t, svc)
	for i := range maxKeys - 1 {
		put(t, filepath.Join(data, dirKeys, strings.Repeat("0", 14)+string("0123456789abcdef"[i/16])+string("0123456789abcdef"[i%16])+extPrivate), "x")
	}
	if _, err := svc.CreateKey(); !errors.Is(err, ErrKeyLimit) {
		t.Fatal(err)
	}
	if err := svc.HideKey(k.KeyID, k.RecoveryKey); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateKey(); err != nil {
		t.Fatal(err)
	}
}

func TestAnUnencryptedArchiveIsNotRead(t *testing.T) {
	t.Parallel()
	svc, _, _, c := setup(t)
	c.t = time.Now().Add(time.Hour)
	it, err := svc.Create(t.Context(), "manual")
	if err != nil {
		t.Fatal(err)
	}
	m, _ := json.Marshal(Manifest{Format: Format, ID: it.ID})
	raw := archive(t, map[string][]byte{nameDB: sqliteHead, nameManifest: m}, []string{nameDB, nameManifest})
	if err := os.WriteFile(svc.file(it.ID), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Restore(t.Context(), it.ID, RestoreRequest{}); !errors.Is(err, ErrArchive) {
		t.Fatal(err)
	}
	if err := svc.q.BackupClear(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := svc.Adopt(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := listed(t, svc)[it.ID]; got.Status != "failed" || got.Error != codeDamaged {
		t.Fatalf("%+v", got)
	}
}

func TestABackupMovesToANewServerWithoutItsPhone(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	from, was, old, c := setup(t)
	from.SetDevices(&FakeDevices{})
	put(t, filepath.Join(old, nameKey), "old stash key")
	if _, err := was.DB.ExecContext(ctx, "INSERT INTO settings (key, value, updated_at) VALUES ('server.name', 'moved', 1)"); err != nil {
		t.Fatal(err)
	}
	it, err := from.Create(ctx, "manual")
	if err != nil {
		t.Fatal(err)
	}
	saved := keyOf(t, from)

	to, st, data, _ := setup(t)
	c.t = time.Now().Add(time.Hour)
	to.now = c.now
	here := &FakeDevices{}
	to.SetDevices(here)
	b, _ := os.ReadFile(from.file(it.ID))
	put(t, to.file(it.ID), string(b))
	if err := to.Adopt(ctx); err != nil {
		t.Fatal(err)
	}
	own := keyOf(t, to)
	if own.KeyID == saved.KeyID {
		t.Fatal("two servers with one key")
	}
	if got := listed(t, to)[it.ID]; got.Status != "done" || got.KeyHere || got.KeyID != saved.KeyID {
		t.Fatalf("%+v", got)
	}
	if _, err := to.Restore(ctx, it.ID, RestoreRequest{}); !errors.Is(err, ErrKey) {
		t.Fatal(err)
	}
	r, err := to.Restore(ctx, it.ID, RestoreRequest{RecoveryKey: saved.RecoveryKey})
	if err != nil || !r.NeedsRestart || !r.DevicesSkipped || len(here.Restored) != 0 {
		t.Fatalf("%+v %v", r, err)
	}
	to, st = restart(t, st, data, c.now)
	var v string
	if err := st.DB.QueryRowContext(ctx, "SELECT value FROM settings WHERE key = 'server.name'").Scan(&v); err != nil || v != "moved" {
		t.Fatalf("%q %v", v, err)
	}
	if got := text(filepath.Join(data, nameKey)); got != "old stash key" {
		t.Fatalf("%q", got)
	}
	if k := keyOf(t, to); k != own {
		t.Fatal("the restore changed the key of the server")
	}
}

func TestAPIKey(t *testing.T) {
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
	k := keyOf(t, svc)
	typed := `{"recoveryKey":"` + k.RecoveryKey + `"}`
	base := "/api/v1/backups-key"
	ops := map[string]string{base: "", base + "/" + k.KeyID + "/show": "", base + "-check": typed, base + "/" + k.KeyID + "/hide": typed}
	refused := func(who string, want int) {
		t.Helper()
		for path, body := range ops {
			if c, b := e.Do(http.MethodPost, path, body); c != want || strings.Contains(b, "PCBK1") {
				t.Fatalf("%s: %s answers %d", who, path, c)
			}
		}
	}
	si.at = now.Add(-time.Hour)
	refused("an old session", http.StatusPreconditionRequired)
	si.at = now
	_, tok, _ := e.Auth.CreateAPIToken(t.Context(), "agent", []string{"backups.*"})
	owner := e.Token
	e.Token = tok
	refused("a token", http.StatusForbidden)
	if c, b := e.Do(http.MethodGet, "/api/v1/backups-status", ""); c != 200 || strings.Contains(b, "PCBK1") || !strings.Contains(b, `"keys":[{"id":"`+k.KeyID) {
		t.Fatalf("%d %s", c, b)
	}
	e.Token = owner
	for range 2 {
		var got BackupKeyShown
		if c, b := e.Do(http.MethodPost, base+"/"+k.KeyID+"/show", ""); c != 200 || json.Unmarshal([]byte(b), &got) != nil || got != k {
			t.Fatalf("show %d", c)
		}
		if c, b := e.Do(http.MethodPost, base+"-check", typed); c != 200 || !strings.Contains(b, `"current":true`) {
			t.Fatalf("check %d %s", c, b)
		}
	}
	if c, _ := e.Do(http.MethodPost, base+"/"+k.KeyID+"/hide", `{"recoveryKey":"PCBK1-AAAA"}`); c != 422 {
		t.Fatalf("a wrong copy: %d", c)
	}
	if c, _ := e.Do(http.MethodPost, base+"/"+k.KeyID+"/hide", typed); c != 200 && c != 204 {
		t.Fatalf("hide %d", c)
	}
	if c, _ := e.Do(http.MethodPost, base+"/"+k.KeyID+"/show", ""); c != 404 {
		t.Fatalf("a hidden key: %d", c)
	}
	_, body := e.Do(http.MethodPost, "/api/v1/backups", "")
	var it BackupItem
	_ = json.Unmarshal([]byte(body), &it)
	svc.Wait()
	if it.KeyID != k.KeyID || it.KeyHere {
		t.Fatalf("%s", body)
	}
	if c, _ := e.Do(http.MethodPost, "/api/v1/backups/"+it.ID+"/restore", `{}`); c != 422 {
		t.Fatalf("restore without key %d", c)
	}
	if c, _ := e.Do(http.MethodPost, "/api/v1/backups/"+it.ID+"/restore", `{"recoveryKey":"`+strings.Repeat("A", 300)+`"}`); c != 422 {
		t.Fatalf("oversized key %d", c)
	}
	if c, b := e.Do(http.MethodPost, "/api/v1/backups/"+it.ID+"/restore", typed); c != 200 {
		t.Fatalf("restore %d %s", c, b)
	}
	svc.Wait()
	if c, _ := e.Do(http.MethodPost, base, ""); c != 200 || svc.Status(t.Context(), "off", Keep{3, 3}).Keys[0].ID == k.KeyID {
		t.Fatalf("a new key: %d", c)
	}
}
