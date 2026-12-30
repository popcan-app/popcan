package app

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/backup"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/skills"
)

// shopSigner signed the app in ../backup/testdata/packages.abx.
const shopSigner = "72459c7d2b3ba3ced013b0970329625d5574bf6bbb3c0506bd5a789c8a5b63a8"

func (e *signInEnv) part(in backup.BackupPartStart) backup.BackupPartWork {
	e.t.Helper()
	if _, err := e.a.Surfaces.Own.PutPart(e.t.Context(), in); err != nil {
		e.t.Fatal(err)
	}
	return e.partEnded()
}

func (e *signInEnv) partEnded() backup.BackupPartWork {
	e.t.Helper()
	e.a.Surfaces.Backups.Wait()
	all, err := e.a.Surfaces.Own.PartWorks(e.t.Context())
	if err != nil || len(all.Items) == 0 {
		e.t.Fatalf("%+v %v", all, err)
	}
	return all.Items[0]
}

func (e *signInEnv) undoPart(id string) backup.BackupPartWork {
	e.t.Helper()
	if _, err := e.a.Surfaces.Own.UndoPart(e.t.Context(), id); err != nil {
		e.t.Fatal(err)
	}
	return e.partEnded()
}

func TestASkillComesBackOutOfABackupOfPopcan(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	ctx := t.Context()
	e.declare(declaredFiles)
	e.approve(declaredShop)
	if err := e.a.Network.SetAppExit(ctx, shopApp, "direct"); err != nil {
		t.Fatal(err)
	}
	keep := func() {
		t.Helper()
		if _, err := e.a.Agents.Skills.Call(ctx, skillsOwner, declaredShop+"#keep", nil, skills.Hooks{RunID: "run_1"}); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(e.dir, "storage", declaredShop, "invoices", "a.txt")
	says := func() string {
		b, _ := os.ReadFile(file)
		return string(b)
	}
	keep()
	it := backedUp(t, e.a)
	if err := os.WriteFile(file, []byte("later"), 0o600); err != nil {
		t.Fatal(err)
	}
	changed := maps.Clone(declaredFiles)
	changed["index.ts"] += "// later\n"
	if _, err := e.a.Agents.Skills.Save(ctx, declaredShop, changed, "Later", "Owner"); err != nil {
		t.Fatal(err)
	}
	w := e.part(backup.BackupPartStart{Backup: it.ID, Kind: "skill", What: declaredShop})
	if w.State != "done" || w.Error != "" || says() != "first" {
		t.Fatalf("%+v %q", w, says())
	}
	waits := func() int {
		t.Helper()
		all, err := e.a.Agents.Skills.Applies(ctx, declaredShop, 0)
		if err != nil {
			t.Fatal(err)
		}
		return len(slices.DeleteFunc(all, func(a skills.SkillApply) bool { return a.Status != skills.ApplyPending }))
	}
	if waits() != 1 {
		t.Fatal("the owner is not asked about the code")
	}
	if w := e.undoPart(w.ID); w.State != "undone" || says() != "later" || waits() != 0 {
		t.Fatalf("%+v %q", w, says())
	}
	e.approve(declaredShop)
	keep()
}

func TestAnAppComesBackOutOfABackupOfThePhone(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	list, err := os.ReadFile("../backup/testdata/packages.abx")
	if err != nil {
		t.Fatal(err)
	}
	volume := filepath.Join(e.engine.Volumes, "data-"+fleet.PhoneID)
	for name, b := range map[string]string{"system/packages.xml": string(list), "data/" + shopApp + "/files/a": "old", "user_de/0/" + shopApp + "/b": "early"} {
		at := filepath.Join(volume, name)
		if err := errors.Join(os.MkdirAll(filepath.Dir(at), 0o700), os.WriteFile(at, []byte(b), 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	it, err := e.a.Surfaces.Own.CreatePhone(t.Context(), "image")
	if err != nil || it.Status != "done" {
		t.Fatalf("%+v %v", it, err)
	}
	for end := time.Now().Add(20 * time.Second); !e.a.phoneIsUp(t.Context()); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the phone does not come up")
		}
	}
	dev := e.a.fakePhone.Device(fleet.PhoneID)
	in := backup.BackupPartStart{Backup: it.ID, Kind: "app", What: shopApp}
	sign := func(by string, features ...string) {
		dev.Update(func(s *deviceapitest.State) {
			s.Features = append(s.Features, features...)
			s.Packages = slices.DeleteFunc(s.Packages, func(p deviceapi.Package) bool { return p.Package == shopApp })
			s.Packages = append(s.Packages, deviceapi.Package{Package: shopApp, VersionCode: 7, Signers: []string{by}})
		})
	}
	sign(shopSigner, deviceapi.FeaturePackageSigners)
	mover := phoneMover{e.a.backupPhone()}
	if here, err := mover.Installed(t.Context()); err != nil || here[shopApp].Version != 7 {
		t.Fatalf("%+v %v", here, err)
	}
	dev.PutAppData(shopApp, "data/files/a", []byte("new"))
	dev.PutAppData(shopApp, "data/files/c", []byte("only now"))
	dev.PutAppData(shopApp, "keystore/keys.json", []byte("keys"))
	dev.PutAppData("com.example.other", "data/files/a", []byte("other"))
	before := dev.AppFiles(shopApp)
	w := e.part(in)
	if want := map[string]string{"data/files/a": "old", "user_de/b": "early", "keystore/keys.json": "keys"}; w.State != "done" || !maps.Equal(dev.AppFiles(shopApp), want) {
		t.Fatalf("%+v %v", w, dev.AppFiles(shopApp))
	}
	if w := e.undoPart(w.ID); w.State != "undone" || !maps.Equal(dev.AppFiles(shopApp), before) {
		t.Fatalf("%+v %v", w, dev.AppFiles(shopApp))
	}
	dev.CutAppImports(1)
	if w := e.part(in); w.State == "done" || w.Error != backup.TroublePhoneAway || !maps.Equal(dev.AppFiles(shopApp), before) {
		t.Fatalf("%+v %v", w, dev.AppFiles(shopApp))
	}
	if got := dev.AppFiles("com.example.other"); got["data/files/a"] != "other" {
		t.Fatalf("another app changed: %v", got)
	}
	sign("another")
	if w := e.part(in); w.State != "failed" || w.Error != backup.TroubleRefused {
		t.Fatalf("%+v", w)
	}
}

func TestWhatThePhoneSaysAboutAMove(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		err  error
		want backup.BackupTrouble
	}{
		"off":     {fleet.ErrNotRunning, backup.TroublePhoneAway},
		"cut":     {deviceapi.ErrClosed, backup.TroublePhoneAway},
		"old":     {&deviceapi.Error{Code: "bad_params"}, backup.TroubleRefused},
		"refused": {&deviceapi.Error{Code: "invalid"}, backup.TroubleFailed},
	} {
		if got := backup.TroubleOf(moveErr(c.err)); got != c.want {
			t.Errorf("%s: %s, not %s", name, got, c.want)
		}
	}
	if moveErr(nil) != nil {
		t.Error("nothing went wrong")
	}
}
