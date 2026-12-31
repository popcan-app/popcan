package desk

import (
	"context"
	"io"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/objectstest"
	"github.com/popcan-app/popcan/internal/objects/own"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func (r *rig) from(a string) netip.Addr { return netip.MustParseAddr(a) }

// ignores takes every condition and heeds none.
type ignores struct{ *objectstest.Store }

func (s *ignores) Put(ctx context.Context, bucket, key string, body io.Reader, size int64, o objects.Object, _ objects.Condition) (string, error) {
	return s.Store.Put(ctx, bucket, key, body, size, o, objects.Condition{})
}

// denies is a storage whose key may not do one thing.
type denies struct {
	*objectstest.Store
	list, make, put, delete, all bool
}

func (s *denies) Buckets(ctx context.Context) ([]string, error) {
	if s.list || s.all {
		return nil, objects.ErrDenied
	}
	return s.Store.Buckets(ctx)
}

func (s *denies) List(ctx context.Context, bucket, prefix, delimiter, next string, most int) (objects.Page, error) {
	if s.all {
		return objects.Page{}, objects.ErrDenied
	}
	return s.Store.List(ctx, bucket, prefix, delimiter, next, most)
}

func (s *denies) MakeBucket(ctx context.Context, bucket string) error {
	if s.make || s.all {
		return objects.ErrDenied
	}
	return s.Store.MakeBucket(ctx, bucket)
}

func (s *denies) Put(ctx context.Context, bucket, key string, body io.Reader, size int64, o objects.Object, c objects.Condition) (string, error) {
	if s.put {
		return "", objects.ErrDenied
	}
	return s.Store.Put(ctx, bucket, key, body, size, o, c)
}

func (s *denies) Delete(ctx context.Context, bucket string, keys []string) ([]string, error) {
	if s.delete {
		return keys, objects.ErrDenied
	}
	return s.Store.Delete(ctx, bucket, keys)
}

func TestAStorageWhoseTestSaysNoIsNotKept(t *testing.T) {
	t.Parallel()
	silent, full, old, wrongClock := objectstest.NewStore(), objectstest.NewStore(), objectstest.NewStore("mine"), objectstest.NewStore()
	silent.Fault(func(f *objectstest.Faults) { f.Silent = true })
	full.Fault(func(f *objectstest.Faults) { f.Full = true })
	old.Fault(func(f *objectstest.Faults) { f.OldList = true })
	wrongClock.Now = func() time.Time { return time.Now().Add(-10 * time.Minute) }
	write(t, old, "mine", "a", "x")
	filled := objectstest.NewStore("mine")
	write(t, filled, "mine", "a", "x")
	for name, x := range map[string]struct {
		c      objects.Client
		bucket string
		code   string
	}{
		"gone":               {silent, "", "unreachable"},
		"full":               {full, "", "disk"},
		"lists come late":    {old, "", "late"},
		"unknown key":        {&denies{Store: objectstest.NewStore(), all: true}, "", "unknown-key"},
		"unknown key, named": {&denies{Store: objectstest.NewStore("mine"), all: true}, "mine", "unknown-key"},
		"may not list":       {&denies{Store: objectstest.NewStore("mine"), list: true}, "", "may-not-list"},
		"may not write":      {&denies{Store: objectstest.NewStore(), put: true}, "", "may-not-write"},
		"may not delete":     {&denies{Store: objectstest.NewStore(), delete: true}, "", "may-not-delete"},
		"no empty bucket":    {&denies{Store: filled, make: true}, "", "not-empty"},
		"not empty":          {filled, "mine", "not-empty"},
		"no such bucket":     {&denies{Store: objectstest.NewStore(), make: true}, "mine", "address"},
		"of the backups":     {objectstest.NewStore("kept"), "kept", "backups"},
	} {
		r := newRig(t)
		r.put(away, x.c)
		r.backups[away+" kept"] = true
		in := r.ask()
		in.Bucket = x.bucket
		got := r.try(in)
		if got.Status != failed || got.Code != x.code {
			t.Errorf("%s: %+v", name, got)
		}
		if name == "may not delete" && len(got.Left) == 0 {
			t.Errorf("%s: nothing is said of what stays there", name)
		}
		if _, err := r.Add(t.Context(), objects.StorageAdd{Try: got.ID, Name: "Cloud"}); err == nil || r.stash.Len() != 0 {
			t.Errorf("%s: it was kept", name)
		}
	}
	r := newRig(t)
	r.put(away, wrongClock)
	if got := r.try(r.ask()); got.Status != passed || got.Minutes != 10 {
		t.Errorf("%+v", got)
	}
}

func TestATestThatIsStoppedLeavesNothing(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	slow := make(chan struct{})
	r.fake(away).Fault(func(f *objectstest.Faults) { f.Slow = slow })
	got, err := r.Try(t.Context(), r.ask())
	r.must(err)
	r.wait("the large files", func() bool {
		x, _ := r.Tried(t.Context(), got.ID)
		return x.Step == "large"
	})
	got, err = r.StopTry(t.Context(), got.ID)
	if err != nil || got.Status != stopped || got.Code != stopped || len(got.Left) != 0 {
		t.Fatalf("%+v %v", got, err)
	}
	if all, _ := r.fake(away).Buckets(t.Context()); len(all) != 0 {
		t.Fatal(all)
	}
	r.is(func() error { _, err := r.Add(t.Context(), objects.StorageAdd{Try: got.ID, Name: "x"}); return err }(), objects.ErrState)
}

func TestAddressesAreBroughtIntoOneForm(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	for _, x := range []struct {
		in           objects.StorageAsk
		address, reg string
	}{
		{objects.StorageAsk{Provider: "amazon", Region: "EU-central-1"}, "https://s3.eu-central-1.amazonaws.com", "eu-central-1"},
		{objects.StorageAsk{Provider: "cloudflare", Account: "0123abc"}, "https://0123abc.r2.cloudflarestorage.com", "auto"},
		{objects.StorageAsk{Provider: "backblaze", Region: "us-west-004"}, "https://s3.us-west-004.backblazeb2.com", "us-west-004"},
		{objects.StorageAsk{Provider: "hetzner", Region: "fsn1"}, "https://fsn1.your-objectstorage.com", "fsn1"},
		{objects.StorageAsk{Provider: "wasabi", Region: "eu-central-2"}, "https://s3.eu-central-2.wasabisys.com", "eu-central-2"},
		{objects.StorageAsk{Address: "NAS.lan:9000/"}, "https://nas.lan:9000", "us-east-1"},
		{objects.StorageAsk{Provider: "other", Address: "http://10.0.0.5:80", Region: "home"}, "http://10.0.0.5", "home"},
		{objects.StorageAsk{Address: "https://s3.eu-central-1.amazonaws.com", Region: ""}, "https://s3.eu-central-1.amazonaws.com", "eu-central-1"},
		{objects.StorageAsk{Provider: "amazon", Region: "a.b/"}, "", ""},
		{objects.StorageAsk{Provider: "cloudflare", Account: "x.evil.com/"}, "", ""},
		{objects.StorageAsk{Provider: "nobody", Address: "https://a.example"}, "", ""},
		{objects.StorageAsk{Address: "https://user:pw@a.example"}, "", ""},
		{objects.StorageAsk{Address: "http://localhost:9000"}, "", ""},
		{objects.StorageAsk{Address: "http://127.0.0.1:9000"}, "", ""},
		{objects.StorageAsk{Address: "https://a.example", Bucket: "../x"}, "", ""},
	} {
		x.in.Kind, x.in.Key = objects.Outside, "AK"
		got, err := r.outside(x.in)
		if got.Address != x.address || got.Region != x.reg || (err == nil) != (x.address != "") {
			t.Errorf("%+v: %q %q %v", x.in, got.Address, got.Region, err)
		}
	}
}

func TestNewKeysReachTheGate(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	id := r.provider("Cloud")
	_, err := r.ForApps().Give(t.Context(), "notes", want("files"), id)
	r.must(err)
	first, err := r.Client(t.Context(), id)
	r.must(err)
	same := r.try(objects.StorageAsk{ID: id, Kind: objects.Outside})
	if same.Status != passed {
		t.Fatalf("%+v", same)
	}
	_, err = r.Try(t.Context(), objects.StorageAsk{ID: id, Kind: objects.Outside, Key: "OTHER"})
	r.is(err, objects.ErrInvalid)
	_, err = r.Try(t.Context(), objects.StorageAsk{ID: id, Kind: objects.Outside, Address: "https://evil.example"})
	r.is(err, objects.ErrInvalid)
	next := r.try(objects.StorageAsk{ID: id, Kind: objects.Outside, Key: "SECOND", Secret: "second-secret"})
	r.is(func() error { _, err := r.Add(t.Context(), objects.StorageAdd{Try: next.ID, Name: "x"}); return err }(), objects.ErrState)
	c, err := r.Change(t.Context(), id, objects.StorageChange{Try: next.ID})
	s, _ := r.Storage(id)
	if err != nil || c.AccessKey != "SECOND" || s.Secret.Open() != "second-secret" {
		t.Fatal(c, err)
	}
	r.again()
	if s, _ := r.Storage(id); s.Secret.Open() != "second-secret" || r.stash.Len() != 2 {
		t.Fatal(s, r.stash.Len())
	}
	if now, _ := r.Client(t.Context(), id); r.store(s) != now || first == nil {
		t.Fatal("the client is an old one")
	}
	// Another account does not have the buckets of this one.
	moved := r.try(objects.StorageAsk{ID: id, Kind: objects.Outside, Address: "https://two.example", Key: "THIRD", Secret: "third-secret"})
	_, err = r.Change(t.Context(), id, objects.StorageChange{Try: moved.ID})
	r.is(err, objects.ErrInUse)
	r.put(away, objectstest.NewStore())
	empty := r.try(objects.StorageAsk{ID: id, Kind: objects.Outside, Key: "FOURTH", Secret: "fourth-secret"})
	_, err = r.Change(t.Context(), id, objects.StorageChange{Try: empty.ID})
	r.is(err, objects.ErrNotFound)
}

func TestAKeyForOneBucketServesOneApp(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	one := &denies{Store: objectstest.NewStore("mine"), list: true, make: true}
	r.put(away, one)
	in := r.ask()
	in.Bucket = "mine"
	got := r.try(in)
	if got.Status != passed || got.Can.ListBuckets != objects.No || got.Can.MakeBuckets != objects.No {
		t.Fatalf("%+v", got)
	}
	c, err := r.Add(t.Context(), objects.StorageAdd{Try: got.ID, Name: "One"})
	r.must(err)
	_, err = r.ForApps().Give(t.Context(), "notes", want("a", "b"), c.ID)
	r.is(err, objects.ErrInUse)
	r.must(r.ForApps().End(t.Context(), "notes", true))
	v, err := r.ForApps().Give(t.Context(), "notes", want("files"), c.ID)
	r.must(err)
	if b, _ := r.Bucket(v.Buckets["files"]); b.At.Bucket != "mine" {
		t.Fatal(b)
	}
	o, _ := r.Offers(t.Context(), "", spec.Copies{}, 1)
	if o[0].Why != "one-bucket" {
		t.Fatal(o)
	}
	write(t, one, "mine", "a", "x")
	r.must(r.ForApps().End(t.Context(), "notes", true))
	if all, _ := one.Store.Buckets(t.Context()); len(all) != 1 || len(one.Files("mine")) != 0 {
		t.Fatal("the bucket of the owner is gone, or not empty", all)
	}
}

func TestAStorageOfAnEarlierReleaseGetsTheNewImage(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	id := r.home("Home")
	old := strings.Replace(own.Image, "sha256:6", "sha256:7", 1)
	_, err := r.st.DB.ExecContext(t.Context(), "UPDATE storage_places SET image = ?", old)
	r.must(err)
	r.again()
	r.once()
	rows, err := r.st.Q.StoragePlaces(t.Context())
	r.must(err)
	p, err := r.engine.Plan(t.Context(), own.App(id))
	r.must(err)
	if rows[0].Image != own.Image || p.Services[0].Image.String() != own.Image || r.hidden(id).State != "healthy" {
		t.Fatal(rows[0].Image, p.Services[0].Image, r.log)
	}
}
