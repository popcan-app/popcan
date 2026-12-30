package backup

import (
	"archive/tar"
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agentdata"
	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/enginetest"
)

const (
	bank    = "com.example.bank"
	newCode = "export const v = 2\n"
	oldCode = "import { price } from '../../shared/money'\nexport const v = price\n"
)

// desk is the code of skills and pages, and what the owner is asked about.
type desk struct {
	live   map[string]string
	offers map[string]PartCode
	refuse error
	swaps  int
}

func (d *desk) Here(context.Context) ([]WorkspacePart, error) {
	var out []WorkspacePart
	for at := range d.live {
		kind, what, _ := strings.Cut(at, " ")
		out = append(out, WorkspacePart{Kind: kind, What: what, Name: "The " + what})
	}
	return out, nil
}

func (d *desk) Offer(_ context.Context, work string, c PartCode) error {
	if d.refuse != nil {
		return d.refuse
	}
	d.offers[work] = c
	return nil
}

func (d *desk) Unoffer(_ context.Context, work string) error {
	delete(d.offers, work)
	return nil
}

func (d *desk) Swap(_, _ string, f func() error) error {
	d.swaps++
	return f()
}

// appPhone is the phone with one app. It outlives the server.
type appPhone struct {
	apps  map[string]AppFacts
	files map[string]string
	fail  error
	// cuts is how many imports end after the phone emptied the parts, and leaves whether it is away then.
	cuts   int
	leaves bool
	short  bool
	keys   []bool
	links  map[string]string
}

func (h *appPhone) Installed(context.Context) (map[string]AppFacts, error) { return h.apps, h.fail }

func (h *appPhone) Export(_ context.Context, pkg string, w io.Writer) error {
	if h.fail != nil {
		return h.fail
	}
	if pkg != bank {
		return engine.ErrNotFound
	}
	tw := tar.NewWriter(w)
	for _, name := range slices.Sorted(maps.Keys(h.files)) {
		if err := tw.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0o600, Size: int64(len(h.files[name]))}); err != nil {
			return err
		}
		if _, err := io.WriteString(tw, h.files[name]); err != nil {
			return err
		}
		if h.short {
			return ErrPhoneAway
		}
	}
	return tw.Close()
}

func (h *appPhone) Import(_ context.Context, pkg string, size int64, keys bool, r io.Reader) error {
	if h.fail != nil {
		return h.fail
	}
	if pkg != bank {
		return engine.ErrNotFound
	}
	h.keys = append(h.keys, keys)
	maps.DeleteFunc(h.files, func(name, _ string) bool { return keys || !strings.HasPrefix(name, "keystore/") })
	if h.cuts > 0 {
		h.cuts--
		if h.leaves {
			h.fail = ErrPhoneAway
		}
		return ErrPhoneAway
	}
	var b bytes.Buffer
	if n, err := io.Copy(&b, r); err != nil || n != size {
		return fmt.Errorf("%d bytes came, not %d: %w", n, size, err)
	}
	h.links = map[string]string{}
	for tr := tar.NewReader(&b); ; {
		x, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		switch x.Typeflag {
		case tar.TypeReg:
			c, err := io.ReadAll(tr)
			if err != nil {
				return err
			}
			h.files[x.Name] = string(c)
		case tar.TypeSymlink:
			h.links[x.Name] = x.Linkname
		}
	}
}

// shelfOf puts the data of the skill and of the page into a backup, as their declarations would.
type shelfOf struct{ r *rig }

func (s shelfOf) Collect(_ context.Context, k Pack) error {
	for _, x := range []struct {
		name  string
		owner agentdata.Owner
	}{{"agentdata/skill/shop/main.db", agentdata.Owner{Kind: "skill", ID: "shop"}}, {"agentdata/page/hello/main.db", agentdata.Owner{Kind: "page", ID: "hello"}}, {"storage/shop/a/one.txt", agentdata.Owner{}}} {
		f, err := os.Open(filepath.Join(s.r.data, x.name))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if x.owner.Kind != "" {
			err = k.Database(x.owner, "main", f)
		} else {
			err = k.Storage("shop", "a/one.txt", f)
		}
		if err = errors.Join(err, f.Close()); err != nil {
			return err
		}
	}
	k.List(BackupContent{Kind: ContentDatabase, Owner: "skill:shop", Path: "main", Files: 1, Bytes: 100})
	k.List(BackupContent{Kind: ContentStorage, Owner: "skill:shop", Path: "a/**", Files: 1, Bytes: 11})
	return nil
}

// partRig is a server with one backup of each kind and other data since.
type partRig struct {
	*rig
	desk  *desk
	phone *appPhone
	own   OwnBackup
	whole BackupItem
}

func (r *partRig) wired() {
	r.SetSource(shelfOf{r.rig})
	r.SetWorkspace(r.desk)
	r.SetAppMover(r.phone)
}

func database(t *testing.T, file, says string) {
	t.Helper()
	if err := errors.Join(os.MkdirAll(filepath.Dir(file), 0o700), os.RemoveAll(file)); err != nil {
		t.Fatal(err)
	}
	d, err := sql.Open("sqlite", file)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = d.Close() }()
	for _, q := range []string{"CREATE TABLE t (v TEXT)", "INSERT INTO t VALUES ('" + says + "')"} {
		if _, err := d.ExecContext(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}
}

func partRigged(t *testing.T) *partRig {
	t.Helper()
	r, h := phoned(t)
	x := &partRig{rig: r, desk: &desk{live: map[string]string{"skill shop": newCode, "page hello": "new"}, offers: map[string]PartCode{}}}
	x.phone = &appPhone{apps: map[string]AppFacts{bank: {Version: 7, Signers: []string{digest(1)}}}, files: map[string]string{"data/files/a": "new", "data/files/b": "only now", "keystore/keys.json": "keys"}}
	x.wired()
	at := func(name string) string { return filepath.Join(r.data, name) }
	put(t, at("skills/workflows/shop/index.ts"), oldCode)
	put(t, at("skills/shared/money.ts"), "export const price = 1\n")
	put(t, at("skills/shared/other.ts"), "export const other = 1\n")
	put(t, at("skills/public/hello/index.tsx"), "old page")
	database(t, at("agentdata/skill/shop/main.db"), "old")
	database(t, at("agentdata/page/hello/main.db"), "old")
	put(t, at("storage/shop/a/one.txt"), "old invoice")
	x.own = r.made()

	phone := h.at("data")
	put(t, filepath.Join(phone, "system/packages.xml"), packagesXML(listed{pkg: bank, code: "/data/app/bank", version: 7, certs: []int{1}}, listed{pkg: "com.example.gone", code: "/data/app/gone", version: 1, certs: []int{1}}))
	put(t, filepath.Join(phone, "data", bank, "files/a"), "old")
	put(t, filepath.Join(phone, "data", bank, "files/closed"), "closed")
	put(t, filepath.Join(phone, "data", bank, "cache/x"), "cache")
	put(t, filepath.Join(phone, "user_de/0", bank, "d"), "early")
	if err := errors.Join(os.Symlink("a", filepath.Join(phone, "data", bank, "files/link")), os.Chmod(filepath.Join(phone, "data", bank, "files/closed"), 0o400)); err != nil {
		t.Fatal(err)
	}
	x.whole = r.phoneMade(r.beforeUpdate)

	database(t, at("agentdata/skill/shop/main.db"), "new")
	database(t, at("agentdata/skill/shop/extra.db"), "extra")
	put(t, at("agentdata/skill/shop/main.db-wal"), "log of the new one")
	database(t, at("agentdata/page/hello/main.db"), "new")
	put(t, at("storage/shop/a/one.txt"), "new invoice")
	put(t, at("storage/shop/a/two.txt"), "second")
	put(t, at("storage/other/x"), "somebody else's")
	return x
}

func (r *partRig) restart() {
	r.rig.restart()
	r.SetPhone(nil)
	r.wired()
}

func (r *partRig) says(name string) string {
	r.t.Helper()
	file := filepath.Join(r.data, name)
	if _, err := os.Stat(file); err != nil {
		return "missing"
	}
	d, err := sql.Open("sqlite", "file:"+file+"?mode=ro&immutable=1")
	if err != nil {
		r.t.Fatal(err)
	}
	defer func() { _ = d.Close() }()
	var v string
	if err := d.QueryRowContext(context.Background(), "SELECT v FROM t").Scan(&v); err != nil {
		return err.Error()
	}
	return v
}

// state is all a part may change.
func (r *partRig) state() string {
	r.t.Helper()
	var out []string
	for _, dir := range []string{"agentdata", "storage"} {
		err := filepath.WalkDir(filepath.Join(r.data, dir), func(at string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			name, _ := filepath.Rel(r.data, at)
			said := text(at)
			if strings.HasSuffix(name, ".db") {
				said = r.says(name)
			}
			out = append(out, name+"="+said)
			return nil
		})
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			r.t.Fatal(err)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(r.phone.files)) {
		out = append(out, "phone "+name+"="+r.phone.files[name])
	}
	return strings.Join(out, "\n")
}

func (r *partRig) begin(kind, what string) (BackupPartWork, error) {
	id := r.own.ID
	if kind == partApp {
		id = r.whole.ID
	}
	w, err := r.PutPart(r.t.Context(), BackupPartStart{Backup: id, Kind: kind, What: what})
	r.svc.Wait()
	return w, err
}

func (r *partRig) newest() BackupPartWork {
	r.t.Helper()
	all, err := r.PartWorks(r.t.Context())
	if err != nil {
		r.t.Fatal(err)
	}
	if len(all.Items) == 0 {
		return BackupPartWork{}
	}
	return all.Items[0]
}

func (r *partRig) put(kind, what string) BackupPartWork {
	r.t.Helper()
	if _, err := r.begin(kind, what); err != nil {
		r.t.Fatal(err)
	}
	return r.newest()
}

func (r *partRig) undone() BackupPartWork {
	r.t.Helper()
	if _, err := r.UndoPart(r.t.Context(), r.newest().ID); err != nil {
		r.t.Fatal(err)
	}
	r.svc.Wait()
	return r.newest()
}

func (r *partRig) partsOf(id string) []BackupPart {
	r.t.Helper()
	x, err := r.PartsOf(r.t.Context(), id, "")
	if err != nil || !x.Looks || x.Items == nil {
		r.t.Fatalf("%+v %v", x, err)
	}
	r.svc.Wait()
	x, err = r.PartsOf(r.t.Context(), id, "")
	if err != nil || x.Looks {
		r.t.Fatalf("%+v %v", x, err)
	}
	return x.Items
}

func (r *partRig) keeps() []string {
	r.t.Helper()
	list, err := os.ReadDir(filepath.Join(r.data, dirBackups, dirParts))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		r.t.Fatal(err)
	}
	var out []string
	for _, d := range list {
		out = append(out, d.Name())
	}
	return out
}

func TestWhatCanBePutBackAlone(t *testing.T) {
	t.Parallel()
	r := partRigged(t)
	delete(r.desk.live, "page hello")
	if got := fmt.Sprintf("%+v", r.partsOf(r.own.ID)); got != "[{Kind:page What:hello Name: Bytes:0 Gone:true Blocked: Notes:[draft]} {Kind:skill What:shop Name:The shop Bytes:111 Gone:false Blocked: Notes:[draft]}]" {
		t.Error(got)
	}
	apps := r.partsOf(r.whole.ID)
	if len(apps) != 2 || apps[0].What != bank || apps[0].Blocked != "" || len(apps[0].Notes) != 3 || apps[1].Blocked != "not-installed" || !apps[1].Gone {
		t.Fatalf("%+v", apps)
	}
	calls := len(r.fake.Calls())
	for name, c := range map[string]struct {
		facts AppFacts
		fail  error
		want  string
	}{
		"signer":        {AppFacts{Version: 7, Signers: []string{digest(2)}}, nil, "signer"},
		"unsigned":      {AppFacts{Version: 7}, nil, "signer"},
		"older":         {AppFacts{Version: 6, Signers: []string{digest(1)}}, nil, "older"},
		"newer":         {AppFacts{Version: 8, Signers: []string{digest(1)}}, nil, ""},
		"rotated":       {AppFacts{Version: 8, Signers: []string{digest(2)}, Lineage: []string{digest(1)}}, nil, ""},
		"off":           {AppFacts{}, ErrPhoneAway, "phone-off"},
		"an old system": {AppFacts{}, ErrOldImage, "image"},
	} {
		r.phone.apps[bank], r.phone.fail = c.facts, c.fail
		x, err := r.PartsOf(t.Context(), r.whole.ID, "")
		if err != nil || len(x.Items) != 2 || x.Items[0].Blocked != c.want {
			t.Errorf("%s: %+v %v", name, x, err)
		}
	}
	if len(r.fake.Calls()) != calls {
		t.Error("the backup is read again for each question")
	}
	if _, err := r.PartsOf(t.Context(), "bk_none", ""); !errors.Is(err, ErrNotFound) {
		t.Error(err)
	}
}

func TestASkillComesBackWithItsData(t *testing.T) {
	t.Parallel()
	r := partRigged(t)
	before := r.state()
	w := r.put(partSkill, "shop")
	if w.State != partDone || w.Error != "" || w.Kept != r.c.t.Add(PartKept).Unix() || w.Bytes == 0 {
		t.Fatalf("%+v", w)
	}
	for name, want := range map[string]string{"skill/shop/main.db": "old", "skill/shop/extra.db": "extra", "page/hello/main.db": "new", "skill/shop/main.db-wal": "missing"} {
		if got := r.says("agentdata/" + name); got != want {
			t.Errorf("%s says %q, not %q", name, got, want)
		}
	}
	for name, want := range map[string]string{"shop/a/one.txt": "old invoice", "shop/a/two.txt": "second", "other/x": "somebody else's"} {
		if got := text(filepath.Join(r.data, "storage", name)); got != want {
			t.Errorf("%s says %q, not %q", name, got, want)
		}
	}
	if got := r.desk.offers[w.ID]; !maps.Equal(got.Files, map[string]string{"index.ts": oldCode, "../../shared/money.ts": "export const price = 1\n"}) || got.What != "shop" || r.desk.live["skill shop"] != newCode {
		t.Errorf("%+v", got)
	}
	after := r.state()
	r.tick(t.Context())
	if r.state() != after || len(r.keeps()) != 1 {
		t.Error("a quiet hour changes what came back")
	}
	if w := r.undone(); w.State != partUndone || r.state() != before || len(r.desk.offers) != 0 || len(r.keeps()) != 0 {
		t.Fatalf("%+v\n%s", w, r.state())
	}
	if _, err := r.UndoPart(t.Context(), w.ID); !errors.Is(err, ErrNotFound) {
		t.Error("undone twice:", err)
	}
}

func TestASkillThatIsGoneComesBackAndGoesAgain(t *testing.T) {
	t.Parallel()
	r := partRigged(t)
	delete(r.desk.live, "skill shop")
	for _, dir := range []string{"agentdata/skill/shop", "storage/shop"} {
		if err := os.RemoveAll(filepath.Join(r.data, dir)); err != nil {
			t.Fatal(err)
		}
	}
	before := r.state()
	r.desk.refuse = ErrNotOffered
	if w := r.put(partSkill, "shop"); w.State != partFailed || w.Error != TroubleRefused || r.state() != before {
		t.Fatalf("%+v\n%s", w, r.state())
	}
	r.desk.refuse = nil
	r.c.t = r.c.t.Add(time.Minute)
	if w := r.put(partSkill, "shop"); w.State != partDone || r.says("agentdata/skill/shop/main.db") != "old" {
		t.Fatalf("%+v\n%s", w, r.state())
	}
	if w := r.undone(); w.State != partUndone || r.state() != before {
		t.Fatalf("%+v\n%s", w, r.state())
	}
}

func TestDataComesBackAlsoWhenTheCodeIsRefused(t *testing.T) {
	t.Parallel()
	r := partRigged(t)
	r.desk.refuse = ErrNotOffered
	if w := r.put(partSkill, "shop"); w.State != partDone || w.Error != TroubleRefused || r.says("agentdata/skill/shop/main.db") != "old" {
		t.Fatalf("%+v", w)
	}
}

func TestFilesWrittenMeanwhileAreNotLost(t *testing.T) {
	t.Parallel()
	r := partRigged(t)
	at := func(name string) string { return filepath.Join(r.data, "storage/shop/a", name) }
	put(t, at("gone.txt"), "goes")
	put(t, at("turns"), "a file")
	r.Popcan.step = func(name string) {
		if name != "part laid" {
			return
		}
		put(t, at("two.txt"), "second, longer")
		put(t, at("three.txt"), "third")
		put(t, at("one.txt"), "a later invoice")
		if err := errors.Join(os.Remove(at("gone.txt")), os.Remove(at("turns"))); err != nil {
			t.Error(err)
		}
		put(t, at("turns/into"), "a folder")
	}
	if w := r.put(partSkill, "shop"); w.State != partDone {
		t.Fatalf("%+v", w)
	}
	for name, want := range map[string]string{"one.txt": "old invoice", "two.txt": "second, longer", "three.txt": "third", "gone.txt": "missing", "turns/into": "a folder"} {
		if got := text(at(name)); got != want {
			t.Errorf("%s says %q, not %q", name, got, want)
		}
	}
	if w := r.undone(); w.State != partUndone || text(at("one.txt")) != "a later invoice" {
		t.Errorf("%+v", w)
	}
}

func TestWhatTheBackupHasAPlaceFor(t *testing.T) {
	t.Parallel()
	has := map[string]bool{".": true, "main.db": false, "a": true, "a/b": false}
	for name, want := range map[string]bool{"main.db": true, "main.db-wal": true, "main.db-shm": true, "other.db": false, "other.db-wal": false, "a": true, "a/b/c": true, "a/c": false, "a-wal": false} {
		if replaced(has, name) != want {
			t.Errorf("%s: want %v", name, want)
		}
	}
}

func TestAPageComesBackWithItsData(t *testing.T) {
	t.Parallel()
	r := partRigged(t)
	before := r.state()
	w := r.put(partPage, "hello")
	if w.State != partDone || r.says("agentdata/page/hello/main.db") != "old" || r.says("agentdata/skill/shop/main.db") != "new" || !maps.Equal(r.desk.offers[w.ID].Files, map[string]string{"index.tsx": "old page"}) {
		t.Fatalf("%+v %+v", w, r.desk.offers)
	}
	if w := r.undone(); w.State != partUndone || r.state() != before {
		t.Fatalf("%+v\n%s", w, r.state())
	}
}

func TestTheListOfAppsInTestdata(t *testing.T) {
	t.Parallel()
	want := packagesXML(listed{pkg: "com.example.shop", code: "/data/app/shop", version: 1, certs: []int{1}})
	if got := text("testdata/packages.abx"); got != want {
		t.Fatalf("testdata/packages.abx is not what this makes: %q", want)
	}
}

func TestAnAppComesBackAndGetsItsKeysAgainWhenUndone(t *testing.T) {
	t.Parallel()
	r := partRigged(t)
	before := r.state()
	w := r.put(partApp, bank)
	if w.State != partDone || w.Bytes == 0 {
		t.Fatalf("%+v", w)
	}
	if want := map[string]string{"data/files/a": "old", "data/files/closed": "closed", "user_de/d": "early", "keystore/keys.json": "keys"}; !maps.Equal(r.phone.files, want) || !maps.Equal(r.phone.links, map[string]string{"data/files/link": "a"}) {
		t.Fatalf("%q %q", r.phone.files, r.phone.links)
	}
	r.phone.files["keystore/keys.json"] = "made since"
	if w := r.undone(); w.State != partUndone || r.state() != before || !slices.Equal(r.phone.keys, []bool{false, true}) {
		t.Fatalf("%+v %v\n%s", w, r.phone.keys, r.state())
	}
}

func TestAnAppThatDoesNotFitIsLeftAlone(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		change func(*partRig)
		what   string
		want   BackupTrouble
	}{
		"not on the phone":    {func(r *partRig) { delete(r.phone.apps, bank) }, bank, TroubleGone},
		"another signer":      {func(r *partRig) { r.phone.apps[bank] = AppFacts{Version: 9, Signers: []string{digest(5)}} }, bank, TroubleRefused},
		"older":               {func(r *partRig) { r.phone.apps[bank] = AppFacts{Version: 1, Signers: []string{digest(1)}} }, bank, TroubleOlder},
		"off":                 {func(r *partRig) { r.phone.fail = ErrPhoneAway }, bank, TroublePhoneAway},
		"an old system":       {func(r *partRig) { r.phone.fail = ErrOldImage }, bank, TroubleRefused},
		"not in the backup":   {func(*partRig) {}, "com.example.never", TroubleGone},
		"cut while it leaves": {func(r *partRig) { r.phone.short = true }, bank, TroublePhoneAway},
		"no room":             {func(r *partRig) { r.svc.free = func() (int64, error) { return 100, nil } }, bank, TroubleNoSpace},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := partRigged(t)
			c.change(r)
			before := r.state()
			if w := r.put(partApp, c.what); w.State != partFailed || w.Error != c.want || w.Kept != 0 || r.state() != before || len(r.phone.keys) != 0 || len(r.keeps()) != 0 {
				t.Fatalf("%+v %v", w, r.keeps())
			}
		})
	}
}

func TestAnImportThatBreaksGivesTheAppBack(t *testing.T) {
	t.Parallel()
	r := partRigged(t)
	before := r.state()
	r.phone.cuts = 1
	if w := r.put(partApp, bank); w.State != partFailed || w.Error != TroublePhoneAway || r.state() != before {
		t.Fatalf("%+v\n%s", w, r.state())
	}
	r.c.t = r.c.t.Add(time.Minute)
	r.phone.cuts, r.phone.leaves = 1, true
	if w := r.put(partApp, bank); w.State != partUndoing || r.state() == before {
		t.Fatalf("%+v", w)
	}
	if _, err := r.begin(partSkill, "shop"); !errors.Is(err, ErrBusy) {
		t.Fatalf("a second part begins before the first is back: %v", err)
	}
	r.c.t = r.c.t.Add(time.Hour)
	r.tick(t.Context())
	if w := r.newest(); w.State != partUndoing {
		t.Fatalf("%+v", w)
	}
	r.phone.fail = nil
	r.c.t = r.c.t.Add(time.Hour)
	r.tick(t.Context())
	if w := r.newest(); w.State != partFailed || w.Error != TroublePhoneAway || r.state() != before || len(r.keeps()) != 0 {
		t.Fatalf("%+v\n%s", w, r.state())
	}
}

func TestAnAppOnItsWayBackOutlivesARestoreOfPopcan(t *testing.T) {
	t.Parallel()
	r := partRigged(t)
	before := r.phone.files["data/files/b"]
	r.put(partSkill, "shop")
	r.c.t = r.c.t.Add(time.Minute)
	r.phone.cuts, r.phone.leaves = 1, true
	w := r.put(partApp, bank)
	if w.State != partUndoing {
		t.Fatalf("%+v", w)
	}
	if res, err := r.back(t.Context(), r.own.ID); err != nil {
		t.Fatalf("%+v %v", res, err)
	}
	r.restart()
	all, err := r.PartWorks(t.Context())
	if err != nil || len(all.Items) != 1 || all.Items[0].ID != w.ID {
		t.Fatalf("%+v %v", all, err)
	}
	r.phone.fail = nil
	r.tick(t.Context())
	if got := r.newest(); got.State != partFailed || got.Error != TroublePhoneAway || r.phone.files["data/files/b"] != before || len(r.keeps()) != 0 {
		t.Fatalf("%+v %v %v", got, r.phone.files, r.keeps())
	}
}

func TestARestoreOfThePhoneEndsThePartsOfItsApps(t *testing.T) {
	t.Parallel()
	for _, stuck := range []bool{false, true} {
		r := partRigged(t)
		if stuck {
			r.phone.cuts, r.phone.leaves = 1, true
		}
		w := r.put(partApp, bank)
		r.c.t = r.c.t.Add(time.Hour)
		if err := os.WriteFile(filepath.Join(r.fake.Volumes, "data", "x"), []byte("later"), 0o600); err != nil {
			t.Fatal(err)
		}
		if res := r.phoneBack(r.whole.ID); res == nil || res.Error != "" {
			t.Fatalf("%+v", res)
		}
		r.phone.fail = nil
		moves := len(r.phone.keys)
		r.tick(t.Context())
		if got := r.newest(); got.ID == w.ID && got.State != partFailed || len(r.keeps()) != 0 || len(r.phone.keys) != moves {
			t.Errorf("stuck %v: %+v %v", stuck, got, r.keeps())
		}
	}
}

func TestAPartWhoseFilesAreGoneEnds(t *testing.T) {
	t.Parallel()
	r := partRigged(t)
	r.phone.cuts, r.phone.leaves = 1, true
	if w := r.put(partApp, bank); w.State != partUndoing {
		t.Fatalf("%+v", w)
	}
	if err := os.RemoveAll(filepath.Join(r.data, dirBackups, dirParts)); err != nil {
		t.Fatal(err)
	}
	r.tick(t.Context())
	if w := r.newest(); w.State != partFailed {
		t.Fatalf("%+v", w)
	}
}

func TestAnAppFromSomebodyElseGetsNothingBack(t *testing.T) {
	t.Parallel()
	r := partRigged(t)
	if w := r.put(partApp, bank); w.State != partDone {
		t.Fatalf("%+v", w)
	}
	r.phone.apps[bank] = AppFacts{Version: 9, Signers: []string{digest(5)}}
	after := r.state()
	if w := r.undone(); w.State != partUndone || r.state() != after || len(r.phone.keys) != 1 {
		t.Fatalf("%+v %v", w, r.phone.keys)
	}
}

func TestWhatAPartReplacedIsKeptForAWeek(t *testing.T) {
	t.Parallel()
	r := partRigged(t)
	first := r.put(partSkill, "shop")
	r.c.t = r.c.t.Add(time.Hour)
	second := r.put(partPage, "hello")
	if len(r.keeps()) != 2 {
		t.Fatal(r.keeps())
	}
	after := r.state()
	if err := r.DropPart(t.Context(), second.ID); err != nil || r.newest().ID != first.ID || len(r.keeps()) != 1 {
		t.Fatalf("%v %v", err, r.keeps())
	}
	put(t, filepath.Join(r.data, dirBackups, dirParts, "bp_nobody", "x"), "x")
	r.c.t = r.c.t.Add(PartKept - 2*time.Hour)
	r.tick(t.Context())
	if !slices.Equal(r.keeps(), []string{first.ID}) {
		t.Fatal(r.keeps())
	}
	r.c.t = r.c.t.Add(2 * time.Hour)
	if _, err := r.UndoPart(t.Context(), first.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("undone after its time:", err)
	}
	r.tick(t.Context())
	if r.newest().ID != "" || len(r.keeps()) != 0 || r.state() != after {
		t.Fatalf("%+v %v", r.newest(), r.keeps())
	}
}

func TestSpoiltDataOfABackupIsNotPutBack(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(r *partRig){
		"no database": func(r *partRig) { put(t, filepath.Join(r.data, "agentdata/skill/shop/main.db"), "no database") },
		"half of one": func(r *partRig) {
			at := filepath.Join(r.data, "agentdata/skill/shop/main.db")
			put(t, at, text(at)[:5000])
		},
		"no text": func(r *partRig) { put(t, filepath.Join(r.data, "skills/workflows/shop/index.ts"), "\xff\xfe") },
	} {
		t.Run(name, func(t *testing.T) {
			r := partRigged(t)
			change(r)
			r.own = r.made()
			before := r.state()
			if w := r.put(partSkill, "shop"); w.State != partFailed || w.Error != TroubleDamaged || r.state() != before || len(r.desk.offers) != 0 || len(r.keeps()) != 0 {
				t.Fatalf("%+v", w)
			}
		})
	}
}

type partStop struct {
	name, kind, what string
	gone             bool
	steps            int
}

var partStops = []partStop{
	{"skill", partSkill, "shop", false, 13}, {"skill that is gone", partSkill, "shop", true, 11}, {"page", partPage, "hello", false, 11}, {"app", partApp, bank, false, 7},
}

func (c partStop) rig(t *testing.T) *partRig {
	t.Helper()
	r := partRigged(t)
	if c.gone {
		delete(r.desk.live, c.kind+" "+c.what)
		if err := errors.Join(os.RemoveAll(filepath.Join(r.data, "agentdata/skill/shop")), os.RemoveAll(filepath.Join(r.data, "storage/shop"))); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

// whole says that a part is there or not, and nothing between.
func (c partStop) whole(t *testing.T, r *partRig, before, after string) {
	t.Helper()
	w, got := r.newest(), r.state()
	switch {
	case w.State == partDone && got == after:
		if err := r.undoes(); err != nil || r.state() != before || r.newest().State != partUndone {
			t.Errorf("what was kept does not come back: %v %+v\n%s", err, r.newest(), r.state())
		}
	case (w.State == partFailed || w.State == partUndone || w.State == "") && got == before:
	default:
		t.Errorf("%+v leaves\n%s", w, got)
	}
	if len(r.keeps()) != 0 || len(r.desk.offers) != 0 {
		t.Errorf("left: %v %v", r.keeps(), r.desk.offers)
	}
	r.c.t = r.c.t.Add(time.Hour)
	if w := r.put(c.kind, c.what); w.State != partDone || r.state() != after {
		t.Errorf("a second try: %+v\n%s", w, r.state())
	}
}

func (r *partRig) undoes() error {
	_, err := r.UndoPart(r.t.Context(), r.newest().ID)
	r.svc.Wait()
	return err
}

func (r *partRig) cut(n int, do func()) string {
	at := r.cutAt(n, func(*rig) { do() })
	if at == "" {
		r.Popcan.step = func(string) {}
	}
	return at
}

func (c partStop) states(t *testing.T) (before, after string) {
	t.Helper()
	r := c.rig(t)
	before = r.state()
	if w := r.put(c.kind, c.what); w.State != partDone {
		t.Fatalf("%+v", w)
	}
	return before, r.state()
}

func TestAServerThatStopsWhileAPartIsPutBackLeavesItWhole(t *testing.T) {
	t.Parallel()
	for _, c := range partStops {
		for _, undo := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, undo %v", c.name, undo), func(t *testing.T) {
				t.Parallel()
				before, after := c.states(t)
				var seen []string
				for n := 1; ; n++ {
					r := c.rig(t)
					if undo {
						r.put(c.kind, c.what)
					}
					old := *r
					rig := *r.rig
					old.rig = &rig
					at := r.cut(n, func() {
						if undo {
							_ = old.undoes()
						} else {
							_, _ = old.begin(c.kind, c.what)
						}
					})
					if at != "" {
						seen = append(seen, at)
						r.restart()
						r.tick(t.Context())
					}
					if !t.Run(fmt.Sprint(n, " ", at), func(t *testing.T) {
						r.t = t
						if undo && r.newest().State != partUndone && r.newest().State != "" {
							t.Errorf("%+v", r.newest())
						}
						c.whole(t, r, before, after)
					}) || at == "" {
						break
					}
				}
				if undo && len(seen) < 3 || !undo && len(seen) < c.steps {
					t.Errorf("only %d stops: %q", len(seen), seen)
				}
			})
		}
	}
}

func TestAPartGoesBackWhateverFails(t *testing.T) {
	t.Parallel()
	broken := errors.New("broken")
	for _, c := range partStops {
		for name, set := range map[string]func(*partRig, func() error){
			"rename": func(r *partRig, fails func() error) {
				r.svc.rename = func(from, to string) error {
					if err := fails(); err != nil {
						return err
					}
					return os.Rename(from, to)
				}
			},
			"sync": func(r *partRig, fails func() error) { r.svc.sync = func(string) error { return fails() } },
		} {
			t.Run(c.name+", "+name, func(t *testing.T) {
				t.Parallel()
				before, after := c.states(t)
				for n := 1; ; n++ {
					r, left, hit := c.rig(t), n, false
					set(r, func() error {
						if left--; left == 0 {
							hit = true
							return broken
						}
						return nil
					})
					_, _ = r.begin(c.kind, c.what)
					r.svc.rename, r.svc.sync = os.Rename, syncPath
					r.c.t = r.c.t.Add(time.Hour)
					r.tick(t.Context())
					if !t.Run(strconv.Itoa(n), func(t *testing.T) {
						r.t = t
						if (r.newest().State == partDone) == hit {
							t.Errorf("%+v", r.newest())
						}
						c.whole(t, r, before, after)
					}) || !hit {
						return
					}
				}
			})
		}
	}
}

func TestAPartGoesBackWhenTheEngineFails(t *testing.T) {
	t.Parallel()
	for _, c := range partStops {
		for _, op := range []enginetest.Op{enginetest.Look, enginetest.Read, enginetest.Restore} {
			t.Run(fmt.Sprintf("%s, %s", c.name, op), func(t *testing.T) {
				t.Parallel()
				if c.kind == partApp && op == enginetest.Look || c.kind != partApp && op == enginetest.Read {
					t.Skip("it does not ask for that")
				}
				before, after := c.states(t)
				r := c.rig(t)
				r.fake.Fail("", op, engine.ErrDamaged)
				if w := r.put(c.kind, c.what); w.State != partFailed || w.Error != TroubleDamaged {
					t.Fatalf("%+v", w)
				}
				r.fake.Fail("", op, nil)
				c.whole(t, r, before, after)
			})
		}
	}
}

func TestAPartFromAPlaceElsewhere(t *testing.T) {
	t.Parallel()
	r := partRigged(t)
	disk := r.disk("usb")
	r.own = r.made()
	r.pumped()
	database(t, filepath.Join(r.data, "agentdata/page/hello/main.db"), "newest")
	if _, err := r.PutPart(t.Context(), BackupPartStart{Backup: r.own.ID, Place: disk, Kind: partPage, What: "hello"}); err != nil {
		t.Fatal(err)
	}
	r.svc.Wait()
	if w := r.newest(); w.State != partDone || r.says("agentdata/page/hello/main.db") != "new" {
		t.Fatalf("%+v", w)
	}
	for name, in := range map[string]BackupPartStart{
		"an app out of Popcan's backup": {Backup: r.own.ID, Kind: partApp, What: bank},
		"a skill out of the phone's":    {Backup: r.whole.ID, Kind: partSkill, What: "shop"},
		"no name":                       {Backup: r.own.ID, Kind: partSkill, What: "../x"},
		"no backup":                     {Backup: "none", Kind: partSkill, What: "shop"},
		"no kind":                       {Backup: r.own.ID, Kind: "x", What: "shop"},
	} {
		if _, err := r.PutPart(t.Context(), in); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAPartFromASlowPlaceHoldsNothingUp(t *testing.T) {
	t.Parallel()
	r := partRigged(t)
	disk := r.disk("usb")
	r.own = r.made()
	r.pumped()
	row, ok, err := r.areaOf(t.Context(), ThingPopcan, disk)
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	at, err := r.peek(t.Context(), &row)
	if err != nil {
		t.Fatal(err)
	}
	begin := func() (BackupPartWork, func()) {
		t.Helper()
		release := r.fake.Hold(at.Name)
		w, err := r.PutPart(t.Context(), BackupPartStart{Backup: r.own.ID, Place: disk, Kind: partPage, What: "hello"})
		if err != nil {
			t.Fatal(err)
		}
		return w, release
	}
	before := r.state()
	w, release := begin()
	if !r.svc.shortTurn() {
		t.Fatal("the turn of this server is taken")
	}
	if err := r.tidyParts(t.Context()); err != nil {
		t.Error(err)
	}
	r.end()
	if x := r.newest(); x.State != partLooking {
		t.Errorf("%+v", x)
	}
	if _, err := r.PutPart(t.Context(), BackupPartStart{Backup: r.own.ID, Kind: partSkill, What: "shop"}); !errors.Is(err, ErrBusy) {
		t.Errorf("a second part: %v", err)
	}
	if err := r.DropPart(t.Context(), w.ID); err != nil {
		t.Error(err)
	}
	r.svc.Wait()
	release()
	if x := r.newest(); x.State != partFailed || x.Error != TroubleInterrupted || r.state() != before {
		t.Errorf("%+v", x)
	}
	w, release = begin()
	release()
	r.svc.Wait()
	all, err := r.PartWorks(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(all.Items, func(x BackupPartWork) bool { return x.ID == w.ID && x.State == partDone }) {
		t.Errorf("%+v", all.Items)
	}
}
