package app

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/admin"
	"github.com/popcan-app/popcan/internal/agentdata"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/workspace"
)

const formerOwner = "canary-of-the-former-owner"

// eraseGoes are the names a used data folder has beside those that stay. A name nobody listed goes too, so this list is only
// what the test fills.
var eraseGoes = []string{
	"stash.key", "sip-contacts.json", "stopped.json", "upkeep.json", "tmp/t/a.db", "npm/a.js", "traces/w/b", "calls/tc_a.wav",
	"assets/a", "link-assets/a", "storepics/a", "shelfpics/a", "catalogue/f-droid/index.json", "blocklists/ads.txt", "move-files/a.apk",
	"agentdata/agent/a/main.db", "agentdata/upload/u/main.db", "storage/shop/a.txt", "skills/secret.txt", "speech/files/a", "speech/sets/1/a", "speech/parts/a", "speech/browser/1/a", "speech/left/a", "logs/server.1.log", "logs/left/a",
	"replaced/1/popcan.db", "coming/popcan.db", "gone/popcan.db",
	"restore/PENDING", "restore/popcan.db", "restore.previous/stash.key", "restore.aside/popcan.db", "restore.part/a", "restore.apps/files/a",
	"restore.last", "restore.popcan", "restore.agreements", "restore.backups", "restore.serverapps", "restore.address",
	"backups/stage/1/popcan.db", "backups/trial/1/a", "backups/parts/1/a", "backups/move/a", "backups/arrival/a", "backups/arriving.json",
	"machine/bring/a", ".export-1/popcan.db", ".export-2.tar.gz", "a-folder-nobody-listed/deep/a",
}

var eraseKept = []string{
	"backups/areas/popcan/config", "backups/popcan-2026-12-01.popcan", "backup-keys/key.json", "shelf/a/config", "phone/a.json", "machine/note.json", "host/image",
	"lost+found/a",
}

func eraseServer(t *testing.T, dir string) *App {
	t.Helper()
	cfg := config.Config{DataDir: dir, Listen: ":0"}
	if err := FinishErase(t.Context(), cfg, store.NopLogger()); err != nil {
		t.Fatal(err)
	}
	a, err := Build(t.Context(), cfg, cfg.DatabasePath(), store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func fill(t *testing.T, dir string, names []string) {
	t.Helper()
	for _, name := range names {
		at := filepath.Join(dir, name)
		if err := errors.Join(os.MkdirAll(filepath.Dir(at), 0o700), os.WriteFile(at, []byte(formerOwner), 0o600)); err != nil {
			t.Fatal(err)
		}
	}
}

func owned(t *testing.T, a *App) {
	t.Helper()
	token, err := a.Auth.NewSetupToken(t.Context(), auth.PurposeSetup, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Auth.Setup(t.Context(), token, formerOwner, "a long enough password 1", "test"); err != nil {
		t.Fatal(err)
	}
}

// leaveTraces leaves traces of an owner through the parts that keep files open.
func leaveTraces(t *testing.T, a *App) {
	t.Helper()
	ctx := t.Context()
	for _, text := range []string{"one", "two"} {
		if _, err := a.Agents.Skills.PutServerFiles(ctx, "diary", map[string]string{workspace.ComposeFile: "services: {}\n# " + text + "\n"}, map[string]skills.ServerOwnPut{"secret.conf": {Data: formerOwner + text}}, "Owner"); err != nil {
			t.Fatal(err)
		}
	}
	o := agentdata.Owner{Kind: "skill", ID: "shop"}
	if err := a.Agents.Data.KVSet(ctx, o, "k", []byte(`"`+formerOwner+`"`), "me"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Agents.Storage.Write("shop", "a.txt", []byte(formerOwner), false); err != nil {
		t.Fatal(err)
	}
}

func staysAfterErase(name string) bool {
	return !erases(name)
}

// left are the names in a data folder apart from what stays by name.
func left(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(dir, func(p string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name, err := filepath.Rel(dir, p)
		if name = filepath.ToSlash(name); err == nil && name != "." && !staysAfterErase(name) {
			out = append(out, name)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func sameAsNew(t *testing.T, dir string) {
	t.Helper()
	fresh := t.TempDir()
	b := eraseServer(t, fresh)
	defer b.Close()
	// The hourly look at the pages writes the list of ignored files.
	if err := b.Agents.Skills.SyncPrograms(t.Context()); err != nil {
		t.Fatal(err)
	}
	// The files SQLite keeps beside an open database come with the first write.
	want, got := left(t, fresh), left(t, dir)
	for _, list := range []*[]string{&want, &got} {
		*list = slices.DeleteFunc(*list, func(n string) bool { return strings.HasPrefix(n, "stats.db-") })
	}
	for _, n := range got {
		if !slices.Contains(want, n) {
			t.Errorf("%s is left of the former owner", n)
		}
	}
	for _, n := range want {
		if !slices.Contains(got, n) {
			t.Errorf("%s is missing, a new server has it", n)
		}
	}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		name, _ := filepath.Rel(dir, p)
		b, err := os.ReadFile(p)
		if bytes.Contains(b, []byte(formerOwner)) && !slices.Contains(eraseKept, filepath.ToSlash(name)) {
			t.Errorf("%s has words of the former owner", name)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range eraseKept {
		if b, err := os.ReadFile(filepath.Join(dir, n)); err != nil || string(b) != formerOwner {
			t.Errorf("%s has to stay: %v", n, err)
		}
	}
}

func TestAResetLeavesADataFolderLikeANewOne(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	a := eraseServer(t, dir)
	defer func() { _ = a.Close() }()
	owned(t, a)
	leaveTraces(t, a)
	fill(t, dir, eraseGoes)
	fill(t, dir, eraseKept)
	if err := a.Surfaces.Admin.Reset(t.Context(), admin.ResetPhrase); err != nil {
		t.Fatal(err)
	}
	sameAsNew(t, dir)

	leaveTraces(t, a)
	hist, _, err := a.Agents.Skills.ServerHistory("diary", "", 10)
	if err != nil || len(hist) != 2 {
		t.Fatalf("the workspace of the next owner has %d versions: %v", len(hist), err)
	}
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	a = eraseServer(t, dir)
	if v, err := a.Agents.Data.KVGet(t.Context(), agentdata.Owner{Kind: "skill", ID: "shop"}, "k"); err != nil || len(v.Value) == 0 {
		t.Fatal("what the next owner kept is gone with a restart", err)
	}
}

// cutReset empties the database as a reset does and ends before anything else is gone.
func cutReset(t *testing.T, a *App) {
	t.Helper()
	svc := admin.New(admin.Options{DB: a.Store.DB, Q: a.Store.Q, DataDir: a.Config.DataDir, Now: time.Now})
	cut := errors.New("cut off")
	svc.OnReset(func(context.Context) error { return cut })
	if err := svc.Reset(t.Context(), admin.ResetPhrase); !errors.Is(err, cut) {
		t.Fatal(err)
	}
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestAResetThatIsCutOffErasesTheRestAtTheNextStart(t *testing.T) {
	t.Parallel()
	for _, half := range []bool{false, true} {
		dir := t.TempDir()
		a := eraseServer(t, dir)
		owned(t, a)
		leaveTraces(t, a)
		cutReset(t, a)
		fill(t, dir, eraseGoes)
		fill(t, dir, eraseKept)
		if half {
			if err := errors.Join(os.RemoveAll(filepath.Join(dir, "skills", ".git", "objects")), os.Remove(filepath.Join(dir, "stash.key")), os.RemoveAll(filepath.Join(dir, "restore", "PENDING"))); err != nil {
				t.Fatal(err)
			}
		}
		cfg := config.Config{DataDir: dir, Listen: ":0"}
		if err := PrintLink(t.Context(), cfg, &bytes.Buffer{}, auth.PurposeSetup); !errors.Is(err, errEraseLeft) {
			t.Fatal("the next owner can come before the former one is gone", err)
		}
		a = eraseServer(t, dir)
		sameAsNew(t, dir)
		if _, err := os.Stat(filepath.Join(dir, admin.ResetMark)); !errors.Is(err, fs.ErrNotExist) {
			t.Error("the reset is not over", err)
		}
		if err := a.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAResetBringsTheExamplesBackWithoutARestart(t *testing.T) {
	t.Parallel()
	cfg := config.Config{DataDir: t.TempDir(), Listen: ":0"}
	a, err := Build(t.Context(), cfg, cfg.DatabasePath(), store.NopLogger(), WithScripts(runnertest.New(t)))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	<-a.skillsRead
	sk := a.Agents.Skills
	hist, err := sk.Repo().History("weather", 10)
	if err != nil || len(hist) != 1 {
		t.Fatal(hist, err)
	}
	time.Sleep(time.Until(time.Unix(hist[0].At+1, 0)))
	owned(t, a)
	leaveTraces(t, a)
	if err := a.Surfaces.Admin.Reset(t.Context(), admin.ResetPhrase); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		again, err := sk.Repo().History("weather", 10)
		if err == nil && len(again) == 1 && again[0].Hash != hist[0].Hash {
			break
		}
		if time.Now().After(end) {
			t.Fatal("the next owner has no examples", again, err)
		}
	}
	if own, _ := sk.ServerOwn("diary", ""); len(own) > 0 {
		t.Fatal("files of the former owner are back")
	}
}

func TestAMarkBesideAnOwnerErasesNothing(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	a := eraseServer(t, dir)
	owned(t, a)
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	fill(t, dir, []string{"storage/shop/a.txt", admin.ResetMark})
	a = eraseServer(t, dir)
	defer a.Close()
	if _, err := os.Stat(filepath.Join(dir, "storage", "shop", "a.txt")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, admin.ResetMark)); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
}

func TestAResetFollowsNoLink(t *testing.T) {
	t.Parallel()
	for _, cut := range []bool{false, true} {
		dir, out := t.TempDir(), t.TempDir()
		a := eraseServer(t, dir)
		owned(t, a)
		outside := []string{"a/keep", "files/keep", "main.log", "popcan.log"}
		fill(t, out, outside)
		fill(t, dir, []string{"storage/shop/a", "backups/areas/a", "tmp/a"})
		link := func(names ...string) {
			for _, n := range names {
				at := filepath.Join(dir, n)
				if err := errors.Join(os.RemoveAll(at), os.Symlink(out, at)); err != nil {
					t.Fatal(err)
				}
			}
		}
		links := []string{"skills", "agentdata", "assets", "link-assets", "storepics", "speech/files", "logs", "calls", "nobody-knows", "storage/shop/out", "backups/stage", "tmp/out"}
		if cut {
			cutReset(t, a)
			link(links...)
			a = eraseServer(t, dir)
		} else {
			link(links...)
			if err := a.Surfaces.Admin.Reset(t.Context(), admin.ResetPhrase); err != nil {
				t.Fatal(err)
			}
		}
		for _, n := range outside {
			if b, err := os.ReadFile(filepath.Join(out, n)); err != nil || string(b) != formerOwner {
				t.Errorf("%s outside of the data folder: %v", n, err)
			}
		}
		for _, n := range links {
			if st, err := os.Lstat(filepath.Join(dir, n)); err == nil && st.Mode()&fs.ModeSymlink != 0 {
				t.Errorf("the link %s is left", n)
			}
		}
		if err := a.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAResetSeesWhatIsMountedWhereItErases(t *testing.T) {
	t.Parallel()
	line := func(at string) string { return "36 35 98:0 /x " + at + " rw,noatime master:1 - ext4 /dev/sdb rw\n" }
	for at, want := range map[string]string{
		"/": "", "/data": "", "/data2/speech": "", "/other": "", "/data/phone": "", "/data/backups": "", "/data/backups/areas/nas": "",
		"/data/speech": "speech", `/data/my\040disk`: "my disk", "/data/storage/shop/nas": "storage/shop/nas", "/data/backups/stage": "backups/stage",
	} {
		if got := mountedIn("/data", line("/proc")+line(at)); got != want {
			t.Errorf("%s: %q, want %q", at, got, want)
		}
	}
	if got := mountedIn("/", line("/proc")); got != "proc" {
		t.Error("the root of the machine can be erased", got)
	}
}

func TestOnlyADataFolderIsErased(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	fill(t, dir, []string{"photos/a"})
	for _, running := range []bool{false, true} {
		if err := eraseFiles(dir, running); err == nil {
			t.Error("a folder without the database of Popcan is erased")
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "photos", "a")); err != nil {
		t.Error(err)
	}
}

func TestASecondServerErasesNothingUnderTheFirst(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	a := eraseServer(t, dir)
	owned(t, a)
	cutReset(t, a)
	fill(t, dir, []string{"storage/shop/a"})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	cfg := config.Config{DataDir: dir, Listen: ln.Addr().String()}
	if err := FinishErase(t.Context(), cfg, store.NopLogger()); err == nil {
		t.Error("two servers erase one folder")
	}
	if _, err := os.Stat(filepath.Join(dir, "storage", "shop", "a")); err != nil {
		t.Error(err)
	}
}

func TestNoLinkWhileAResetIsNotFinished(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	a := eraseServer(t, dir)
	defer a.Close()
	fill(t, dir, []string{admin.ResetMark})
	var out bytes.Buffer
	if err := a.EnsureSetupLink(t.Context(), &out); !errors.Is(err, errEraseLeft) || out.Len() > 0 {
		t.Error("the next owner can come before the former one is gone", err)
	}
}
