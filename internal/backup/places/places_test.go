package places

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/enginetest"
	"github.com/popcan-app/popcan/internal/dialguard"
)

const secretText = "made-up/SECRET+value"

var key = engine.NewSecret("the common key")

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func options(t *testing.T) Options {
	t.Helper()
	dir := t.TempDir()
	o := Options{
		Keys: filepath.Join(dir, "data", "backup-keys"), Areas: filepath.Join(dir, "data", "backups", "areas"),
		Disks: &enginetest.Disks{Root: filepath.Join(dir, "disks")}, Allow: dialguard.Home.Allows,
	}
	plug(t, o, "usb")
	return o
}

func disks(o Options) *enginetest.Disks { return o.Disks.(*enginetest.Disks) }

func plug(t *testing.T, o Options, name string) string {
	t.Helper()
	at, err := disks(o).Add(name)
	must(t, err)
	return at
}

func open(t *testing.T, o Options) *Book {
	t.Helper()
	b, err := Open(o)
	must(t, err)
	return b
}

func bucket() Place {
	return Place{Name: "Cloud", Kind: KindS3, Address: "s3.example.com", Bucket: "copies", AccessKey: "AKEXAMPLE", Secret: engine.NewSecret(secretText)}
}

func disk() Place { return Place{Name: "USB disk", Kind: KindDisk, Disk: enginetest.DiskID("usb")} }

func save(t *testing.T, b *Book, p Place) Place {
	t.Helper()
	p, err := b.Save(t.Context(), p, nil)
	must(t, err)
	return p
}

func TestTheListIsAPrivateFileThatComesBack(t *testing.T) {
	t.Parallel()
	o := options(t)
	b := open(t, o)
	if all := b.List(); len(all) != 1 || all[0].ID != Here {
		t.Fatalf("%+v", all)
	}
	if _, err := os.Stat(o.Keys); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("opening makes the folder, and the first key of the backups would never be made")
	}
	s3, usb := save(t, b, bucket()), save(t, b, disk())
	at := filepath.Join(o.Keys, fileList)
	st, err := os.Stat(at)
	must(t, err)
	if st.Mode().Perm() != 0o600 {
		t.Fatal(st.Mode())
	}
	files, err := os.ReadDir(o.Keys)
	must(t, err)
	if len(files) != 1 {
		t.Fatalf("%d files beside the list", len(files)-1)
	}
	again := open(t, o)
	got, err := again.Get(s3.ID)
	must(t, err)
	if !got.Secret.Equal(s3.Secret) || got.Address != "https://s3.example.com" || got.Region != defaultRegion || got.Server != usb.Server {
		t.Fatalf("%+v", got)
	}
	must(t, again.Remove(s3.ID))
	raw, err := os.ReadFile(at)
	must(t, err)
	if strings.Contains(string(raw), secretText) {
		t.Fatal("a removed place leaves its secret")
	}
	if err := again.Remove(Here); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestASecretLeavesOnlyIntoTheFile(t *testing.T) {
	t.Parallel()
	p := save(t, open(t, options(t)), bucket())
	raw, err := json.Marshal(p)
	must(t, err)
	r, err := p.reachS3("popcan")
	must(t, err)
	r.Files = nil
	for _, said := range []string{string(raw), fmt.Sprintf("%+v %#v", p, p), fmt.Sprintf("%+v", r)} {
		if strings.Contains(said, secretText) {
			t.Fatal("the secret is in what may be shown")
		}
	}
}

func TestADamagedListIsNeverWrittenOver(t *testing.T) {
	t.Parallel()
	o := options(t)
	save(t, open(t, o), bucket())
	at := filepath.Join(o.Keys, fileList)
	must(t, os.WriteFile(at, []byte(`{"version":1`), 0o600))
	b, err := Open(o)
	if !errors.Is(err, ErrFile) {
		t.Fatal(err)
	}
	_, saved := b.Save(t.Context(), disk(), nil)
	_, shown := b.PublicKey()
	_, out := b.Export()
	for _, err := range []error{saved, shown, out, b.Remove("x"), b.Suggest([]byte(`{}`))} {
		if !errors.Is(err, ErrFile) {
			t.Error(err)
		}
	}
	if raw, _ := os.ReadFile(at); string(raw) != `{"version":1` {
		t.Fatal("the damaged list was replaced")
	}
	if _, err := b.At(b.here()).Reach(t.Context(), "popcan"); err != nil {
		t.Fatal("this server is gone too:", err)
	}
}

func TestATestThatFailsKeepsNothing(t *testing.T) {
	t.Parallel()
	o := options(t)
	b := open(t, o)
	away := errors.New("away")
	if _, err := b.Save(t.Context(), disk(), func(ctx context.Context, p Place) error {
		if _, err := b.At(p).Reach(ctx, "popcan"); err != nil {
			t.Error("the marker is not there for the test:", err)
		}
		must(t, os.Remove(filepath.Join(disks(o).Root, "usb", backupsDir, prefix+p.Server, "popcan")))
		return away
	}); !errors.Is(err, away) {
		t.Fatal(err)
	}
	left, err := os.ReadDir(filepath.Join(disks(o).Root, "usb", backupsDir))
	must(t, err)
	if len(b.List()) != 1 || len(left) != 0 {
		t.Fatal("something stayed")
	}
}

func TestAChangeKeepsSecretsForTheSameAddressOnly(t *testing.T) {
	t.Parallel()
	b := open(t, options(t))
	p := save(t, b, bucket())
	in := p
	in.Name, in.Secret = "Other name", engine.Secret{}
	if got := save(t, b, in); !got.Secret.Equal(p.Secret) || got.Name != "Other name" {
		t.Fatal("the secret is lost")
	}
	in.Address = "https://elsewhere.example"
	var w *Wrong
	if _, err := b.Save(t.Context(), in, nil); !errors.As(err, &w) || w.Field != "secret" {
		t.Fatal("a secret goes to another address unasked:", err)
	}
	in.Kind = KindDisk
	if _, err := b.Save(t.Context(), in, nil); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	in.ID = "aaaaaaaaaaaaaaaa"
	if _, err := b.Save(t.Context(), in, nil); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestOnePlaceIsInTheListOnce(t *testing.T) {
	t.Parallel()
	b := open(t, options(t))
	p := bucket()
	p.Address, p.Region = "s3.amazonaws.com", "eu-central-1"
	save(t, b, p)
	for _, address := range []string{"s3.eu-central-1.amazonaws.com", "https://s3-eu-central-1.amazonaws.com/", "S3.dualstack.eu-central-1.amazonaws.com"} {
		p.Address, p.Region = address, ""
		if _, err := b.Save(t.Context(), p, nil); !errors.Is(err, ErrDuplicate) {
			t.Errorf("%s: %v", address, err)
		}
	}
	for i := len(b.list.Places); i < Max; i++ {
		p.Folder = fmt.Sprint("f", i)
		save(t, b, p)
	}
	p.Folder = "more"
	if _, err := b.Save(t.Context(), p, nil); !errors.Is(err, ErrLimit) {
		t.Fatal(err)
	}
}

func TestADiskWithoutItsMarkerIsAway(t *testing.T) {
	t.Parallel()
	o := options(t)
	b := open(t, o)
	p := save(t, b, disk())
	r, err := b.At(p).Reach(t.Context(), "popcan")
	must(t, err)
	if r.Folder != filepath.Join(disks(o).Root, "usb", backupsDir, prefix+p.Server, "popcan") {
		t.Fatal(r.Folder)
	}
	must(t, os.Rename(filepath.Join(disks(o).Root, "usb"), filepath.Join(disks(o).Root, "drawer")))
	if _, err := b.At(p).Reach(t.Context(), "popcan"); !errors.Is(err, engine.ErrPlaceGone) || !b.Gone(t.Context(), p) {
		t.Fatal("a disk that is not connected is used:", err)
	}
	plug(t, o, "usb")
	if _, err := b.At(p).Reach(t.Context(), "popcan"); !errors.Is(err, engine.ErrPlaceGone) {
		t.Fatal(err)
	}
	p.Name = "Renamed"
	save(t, b, p)
	if left, _ := os.ReadDir(filepath.Join(disks(o).Root, "usb", backupsDir)); len(left) != 0 {
		t.Fatal("a disk that is not mounted was filled")
	}
}

func TestADiskLeadsNowhereElse(t *testing.T) {
	t.Parallel()
	o := options(t)
	b := open(t, o)
	out := t.TempDir()
	for _, id := range []string{"usb", "../data", "/", "", "../../0123-4567-89ab-cdef-0123456789ab", strings.ToUpper(enginetest.DiskID("usb"))} {
		p := disk()
		p.Disk = id
		var w *Wrong
		if _, err := b.Save(t.Context(), p, nil); !errors.As(err, &w) || w.Field != "disk" {
			t.Errorf("%q: %v", id, err)
		}
	}
	must(t, os.Mkdir(filepath.Join(disks(o).Root, "link"), 0o700))
	must(t, os.Symlink(out, filepath.Join(disks(o).Root, "link", backupsDir)))
	link := disk()
	link.Disk = enginetest.DiskID("link")
	if _, err := b.Save(t.Context(), link, nil); !errors.Is(err, engine.ErrPlaceGone) {
		t.Error("a link instead of the folder for backups is followed:", err)
	}
	if left, _ := os.ReadDir(out); len(left) != 0 {
		t.Error("something was made behind the link")
	}
	gone := disk()
	gone.Disk = enginetest.DiskID("unplugged")
	var tr *Trouble
	if _, err := b.Save(t.Context(), gone, nil); !errors.As(err, &tr) || tr.Step != StepReach || !errors.Is(err, engine.ErrPlaceGone) {
		t.Error(err)
	}
	p := save(t, b, disk())
	must(t, os.Symlink(out, filepath.Join(disks(o).Root, "usb", backupsDir, prefix+p.Server, "phone")))
	if _, err := b.At(p).Reach(t.Context(), "phone"); !errors.Is(err, engine.ErrPlaceGone) {
		t.Fatal("a link on the disk leads the run elsewhere:", err)
	}
	for _, thing := range []string{"", "..", "a/b", ".popcan-place", "Phone"} {
		if _, err := b.At(p).Reach(t.Context(), thing); !errors.Is(err, engine.ErrInvalid) {
			t.Errorf("%q: %v", thing, err)
		}
	}
	if b.OnThisDisk(t.Context(), p) || !b.OnThisDisk(t.Context(), b.here()) || b.OnThisDisk(t.Context(), bucket()) {
		t.Error("another disk is taken for that of the server")
	}
	disks(o).OnMain("usb")
	if !b.OnThisDisk(t.Context(), p) {
		t.Error("the same drive is not recognised")
	}
	if !b.OnDisk(t.Context(), p, p.Disk) || b.OnDisk(t.Context(), b.here(), "another") || b.OnDisk(t.Context(), bucket(), p.Disk) {
		t.Error("what is lost with another disk is not told apart")
	}
	b.o.Disks = unsure{}
	if !b.OnThisDisk(t.Context(), p) {
		t.Error("what nobody knows is taken for safe")
	}
}

type unsure struct{}

func (unsure) Ready(context.Context, string) (string, error) { return "", errors.New("unknown") }

func (unsure) SharesDrive(context.Context, string, string, string) (bool, error) {
	return false, errors.New("unknown")
}

func TestTheWayToS3(t *testing.T) {
	t.Parallel()
	b := open(t, options(t))
	p := bucket()
	p.Address, p.Folder = "https://s3.eu-central-1.amazonaws.com", "/a/b/"
	p = save(t, b, p)
	a, err := b.Area(t.Context(), p, "popcan", key, "")
	must(t, err)
	must(t, a.Check())
	if a.Reach.URL != "s3:https://s3.eu-central-1.amazonaws.com/copies/a/b/popcan-"+p.Server+"/popcan" {
		t.Error(a.Reach.URL)
	}
	if e := a.Reach.Ends; len(e) != 2 || e[0] != (engine.End{Host: "s3.eu-central-1.amazonaws.com", Port: 443}) || e[1] != (engine.End{Host: "s3.dualstack.eu-central-1.amazonaws.com", Port: 443}) {
		t.Error(e)
	}
	p.Address, p.Region = "http://[fd12::1]:9000", "home"
	must(t, p.tidy())
	r, err := p.reachS3("popcan")
	must(t, err)
	if r.Ends[0] != (engine.End{Host: "fd12::1", Port: 9000}) || len(r.Ends) != 1 || r.Options[1].Text != "s3.region=home" {
		t.Errorf("%+v", r)
	}
}

func TestWhatIsTypedIsChecked(t *testing.T) {
	t.Parallel()
	b := open(t, options(t))
	b.o.Allow = dialguard.Network.Allows
	server := Place{Name: "NAS", Kind: KindSFTP, Host: "NAS.example", User: "copies", Folder: "/volume/copies", HostKey: hostLine(t), Password: engine.NewSecret("pass word")}
	for _, c := range []struct {
		field string
		from  Place
		do    func(*Place)
	}{
		{"", server, func(*Place) {}},
		{"", server, func(p *Place) { p.Folder = "Sicherung älter/1" }},
		{"", server, func(p *Place) { p.Folder = "" }},
		{"", server, func(p *Place) { p.Host = "192.168.1.20" }},
		{"", server, func(p *Place) { p.Host = "[fd12::1]" }},
		{"", server, func(p *Place) { p.ByKey, p.Password = true, engine.Secret{} }},
		{"name", server, func(p *Place) { p.Name = " " }},
		{"name", server, func(p *Place) { p.Name = "a\nb" }},
		{"kind", server, func(p *Place) { p.Kind = KindHere }},
		{"host", server, func(p *Place) { p.Host = "nas.example:22" }},
		{"host", server, func(p *Place) { p.Host = "-oProxyCommand=x" }},
		{"host", server, func(p *Place) { p.Host = "localhost" }},
		{"host", server, func(p *Place) { p.Host = "::1" }},
		{"host", server, func(p *Place) { p.Host = "169.254.169.254" }},
		{"port", server, func(p *Place) { p.Port = 65536 }},
		{"user", server, func(p *Place) { p.User = "a@b" }},
		{"folder", server, func(p *Place) { p.Folder = "/" }},
		{"folder", server, func(p *Place) { p.Folder = "~/copies" }},
		{"folder", server, func(p *Place) { p.Folder = "a/../../b" }},
		{"folder", server, func(p *Place) { p.Folder = "a\x00b" }},
		{"hostKey", server, func(p *Place) { p.HostKey = "ssh-ed25519 nonsense" }},
		{"password", server, func(p *Place) { p.Password = engine.Secret{} }},
		{"password", server, func(p *Place) { p.Password = engine.NewSecret("a\nb") }},
		{"", bucket(), func(p *Place) { p.Address = "http://minio.example:9000/" }},
		{"address", bucket(), func(p *Place) { p.Address = "" }},
		{"address", bucket(), func(p *Place) { p.Address = "ftp://s3.example.com" }},
		{"address", bucket(), func(p *Place) { p.Address = "https://user:pw@s3.example.com" }},
		{"address", bucket(), func(p *Place) { p.Address = "https://s3.example.com/copies" }},
		{"address", bucket(), func(p *Place) { p.Address = "https://127.0.0.1:9000" }},
		{"address", bucket(), func(p *Place) { p.Address = "https://copies.s3.eu-central-1.amazonaws.com" }},
		{"address", bucket(), func(p *Place) { p.Address = "http://s3.eu-central-1.amazonaws.com" }},
		{"region", bucket(), func(p *Place) { p.Address = "s3.amazonaws.com" }},
		{"region", bucket(), func(p *Place) { p.Address, p.Region = "s3.eu-central-1.amazonaws.com", "us-east-1" }},
		{"region", bucket(), func(p *Place) { p.Address, p.Region = "s3.amazonaws.com", "cn-north-1" }},
		{"region", bucket(), func(p *Place) { p.Region = "a b" }},
		{"bucket", bucket(), func(p *Place) { p.Bucket = "a/b" }},
		{"bucket", bucket(), func(p *Place) { p.Bucket = "10.0.0.1" }},
		{"accessKey", bucket(), func(p *Place) { p.AccessKey = "a\nb" }},
		{"secret", bucket(), func(p *Place) { p.Secret = engine.NewSecret("%(aws_access_key_id)s") }},
	} {
		p := c.from
		c.do(&p)
		_, err := b.Save(t.Context(), p, func(context.Context, Place) error { return errEnough })
		var w *Wrong
		if c.field == "" && !errors.Is(err, errEnough) || c.field != "" && (!errors.As(err, &w) || w.Field != c.field || !errors.Is(err, ErrInvalid)) {
			t.Errorf("%s: %q %+v: %v", c.field, p.Host+p.Address, p, err)
		}
	}
}

var errEnough = errors.New("good enough")

func TestSuggestionsWaitForAYes(t *testing.T) {
	t.Parallel()
	oldSide := options(t)
	old := open(t, oldSide)
	usb, s3 := save(t, old, disk()), save(t, old, bucket())
	raw, err := old.Export()
	must(t, err)
	fake := enginetest.NewFake()
	area := func(b *Book, p Place) engine.Area {
		a, err := b.Area(t.Context(), p, "popcan", key, "")
		must(t, err)
		return a
	}
	must(t, fake.Init(t.Context(), area(old, usb), nil))
	must(t, old.Hold(t.Context(), fake, area(old, usb)))

	o := options(t)
	o.Disks = oldSide.Disks
	b := open(t, o)
	must(t, b.Suggest(raw))
	b = open(t, o)
	if len(b.List()) != 1 || len(b.Suggested()) != 2 {
		t.Fatalf("%d places, %d suggestions", len(b.List()), len(b.Suggested()))
	}
	if st, err := os.Stat(filepath.Join(o.Keys, fileFound)); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatal(st, err)
	}
	if err := b.Hold(t.Context(), fake, area(b, usb)); !errors.Is(err, ErrTaken) {
		t.Fatal("a new server writes before a yes:", err)
	}
	got, err := b.Accept(t.Context(), usb.ID, func(ctx context.Context, p Place) error {
		_, err := b.Take(ctx, fake, p, area(b, p), OffUnsaid)
		return err
	})
	must(t, err)
	if got.Server != usb.Server || len(b.Suggested()) != 1 || len(b.List()) != 2 {
		t.Fatalf("%+v", got)
	}
	must(t, b.Hold(t.Context(), fake, area(b, got)))
	if err := old.Hold(t.Context(), fake, area(old, usb)); !errors.Is(err, ErrTaken) {
		t.Fatal("the old server goes on writing:", err)
	}
	_, err = old.Take(t.Context(), fake, usb, area(old, usb), OffUnsaid)
	must(t, err)
	if err := b.Hold(t.Context(), fake, area(b, got)); !errors.Is(err, ErrTaken) {
		t.Fatal(err)
	}

	must(t, b.Dismiss())
	if _, err := b.Accept(t.Context(), s3.ID, nil); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	must(t, b.Suggest(raw))
	if len(b.Suggested()) != 0 {
		t.Fatal("a server with places of its own takes those of a backup")
	}
	if _, err := os.Stat(filepath.Join(o.Keys, fileFound)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("secrets of dismissed places stay")
	}
}

func TestTheTestOfAPlaceNamesWhatFails(t *testing.T) {
	t.Parallel()
	b := open(t, options(t))
	p := save(t, b, disk())
	area, err := b.Area(t.Context(), p, "popcan", key, "")
	must(t, err)
	for _, c := range []struct {
		step Step
		op   enginetest.Op
		err  error
	}{
		{StepMake, enginetest.Init, engine.ErrRefused},
		{StepMake, enginetest.Init, engine.ErrNoSpace},
		{StepOpen, enginetest.Keys, engine.ErrKey},
		{StepWrite, enginetest.AddKey, engine.ErrRefused},
		{StepClean, enginetest.RemoveKey, engine.ErrPlaceGone},
	} {
		fake := enginetest.NewFake()
		fake.Fail(area.Name, c.op, c.err)
		_, err := b.Try(t.Context(), fake, p, Trial{Thing: "popcan", Key: key})
		var tr *Trouble
		if !errors.As(err, &tr) || tr.Step != c.step || !errors.Is(err, c.err) {
			t.Errorf("%s: %v", c.step, err)
		}
	}
	fake := enginetest.NewFake()
	fake.Fail(area.Name, enginetest.RemoveKey, engine.ErrRefused)
	for _, made := range []bool{true, false, false} {
		got, err := b.Try(t.Context(), fake, p, Trial{Thing: "popcan", Key: key})
		if err != nil || !got.KeepsAll || got.Made != made || got.Hint == "" {
			t.Fatalf("%+v %v", got, err)
		}
	}
	keys, err := fake.Keys(t.Context(), area)
	must(t, err)
	if len(keys) != 2 {
		t.Fatalf("tests pile up %d keys where nothing can be removed", len(keys))
	}
	fake.Fail(area.Name, enginetest.RemoveKey, nil)
	if got, err := b.Try(t.Context(), fake, p, Trial{Thing: "popcan", Key: key}); err != nil || got.KeepsAll {
		t.Fatalf("%+v %v", got, err)
	}
	if keys, _ := fake.Keys(t.Context(), area); len(keys) != 1 {
		t.Fatalf("%d keys are left", len(keys))
	}
	if _, err := b.Try(t.Context(), fake, p, Trial{Thing: "popcan", Key: engine.NewSecret("another")}); !errors.Is(err, engine.ErrKey) {
		t.Fatal(err)
	}
}

func TestTwoServersThatTookAnAreaAtOnceAgree(t *testing.T) {
	t.Parallel()
	a := engine.Area{Name: "popcan-x", Key: key, Reach: engine.Reach{Folder: "/x"}}
	low, high := "popcan-writer-2-"+strings.Repeat("a", 16), "popcan-writer-2-"+strings.Repeat("b", 16)
	for _, names := range [][]string{{low, high}, {high, low}} {
		fake := enginetest.NewFake()
		must(t, fake.Init(t.Context(), a, nil))
		for _, name := range append(names, "popcan-writer-1-"+strings.Repeat("c", 16), "popcan-writer-9-short") {
			_, err := fake.AddKey(t.Context(), a, nobody(), name)
			must(t, err)
		}
		if n, id, err := writerOf(t.Context(), fake, a); err != nil || n != 2 || id != strings.Repeat("b", 16) {
			t.Fatal(n, id, err)
		}
	}
}

func TestAPlaceThatHangsIsSlow(t *testing.T) {
	t.Parallel()
	b := open(t, options(t))
	p := save(t, b, disk())
	fake := enginetest.NewFake()
	t.Cleanup(fake.Hold("popcan-" + p.ID))
	b.limit = time.Millisecond
	var tr *Trouble
	if _, err := b.Try(t.Context(), fake, p, Trial{Thing: "popcan", Key: key}); !errors.As(err, &tr) || !errors.Is(err, ErrSlow) {
		t.Fatal(err)
	}
}

func TestAnAddressOfThisServerIsRefusedByName(t *testing.T) {
	t.Parallel()
	b := open(t, options(t))
	b.o.Allow = func(a netip.Addr) bool { return !a.IsLoopback() }
	if err := b.knock(t.Context(), Place{Kind: KindS3, Address: "http://localhost:9"}); !errors.Is(err, ErrAddress) {
		t.Fatal(err)
	}
}

func FuzzDecode(f *testing.F) {
	f.Add([]byte(`{"version":1,"server":"aaaaaaaa","writer":"aaaaaaaaaaaaaaaa","ssh":"","places":[]}`))
	k, err := newKey()
	if err != nil {
		f.Fatal(err)
	}
	p := bucket()
	p.ID, p.Server = "aaaaaaaaaaaaaaaa", "aaaaaaaa"
	if err := p.tidy(); err != nil {
		f.Fatal(err)
	}
	raw, err := list{Server: "aaaaaaaa", Writer: "aaaaaaaaaaaaaaaa", key: k, Places: []Place{p}}.encode()
	if err != nil {
		f.Fatal(err)
	}
	if l, err := decode(raw); err != nil || len(l.Places) != 1 {
		f.Fatal("the seed is not a list")
	}
	f.Add(raw)
	f.Fuzz(func(t *testing.T, raw []byte) {
		l, err := decode(raw)
		if err != nil {
			return
		}
		again, err := l.encode()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := decode(again); err != nil {
			t.Fatal("a list that was read is not read again")
		}
		for _, p := range l.Places {
			if p.Kind == KindDisk {
				continue
			}
			r, err := door{nil, p}.Reach(t.Context(), "popcan")
			if err != nil || r.Check() != nil {
				t.Fatalf("no way to a place that was read: %v", err)
			}
		}
	})
}

func TestABucketServesABackupOrAnApp(t *testing.T) {
	t.Parallel()
	o := options(t)
	o.Apps = func(address, bucket string) bool {
		return address == "https://s3.example.com" && bucket == "notes-files"
	}
	b := open(t, o)
	taken := bucket()
	taken.Address, taken.Bucket = "HTTPS://S3.example.com:443/", "notes-files"
	if _, err := b.Save(t.Context(), taken, nil); !errors.Is(err, ErrInvalid) || len(b.List()) != 1 {
		t.Fatal("the bucket of an app became a place", err)
	}
	save(t, b, bucket())
	at, region, err := S3Address(" S3.example.com ", "")
	if err != nil || at != "https://s3.example.com" || region != "us-east-1" || !b.HasBucket(at, "copies") || b.HasBucket(at, "notes-files") || b.HasBucket("https://other.example", "copies") {
		t.Fatal(at, region, err)
	}
	for _, bad := range [][2]string{{"ftp://a.example", ""}, {"https://a.example/x", ""}, {"https://a.example", "a b"}, {"https://s3.eu-west-1.amazonaws.com", "eu-west-2"}} {
		if _, _, err := S3Address(bad[0], bad[1]); !errors.Is(err, ErrInvalid) {
			t.Error(bad, err)
		}
	}
}
