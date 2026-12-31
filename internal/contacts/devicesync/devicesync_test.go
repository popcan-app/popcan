package devicesync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/contacts"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/store"
)

type fakeDev struct {
	d   fleet.Device
	srv *deviceapitest.Server
	cl  *deviceapi.Client
}

type fakeFleet struct {
	mu  sync.Mutex
	dev *fakeDev
}

func (f *fakeFleet) set(t *testing.T, features ...string) *fakeDev {
	st := deviceapitest.Default()
	st.Features = append(st.Features, features...)
	srv := deviceapitest.New(st)
	cl, err := deviceapi.New(t.Context(), srv.Pipe(), deviceapi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cl.Close() })
	d := &fakeDev{d: fleet.Device{ID: fleet.PhoneID, Name: "Phone", Kind: devices.Phone, State: devices.Running, Connected: true, Features: st.Features}, srv: srv, cl: cl}
	f.mu.Lock()
	f.dev = d
	f.mu.Unlock()
	return d
}

func (f *fakeFleet) Get(context.Context) (fleet.Device, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.dev == nil {
		return fleet.Device{ID: fleet.PhoneID, Name: "Phone", Kind: devices.Phone, State: devices.Stopped}, nil
	}
	return f.dev.d, nil
}

func (f *fakeFleet) Do(_ context.Context, fn func(*deviceapi.Client) error) error {
	f.mu.Lock()
	d := f.dev
	f.mu.Unlock()
	if d == nil || d.d.State != devices.Running {
		return fleet.ErrNotRunning
	}
	return fn(d.cl)
}

func (f *fakeFleet) Subscribe(context.Context) (<-chan deviceapi.Event, func(), error) {
	f.mu.Lock()
	d := f.dev
	f.mu.Unlock()
	if d == nil || d.d.State != devices.Running {
		return nil, nil, fleet.ErrNotRunning
	}
	return d.cl.Events(), func() {}, nil
}

type settingsMap map[string]string

func (m settingsMap) get(_ context.Context, k string) string { return m[k] }

func setup(t *testing.T) (*Engine, *contacts.Service, *fakeFleet, settingsMap) {
	st, err := store.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := contacts.New(st, time.Now)
	set := settingsMap{}
	svc.SetSettings(set.get)
	fl := &fakeFleet{}
	e := New(Options{Contacts: svc, Fleet: fl})
	svc.SetSync(e)
	return e, svc, fl, set
}

func count(calls []string, m string) int {
	n := 0
	for _, c := range calls {
		if c == m {
			n++
		}
	}
	return n
}

func TestTwoWaySync(t *testing.T) {
	e, svc, fl, _ := setup(t)
	ctx := t.Context()
	phone := fl.set(t, FeatureContacts, FeatureVisibility)
	ann, _ := svc.Create(ctx, contacts.ContactInput{Name: "Ann Example", Phones: []contacts.ContactValue{{Label: "mobile", Value: "+1 555 0100"}, {Label: "fax", Value: "+1 555 0101"}, {Label: "boat", Value: "+1 555 0102"}}, Labels: []string{"Family"}, Favorite: true})
	local := phone.srv.DeviceContactAdd(deviceapi.Contact{Name: deviceapi.ContactName{Given: "Bob", Family: "Example"}, Phones: []deviceapi.ContactPhone{{Number: "+1 555 0110", Type: "work"}}, Groups: []string{"Work"}}, "com.example.chat")
	res, err := e.SyncNow(ctx)
	if err != nil || res.Added != 1 || res.Pushed != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	pc := phone.srv.DeviceContacts()
	if len(pc) != 2 {
		t.Fatalf("phone %+v", pc)
	}
	var bobID string
	for _, c := range pc {
		switch c.Contact.Name.Display {
		case "Ann Example":
			if c.ID != ann.ID || c.Version != "1" || !c.Contact.Starred || c.Contact.Groups[0] != "Family" || c.Contact.Phones[1].Type != "fax_home" || c.Contact.Phones[2].Type != "custom" || c.Contact.Phones[2].Label != "boat" {
				t.Fatalf("ann on phone %+v", c.Contact)
			}
		case "":
			if c.LocalID != local || c.ID == "" {
				t.Fatalf("bob not acked %+v", c)
			}
			bobID = c.ID
		}
	}
	bob, err := svc.Get(ctx, bobID)
	if err != nil || bob.Name != "Bob Example" || bob.Source != "device" || bob.Labels[0] != "Work" || bob.Phones[0].Label != "work" {
		t.Fatalf("%+v %v", bob, err)
	}

	phone.srv.DeviceContactEdit(local, func(c *deviceapi.Contact) { c.Note = "edited on the phone" })
	_, _ = svc.Update(ctx, ann.ID, contacts.ContactChange{Name: "Ann B. Example", Labels: []string{"Family"}})
	if _, err := e.SyncNow(ctx); err != nil {
		t.Fatal(err)
	}
	if b, _ := svc.Get(ctx, bobID); b.Note != "edited on the phone" || b.Labels[0] != "Work" {
		t.Fatalf("%+v", b)
	}

	if err := svc.Delete(ctx, ann.ID); err != nil {
		t.Fatal(err)
	}
	phone.srv.DeviceContactDelete(local)
	if _, err := e.SyncNow(ctx); err != nil {
		t.Fatal(err)
	}
	if n := len(phone.srv.DeviceContacts()); n != 0 {
		t.Fatalf("deletions did not spread: %d left", n)
	}
	if l, _ := svc.List(ctx, "", false, "", 10); l.Total != 0 {
		t.Fatalf("%+v", l.Items)
	}
	st, _ := svc.SyncStatus(ctx)
	if !st.Available || !st.Enabled || st.SyncedAt == 0 || !st.Supported {
		t.Fatalf("%+v", st)
	}
}

func TestDisabledDeviceIsLeftAlone(t *testing.T) {
	e, svc, fl, _ := setup(t)
	ctx := t.Context()
	d := fl.set(t, FeatureContacts)
	_ = svc.SetSyncEnabled(ctx, false)
	_, _ = svc.Create(ctx, contacts.ContactInput{Name: "Ann"})
	if res, _ := e.SyncNow(ctx); res.Pushed != 0 || count(d.srv.Calls(), "contacts.push") != 0 {
		t.Fatal("disabled phone synced")
	}
	l, _ := svc.List(ctx, "", false, "", 1)
	if err := svc.PushToPhone(ctx, l.Items[0].ID); err != nil {
		t.Fatal(err)
	}
	if len(d.srv.DeviceContacts()) != 1 {
		t.Fatal("push one did not reach the phone")
	}
}

func TestPagingTenThousand(t *testing.T) {
	e, svc, fl, _ := setup(t)
	ctx := t.Context()
	src := fl.set(t, FeatureContacts)
	n := pagingContacts
	people := make([]deviceapi.Contact, n)
	for i := range people {
		people[i] = deviceapi.Contact{Name: deviceapi.ContactName{Display: fmt.Sprintf("Person %05d", i)}}
	}
	src.srv.DeviceContactsAdd(people)
	res, err := e.SyncNow(ctx)
	if err != nil || res.Added != n {
		t.Fatalf("%+v %v", res, err)
	}
	calls := (n + Batch - 1) / Batch
	if got := svc.Count(ctx); got != n {
		t.Fatalf("popcan has %d", got)
	}
	if got := count(src.srv.Calls(), "contacts.pull"); got < calls {
		t.Fatalf("pulled in %d calls", got)
	}
	before := count(src.srv.Calls(), "contacts.push")
	if _, err := e.SyncNow(ctx); err != nil || count(src.srv.Calls(), "contacts.push") != before {
		t.Fatal("an idle sync pushed again")
	}
}

func TestStaleAcksDoNotDuplicate(t *testing.T) {
	e, svc, fl, _ := setup(t)
	ctx := t.Context()
	d := fl.set(t, FeatureContacts)
	r := d.srv.DeviceContactAdd(deviceapi.Contact{Name: deviceapi.ContactName{Display: "Ann"}})
	d.srv.Handle("contacts.ack", func(*deviceapitest.Call) (any, error) {
		return map[string]any{"acked": 0, "stale": []string{string(r)}}, nil
	})
	for range 3 {
		if _, err := e.SyncNow(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if n := svc.Count(ctx); n != 1 {
		t.Fatalf("stale acks made %d contacts", n)
	}
}

func TestHostileDevice(t *testing.T) {
	e, svc, fl, _ := setup(t)
	ctx := t.Context()
	d := fl.set(t, FeatureContacts, FeatureVisibility)
	big := strings.Repeat("\u202e", 20000)
	pulls := 0
	d.srv.Handle("contacts.pull", func(*deviceapitest.Call) (any, error) {
		pulls++
		changes := []any{
			map[string]any{"localId": 1, "localVersion": 1, "contact": map[string]any{"name": map[string]any{"display": big}, "note": big, "groups": []any{big, 7, "ok"}}},
			map[string]any{"localId": "not valid!", "localVersion": 1, "contact": map[string]any{}},
			map[string]any{"localId": 2, "localVersion": 1, "contact": "nope"},
			map[string]any{"localId": 3, "localVersion": 1, "id": "ct_none", "version": "x", "contact": map[string]any{"name": map[string]any{"display": "forged"}}},
		}
		return map[string]any{"changes": changes, "more": true}, nil
	})
	d.srv.Handle("contacts.list", func(*deviceapitest.Call) (any, error) {
		return map[string]any{"contacts": []any{map[string]any{"localId": 9, "id": "ct_ghost", "version": "1"}}, "total": 1 << 30}, nil
	})
	if _, err := e.SyncNow(ctx); err != nil {
		t.Fatal(err)
	}
	if pulls > maxRounds+1 {
		t.Fatalf("endless more: %d pulls", pulls)
	}
	if n := svc.Count(ctx); n > 1 {
		t.Fatalf("%d contacts from garbage", n)
	}
	st, _ := svc.SyncStatus(ctx)
	if st.Error != "protocol" && st.Error != "" {
		t.Fatalf("error %q", st.Error)
	}
	d.srv.Handle("contacts.pull", func(*deviceapitest.Call) (any, error) {
		return map[string]any{"changes": []any{map[string]any{"localId": 4, "localVersion": 1, "contact": map[string]any{"name": map[string]any{"display": big}, "groups": []any{big, "ok"}}}}, "more": false}, nil
	})
	if _, err := e.SyncNow(ctx); err != nil {
		t.Fatal(err)
	}
	l, _ := svc.List(ctx, "", false, "", 50)
	for _, it := range l.Items {
		if strings.ContainsRune(it.Name+it.Note, '\u202e') || len([]rune(it.Name)) > 1000 || slices.ContainsFunc(it.Labels, func(s string) bool { return len([]rune(s)) > 60 }) {
			t.Fatalf("hostile text stored: %q", it.Name[:min(len(it.Name), 40)])
		}
	}
	calls := d.srv.Calls()
	if count(calls, "contacts.push") == 0 {
		t.Fatal("ghost and forged ids were not deleted on the device")
	}
}

func TestHostileIDsDoNotGrowSyncState(t *testing.T) {
	e, svc, fl, _ := setup(t)
	ctx := t.Context()
	d := fl.set(t, FeatureContacts)
	n := 0
	d.srv.Handle("contacts.pull", func(*deviceapitest.Call) (any, error) {
		changes := make([]any, 0, Batch)
		for range Batch {
			n++
			changes = append(changes, map[string]any{"localId": n, "localVersion": 1, "id": fmt.Sprintf("ct_rand%d", n), "version": "1", "contact": map[string]any{"name": map[string]any{"display": "x"}}})
		}
		return map[string]any{"changes": changes, "more": true}, nil
	})
	d.srv.Handle("contacts.push", func(*deviceapitest.Call) (any, error) {
		return map[string]any{"upserted": 0, "deleted": 0, "items": []any{}}, nil
	})
	for range 2 {
		if _, err := e.SyncNow(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if _, gone, _ := svc.Outgoing(ctx, 1<<20); len(gone) != 0 {
		t.Fatalf("a device grew sync state by %d rows", len(gone))
	}
	if count(d.srv.Calls(), "contacts.push") == 0 {
		t.Fatal("unknown ids were not deleted on the device")
	}
}

func TestWipedDeviceGetsTheBookBack(t *testing.T) {
	e, svc, fl, _ := setup(t)
	ctx := t.Context()
	d := fl.set(t, FeatureContacts)
	for _, n := range []string{"Ann", "Bob", "Cid"} {
		_, _ = svc.Create(ctx, contacts.ContactInput{Name: n})
	}
	if _, err := e.SyncNow(ctx); err != nil || len(d.srv.DeviceContacts()) != 3 {
		t.Fatal(len(d.srv.DeviceContacts()), err)
	}
	if err := d.cl.Call(ctx, "contacts.reset", nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := e.SyncNow(ctx); err != nil {
		t.Fatal(err)
	}
	if got := d.srv.DeviceContacts(); len(got) != 3 {
		t.Fatalf("wiped device has %d contacts", len(got))
	}
	if svc.Count(ctx) != 3 {
		t.Fatal("wipe changed the book")
	}
}

func TestTooLargeShrinksTheBatch(t *testing.T) {
	e, _, _, _ := setup(t)
	e.shrink(deviceapi.ErrTooLarge)
	if e.limit() != Batch/10 {
		t.Fatal(e.limit())
	}
	for range 5 {
		e.shrink(deviceapi.ErrTooLarge)
	}
	e.shrink(errors.New("other"))
	if e.limit() != 1 {
		t.Fatal(e.limit())
	}
}

func TestEventsTriggerSync(t *testing.T) {
	e, svc, fl, _ := setup(t)
	ctx, cancel := context.WithCancel(t.Context())
	d := fl.set(t, FeatureContacts)
	done := make(chan struct{})
	go func() {
		defer close(done)
		e.Run(ctx)
	}()
	defer func() {
		cancel()
		<-done
	}()
	deadline := time.After(10 * time.Second)
	for d.srv.Calls() == nil || count(d.srv.Calls(), "contacts.pull") == 0 {
		select {
		case <-deadline:
			t.Fatal("no first sync")
		case <-time.After(5 * time.Millisecond):
		}
	}
	d.srv.DeviceContactAdd(deviceapi.Contact{Name: deviceapi.ContactName{Display: "From an app"}})
	for svc.Count(t.Context()) != 1 {
		select {
		case <-deadline:
			t.Fatal("event did not trigger a sync")
		case <-time.After(5 * time.Millisecond):
		}
	}
}

func TestAppsVisibility(t *testing.T) {
	_, svc, fl, _ := setup(t)
	ctx := t.Context()
	d := fl.set(t, FeatureContacts, FeatureVisibility)
	d.srv.Update(func(s *deviceapitest.State) {
		s.Apps = append(s.Apps, deviceapi.App{Package: "com.example.chat", Label: "\u202eChat"}, deviceapi.App{Package: "com.example.chat", Label: "dup"})
		s.Visibility = map[string]deviceapi.ContactsVisibility{"com.example.gone": {Package: "com.example.gone", Mode: "none"}}
	})
	apps, err := svc.Apps(ctx)
	if err != nil || !apps.Supported || !apps.Ready || len(apps.Apps) != 3 {
		t.Fatalf("%+v %v", apps, err)
	}
	if apps.Apps[0].Label != "Chat" || apps.Apps[0].Mode != "all" || apps.Apps[2].Package != "com.example.notes" {
		t.Fatalf("%+v", apps.Apps)
	}
	out, err := svc.SetVisibility(ctx, contacts.KindOwner, "", "com.example.chat", contacts.ContactVisibilityInput{Mode: "some", Groups: []string{"Family"}, Contacts: []string{"ct_a"}})
	if err != nil || out.Mode != "some" || out.Groups[0] != "Family" {
		t.Fatalf("%+v %v", out, err)
	}
	if v := d.srv.State().Visibility["com.example.chat"]; v.Mode != "some" || v.Contacts[0] != "ct_a" {
		t.Fatalf("%+v", v)
	}
	for _, bad := range []struct {
		pkg  string
		in   contacts.ContactVisibilityInput
		want error
	}{
		{"not a package", contacts.ContactVisibilityInput{Mode: "all"}, contacts.ErrInvalid},
		{"com.example.chat", contacts.ContactVisibilityInput{Mode: "some", Groups: []string{""}}, contacts.ErrInvalid},
		{"com.example.chat", contacts.ContactVisibilityInput{Mode: "few"}, contacts.ErrInvalid},
	} {
		if _, err := svc.SetVisibility(ctx, contacts.KindOwner, "", bad.pkg, bad.in); !errors.Is(err, bad.want) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
	log, _ := svc.AuditLog(ctx, 0, 10)
	b, _ := json.Marshal(log)
	if len(log.Items) != 1 || log.Items[0].Action != "visibility.some" || log.Items[0].Target != "com.example.chat" || log.Items[0].Count != 2 || strings.Contains(string(b), "Family") {
		t.Fatalf("%s", b)
	}
}

func TestConvertRoundTrip(t *testing.T) {
	in := contacts.ContactItem{
		ID: "ct_1", Version: 4, Name: "Ann", Given: "Ann", Org: "Example", Note: "n",
		Phones: []contacts.ContactValue{{Label: "work_mobile", Value: "1"}, {Value: "2"}}, Emails: []contacts.ContactValue{{Label: "mobile", Value: "a@example.com"}},
		Addresses: []contacts.ContactValue{{Label: "cabin", Value: "x"}}, Labels: []string{"A", strings.Repeat("é", 200)},
	}
	c := ToDevice(in, true)
	if c.Version != "4" || c.Phones[1].Type != "other" || c.Emails[0].Type != "mobile" || c.Addresses[0].Type != "custom" || len(c.Groups) != 1 {
		t.Fatalf("%+v", c)
	}
	back := FromDevice(c)
	if back.Phones[0].Label != "work_mobile" || back.Addresses[0].Label != "cabin" || back.Name != "Ann" {
		t.Fatalf("%+v", back)
	}
	if n := FromDevice(deviceapi.Contact{Emails: []deviceapi.ContactEmail{{Address: "only@example.com"}}}); n.Name != "only@example.com" {
		t.Fatalf("%+v", n)
	}
}

func TestFavoritesTravelAsAGroup(t *testing.T) {
	fav := ToDevice(contacts.ContactItem{ID: "ct_7", Name: "Bo", Favorite: true, Labels: []string{"Family"}}, true)
	if fav.ID != "ct_7" || !slices.Equal(fav.Groups, []string{"Family", contacts.FavoritesGroup}) {
		t.Fatalf("favourite %+v", fav)
	}
	if plain := ToDevice(contacts.ContactItem{ID: "ct_8", Name: "Cy", Labels: []string{contacts.FavoritesGroup}}, true); slices.Contains(plain.Groups, contacts.FavoritesGroup) {
		t.Fatalf("non-favourite carries the group %+v", plain.Groups)
	}
	if old := ToDevice(contacts.ContactItem{ID: "ct_9", Name: "Di", Favorite: true}, false); old.Groups != nil {
		t.Fatalf("device without groups got %+v", old.Groups)
	}
	in := FromDevice(deviceapi.Contact{Name: deviceapi.ContactName{Display: "Ed"}, Groups: []string{contacts.FavoritesGroup, "Work"}})
	if !in.Favorite || !slices.Equal(in.Labels, []string{"Work"}) {
		t.Fatalf("pulled %+v", in)
	}
}
