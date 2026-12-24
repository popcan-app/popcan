package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/backup"
	"github.com/popcan-app/popcan/internal/declare"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/routing"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/slots"
)

const declaredShop = "com-example-shop"

var declaredFiles = scripthost.Files{
	"index.ts": `import { fn, storage, db, devices } from "popcan"
export const meta = { name: "Shop", app: "com.example.shop", needs: ["storage", "db", "devices", "apps:com.example.shop"] }
const needs = ["storage", "db", "devices", "apps:com.example.shop"]
export const keep = fn({ why: "Keep", mutates: true, needs }, () => {
  storage.write("invoices/a.txt", "first")
  storage.write("scratch.txt", "not backed up")
  db.exec("main", "CREATE TABLE IF NOT EXISTS t (v TEXT)")
  db.exec("main", "INSERT INTO t VALUES ('first')")
  return 1
})
export const look = fn({ why: "Look", needs }, () => devices.tree() ? 1 : 1)
`,
	"stash.ts":   "import { stash } from \"popcan\"\nexport const account = stash.defineAccount({ key: \"shop\", title: \"Shop account\" })\n",
	"network.ts": "import { network } from \"popcan\"\nexport const net = network.defineNetwork({ exitCountry: \"DE\", whenUnavailable: \"block\", inspect: false })\n",
	"media.ts":   "import { media } from \"popcan\"\nexport const screen = media.defineMedia({ camera: \"disabled\", display: { width: 1280, height: 720, dpi: 240 } })\n",
	"backup.ts":  "import { storage } from \"popcan\"\nexport const backup = storage.defineBackup({ storage: [\"invoices/**\"], apps: [{ paths: [\"data/files/notes.db\", \"data/files/gone\"] }], browserSlots: [\"main\"] })\n",
}

func (e *signInEnv) declare(files scripthost.Files) {
	e.t.Helper()
	waitSkills(e.t, e.a)
	e.dev.Update(shopPhone)
	if _, err := e.a.Agents.Skills.Save(e.t.Context(), declaredShop, files, "Start", "Owner"); err != nil {
		e.t.Fatal(err)
	}
}

func TestAnApprovedDeclarationTakesEffect(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	ctx := t.Context()
	e.declare(declaredFiles)
	if made, err := e.a.Surfaces.Stash.Slots(ctx); err != nil || len(made) != 0 || len(e.a.declaredNetworks()) != 0 || len(e.a.declaredDenied()) != 0 {
		t.Fatalf("in effect before the owner agreed: %+v %v", made, err)
	}
	e.approve(declaredShop)
	made, err := e.a.Surfaces.Stash.Slots(ctx)
	if err != nil || len(made) != 1 || made[0].Key != "shop" || made[0].Entry != nil {
		t.Fatalf("%+v %v", made, err)
	}
	if w := e.a.declaredNetworks()[shopApp]; w.Country != "DE" || !w.Private {
		t.Fatalf("%+v", w)
	}
	if d := e.a.declaredDenied()[shopApp]; !slices.Equal(d, []string{"camera"}) {
		t.Fatalf("%v", d)
	}
	if p, err := e.a.perms.Policy(ctx); err != nil || p.Apps[shopApp]["camera"] != "deny" {
		t.Fatalf("%+v %v", p.Apps, err)
	}
	e.a.Slots.SetBudget(slots.DefaultProfile(4096, 4000))
	run := func(fn string) runs.SkillRun {
		t.Helper()
		r, err := e.a.Agents.Runs.Submit(ctx, runs.Request{Ref: declaredShop + "#" + fn, Caller: skillsOwner})
		if err == nil {
			r, err = e.a.Agents.Runs.Wait(ctx, r.ID, 30*time.Second)
		}
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	if r := run("look"); r.Status != runs.StatusFailed || !strings.Contains(r.Error, "no exit in DE is up") {
		t.Fatalf("a run without its exit: %+v", r)
	}
	if err := e.a.Network.SetAppExit(ctx, shopApp, "direct"); err != nil {
		t.Fatal(err)
	}
	if r := run("look"); r.Status != runs.StatusDone || r.Display == 0 {
		t.Fatalf("the owner's choice did not win, or the run stayed on the main screen: %+v", r)
	}
	if d := e.dev.State().Displays; !slices.ContainsFunc(d, func(x deviceapi.Display) bool { return x.Width == 1280 && x.Height == 720 }) {
		t.Fatalf("no display of the declared size: %+v", d)
	}
	if err := e.a.Agents.Skills.Delete(ctx, declaredShop, "Owner"); err != nil {
		t.Fatal(err)
	}
	if len(e.a.declaredNetworks()) != 0 || len(e.a.declaredDenied()) != 0 {
		t.Fatal("a declaration outlived its skill")
	}
}

func TestDeclaredBackup(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	ctx := t.Context()
	e.declare(declaredFiles)
	e.approve(declaredShop)
	if err := e.a.Network.SetAppExit(ctx, shopApp, "direct"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.a.Agents.Skills.Call(ctx, skillsOwner, declaredShop+"#keep", nil, skills.Hooks{RunID: "run_1"}); err != nil {
		t.Fatal(err)
	}
	live := "SQLite format 3\x00 notes"
	e.dev.PutAppData(shopApp, "data/files/notes.db", []byte(live))
	e.dev.PutAppData(shopApp, "data/files/notes.db-wal", []byte("log"))
	it, err := e.a.Surfaces.Backups.Create(ctx, "manual")
	if err != nil || it.Status != "done" {
		t.Fatalf("%+v %v", it, err)
	}
	got := map[string]backup.BackupContent{}
	for _, c := range it.Contents {
		got[c.Kind+" "+c.Path] = c
	}
	if db := got["database main"]; db.Owner != "skill:"+declaredShop || db.Bytes == 0 {
		t.Errorf("%+v", it.Contents)
	}
	if c := got["storage invoices/**"]; c.Files != 1 || c.Bytes != 5 {
		t.Errorf("%+v", c)
	}
	if c := got["app data/files/notes.db"]; c.Files != 2 || c.Bytes != int64(len(live)+3) || c.App != shopApp {
		t.Errorf("%+v", c)
	}
	if got["app data/files/gone"].Missing != backup.MissingFile || got["browser main"].Missing != backup.MissingImage {
		t.Errorf("%+v", it.Contents)
	}

	if _, err := e.a.Agents.Storage.Write(declaredShop, "invoices/a.txt", []byte("second"), false); err != nil {
		t.Fatal(err)
	}
	if r, err := e.a.Surfaces.Backups.Restore(ctx, it.ID, backup.RestoreRequest{}); err != nil || !r.NeedsRestart {
		t.Fatalf("%+v %v", r, err)
	}
	svc, phone := e.a.Surfaces.Backups, appFilesBack{e.a.Fleet, e.a.Installs.Installing}
	if _, err := backup.ApplyPending(e.dir); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(e.dir, "storage", declaredShop, "invoices", "a.txt")); string(b) != "first" {
		t.Fatalf("%q", b)
	}
	e.dev.PutAppData(shopApp, "data/files/notes.db", []byte("changed"))
	e.dev.PutAppData(shopApp, "data/files/notes.db-shm", []byte("stale"))
	e.dev.PutAppData(shopApp, "data/files/notes.db-wal", []byte("newer log"))
	e.dev.Update(func(st *deviceapitest.State) { st.Packages[0].Signers = []string{evilCert} })
	if left, err := svc.RestoreApps(ctx, phone); left != 2 || err == nil {
		t.Fatalf("files went into an app of another signer: %d %v", left, err)
	}
	if b, _ := e.dev.AppData(shopApp, "data/files/notes.db"); string(b) != "changed" {
		t.Fatalf("%q", b)
	}
	e.dev.Update(func(st *deviceapitest.State) { st.Packages[0].Signers = []string{shopCert} })
	if left, err := svc.RestoreApps(ctx, phone); left != 0 || err != nil {
		t.Fatalf("%d %v", left, err)
	}
	for p, want := range map[string]string{"data/files/notes.db": live, "data/files/notes.db-wal": "log", "data/files/notes.db-shm": ""} {
		if b, _ := e.dev.AppData(shopApp, p); string(b) != want {
			t.Errorf("%s: %q", p, b)
		}
	}
}

func TestWhyANetworkBlocks(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		state string
		says  string
		wait  bool
	}{{"exit", "", false}, {"direct", "", false}, {"offline", "", false}, {"blocked", "no exit in DE tagged shop is up", false}, {"waiting", "no exit in DE tagged shop is up", true}} {
		why, wait := blockedBy(context.Background(), fakeChoices{shopApp: {State: tc.state}}, []declare.DeclaredNetwork{{App: shopApp, ExitCountry: "DE", ExitTag: "shop"}})
		if !strings.HasPrefix(why, tc.says) || (why == "") != (tc.says == "") || wait != tc.wait {
			t.Errorf("%s: %q %v", tc.state, why, wait)
		}
	}
}

type fakeChoices map[string]routing.Choice

func (f fakeChoices) Choices(context.Context) (map[string]routing.Choice, error) { return f, nil }

func (e *signInEnv) contents() map[string]backup.BackupContent {
	e.t.Helper()
	it, err := e.a.Surfaces.Backups.Create(e.t.Context(), "manual")
	if err != nil || it.Status != "done" {
		e.t.Fatalf("%+v %v", it, err)
	}
	out := map[string]backup.BackupContent{}
	for _, c := range it.Contents {
		out[c.Kind+" "+c.Path] = c
	}
	return out
}

func TestADatabaseOfAnAppIsCopiedWhole(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	e.declare(declaredFiles)
	e.approve(declaredShop)
	live := "SQLite format 3\x00 notes"
	e.dev.PutAppData(shopApp, "data/files/notes.db", []byte(live))
	e.dev.PutAppData(shopApp, "data/files/notes.db-journal", []byte("undo"))
	if c := e.contents()["app data/files/notes.db"]; c.Files != 2 || c.Bytes != int64(len(live)+4) || c.Missing != "" {
		t.Errorf("a change under way was copied without its journal: %+v", c)
	}
	e.dev.Update(func(st *deviceapitest.State) {
		st.Features = slices.DeleteFunc(st.Features, func(f string) bool { return f == deviceapi.FeatureAppFreeze })
	})
	if err := e.a.Fleet.Restart(t.Context()); err != nil {
		t.Fatal(err)
	}
	if c := e.contents()["app data/files/notes.db"]; c.Missing != backup.MissingImage || c.Files != 0 {
		t.Errorf("an image that cannot hold the app still was not named: %+v", c)
	}
}

func TestAFileOfAnUnsignedAppStaysHere(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	e.declare(declaredFiles)
	e.approve(declaredShop)
	e.dev.PutAppData(shopApp, "data/files/notes.db", []byte("notes"))
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "data", "files"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "data", "files", "notes.db"), []byte("from the backup"), 0o600); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := (appFilesBack{e.a.Fleet, e.a.Installs.Installing}).RestoreApp(t.Context(), backup.BackupApp{Package: shopApp}, root, []string{"data/files/notes.db"}); err == nil {
		t.Error("files of an app nobody vouches for went back")
	}
	if b, _ := e.dev.AppData(shopApp, "data/files/notes.db"); string(b) != "notes" {
		t.Errorf("%q", b)
	}
}

func TestDeclaredLimitsHoldFromTheStart(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	e.declare(declaredFiles)
	e.approve(declaredShop)
	b := &App{Store: e.a.Store, Log: e.a.Log}
	b.readDeclared(t.Context())
	if d := b.declaredDenied()[shopApp]; !slices.Equal(d, []string{"camera"}) || b.declaredNetworks()[shopApp].Country != "DE" {
		t.Fatalf("%v %+v", d, b.declaredNetworks())
	}
}

func TestRestoringAppFilesBacksOff(t *testing.T) {
	t.Parallel()
	d := appRestoreEvery
	for range 20 {
		d = nextRestoreTry(d, errOtherSigner)
	}
	if d != appRestoreMax || nextRestoreTry(d, errors.Join(backup.ErrAppWaits)) != appRestoreEvery || nextRestoreTry(d, nil) != appRestoreEvery || nextRestoreTry(d, errors.Join(backup.ErrAppWaits, errOtherSigner)) != appRestoreMax {
		t.Fatal(d)
	}
}
