package contacts

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

type settingsMap map[string]string

func (m settingsMap) get(_ context.Context, k string) string { return m[k] }

func timed(t *testing.T) (*Service, *clock, settingsMap) {
	s := svc(t)
	c := &clock{t: time.Unix(1_800_000_000, 0)}
	s.now = c.now
	m := settingsMap{}
	s.SetSettings(m.get)
	return s, c, m
}

func TestApplyPulledAddsAndRecoversStaleAcks(t *testing.T) {
	s, _, _ := timed(t)
	ctx := context.Background()
	ch := DeviceChange{LocalID: "7", LocalVersion: "1", Contact: ContactInput{Name: "Ann Example", Labels: []string{"Family"}}, HasGroups: true}
	acks, res, err := s.ApplyPulled(ctx, "d1", []DeviceChange{ch})
	if err != nil || res.Added != 1 || len(acks) != 1 || acks[0].ID == "" || acks[0].Version != "1" || acks[0].LocalVersion != "1" {
		t.Fatalf("%+v %+v %v", acks, res, err)
	}
	id := acks[0].ID
	ch.LocalVersion, ch.Contact.Name = "2", "Ann B. Example"
	acks, res, _ = s.ApplyPulled(ctx, "d1", []DeviceChange{ch})
	if res.Added != 0 || res.Updated != 1 || acks[0].ID != id || acks[0].Version != "2" {
		t.Fatalf("stale ack re-created the contact: %+v %+v", acks, res)
	}
	if l, _ := s.List(ctx, "", false, "", 10); l.Total != 1 || l.Items[0].Name != "Ann B. Example" || l.Items[0].Labels[0] != "Family" {
		t.Fatalf("%+v", l)
	}
	it, _ := s.Get(ctx, id)
	if len(it.Devices) != 1 || it.Devices[0] != "d1" {
		t.Fatalf("devices %v", it.Devices)
	}
}

func TestApplyPulledConflictRules(t *testing.T) {
	for _, tc := range []struct {
		rule       string
		popcanLate bool
		want       string
	}{
		{RulePopcan, false, "Popcan"},
		{RuleDevice, false, "Device"},
		{RuleNewest, false, "Device"},
		{RuleNewest, true, "Popcan"},
	} {
		t.Run(tc.rule+strconv.FormatBool(tc.popcanLate), func(t *testing.T) {
			s, clk, set := timed(t)
			ctx := context.Background()
			set[SettingConflict] = tc.rule
			c, _ := s.Create(ctx, ContactInput{Name: "Base"})
			if err := s.RecordPushed(ctx, "d1", []Pushed{{ID: c.ID, LocalID: "3", Version: c.Version}}); err != nil {
				t.Fatal(err)
			}
			if !tc.popcanLate {
				clk.t = clk.t.Add(time.Minute)
				_, _ = s.Update(ctx, c.ID, ContactInput{Name: "Popcan"})
				clk.t = clk.t.Add(time.Minute)
				s.MarkDirty(ctx, "d1")
			} else {
				clk.t = clk.t.Add(time.Minute)
				s.MarkDirty(ctx, "d1")
				clk.t = clk.t.Add(time.Minute)
				_, _ = s.Update(ctx, c.ID, ContactInput{Name: "Popcan"})
			}
			acks, res, err := s.ApplyPulled(ctx, "d1", []DeviceChange{{LocalID: "3", LocalVersion: "5", ID: c.ID, Version: "1", Contact: ContactInput{Name: "Device"}}})
			if err != nil || len(acks) != 1 {
				t.Fatal(acks, err)
			}
			got, _ := s.Get(ctx, c.ID)
			if got.Name != tc.want {
				t.Fatalf("%s won, want %s (%+v)", got.Name, tc.want, res)
			}
			if acks[0].Version != strconv.FormatInt(got.Version, 10) {
				t.Fatalf("ack %+v for version %d", acks[0], got.Version)
			}
			items, _, _ := s.Outgoing(ctx, "d1", 10)
			if (tc.want == "Popcan") != (len(items) == 1) {
				t.Fatalf("re-push %d", len(items))
			}
		})
	}
}

func TestApplyPulledWithoutConflictTakesDeviceEdit(t *testing.T) {
	s, _, set := timed(t)
	ctx := context.Background()
	set[SettingConflict] = RulePopcan
	c, _ := s.Create(ctx, ContactInput{Name: "Base", Labels: []string{"Work"}, Birthday: "1990-01-01"})
	_ = s.RecordPushed(ctx, "d1", []Pushed{{ID: c.ID, LocalID: "3", Version: c.Version}})
	_, res, _ := s.ApplyPulled(ctx, "d1", []DeviceChange{{LocalID: "3", LocalVersion: "2", ID: c.ID, Version: "1", Contact: ContactInput{Name: "Edited", Labels: []string{"ignored"}}}})
	got, _ := s.Get(ctx, c.ID)
	if res.Updated != 1 || got.Name != "Edited" || got.Labels[0] != "Work" || got.Birthday != "1990-01-01" {
		t.Fatalf("%+v %+v", res, got)
	}
	if items, _, _ := s.Outgoing(ctx, "d1", 10); len(items) != 0 {
		t.Fatal("edit came from this device and should not go back")
	}
	if items, _, _ := s.Outgoing(ctx, "d2", 10); len(items) != 1 {
		t.Fatal("other devices get the edit")
	}
}

func TestApplyPulledDeletes(t *testing.T) {
	s, _, set := timed(t)
	ctx := context.Background()
	c, _ := s.Create(ctx, ContactInput{Name: "Gone"})
	_ = s.RecordPushed(ctx, "d1", []Pushed{{ID: c.ID, LocalID: "3", Version: 1}})
	_ = s.RecordPushed(ctx, "d2", []Pushed{{ID: c.ID, LocalID: "9", Version: 1}})
	acks, res, _ := s.ApplyPulled(ctx, "d1", []DeviceChange{{LocalID: "3", LocalVersion: "4", ID: c.ID, Version: "1", Deleted: true}})
	if res.Removed != 1 || acks[0].ID != "" {
		t.Fatalf("%+v %+v", res, acks)
	}
	if _, gone, _ := s.Outgoing(ctx, "d2", 10); len(gone) != 1 || gone[0] != c.ID {
		t.Fatalf("deletion not pushed to d2: %v", gone)
	}
	set[SettingConflict] = RulePopcan
	k, _ := s.Create(ctx, ContactInput{Name: "Kept"})
	_ = s.RecordPushed(ctx, "d1", []Pushed{{ID: k.ID, LocalID: "5", Version: 1}})
	_, _ = s.Update(ctx, k.ID, ContactInput{Name: "Kept 2"})
	_, res, _ = s.ApplyPulled(ctx, "d1", []DeviceChange{{LocalID: "5", LocalVersion: "2", ID: k.ID, Version: "1", Deleted: true}})
	if res.Kept != 1 {
		t.Fatalf("%+v", res)
	}
	if items, _, _ := s.Outgoing(ctx, "d1", 10); len(items) != 1 || items[0].ID != k.ID {
		t.Fatal("kept contact is pushed back")
	}
}

func TestApplyPulledHostile(t *testing.T) {
	s, _, _ := timed(t)
	ctx := context.Background()
	acks, res, err := s.ApplyPulled(ctx, "d1", []DeviceChange{
		{LocalID: "1", LocalVersion: "1", Contact: ContactInput{}},
		{LocalID: "2", LocalVersion: "1", ID: "ct_forged", Version: "99", Contact: ContactInput{Name: "x"}},
		{LocalID: "3", LocalVersion: "1", Contact: ContactInput{Name: "\u202eevil\u202c " + strings.Repeat("a", 5000), Labels: []string{strings.Repeat("l", 500), "", "\u2066x"}}},
		{LocalID: "4", LocalVersion: "1", Deleted: true},
	})
	if err != nil || len(acks) != 4 || res.Added != 1 || res.Kept != 1 || !acks[1].Delete || acks[1].ID != "ct_forged" {
		t.Fatalf("%+v %+v %v", acks, res, err)
	}
	l, _ := s.List(ctx, "", false, "", 10)
	if l.Total != 1 || strings.ContainsRune(l.Items[0].Name, '\u202e') || len([]rune(l.Items[0].Name)) > 1000 || len(l.Items[0].Labels) != 2 {
		t.Fatalf("%+v", l.Items)
	}
	if _, gone, _ := s.Outgoing(ctx, "d1", 10); len(gone) != 0 {
		t.Fatalf("forged id left sync state behind: %v", gone)
	}
}

func TestUnknownDeviceIDsLeaveNoState(t *testing.T) {
	s, _, _ := timed(t)
	ctx := context.Background()
	for round := range 5 {
		changes := make([]DeviceChange, 500)
		for i := range changes {
			changes[i] = DeviceChange{LocalID: strconv.Itoa(round*1000 + i), LocalVersion: "1", ID: "ct_x" + strconv.Itoa(round*1000+i), Version: "1", Contact: ContactInput{Name: "x"}}
		}
		acks, _, err := s.ApplyPulled(ctx, "d1", changes)
		if err != nil || len(acks) != 500 || !acks[499].Delete {
			t.Fatal(len(acks), err)
		}
	}
	if _, gone, _ := s.Outgoing(ctx, "d1", 100000); len(gone) != 0 {
		t.Fatalf("hostile ids grew sync state: %d rows", len(gone))
	}
	if s.Count(ctx) != 0 {
		t.Fatal("hostile ids made contacts")
	}
}

func TestDeviceCannotWidenTokenAccess(t *testing.T) {
	s, _, set := timed(t)
	ctx := context.Background()
	set["contacts.access.token"], set[SettingLabels] = LevelSome, "Family"
	acks, _, err := s.ApplyPulled(ctx, "d1", []DeviceChange{{LocalID: "1", LocalVersion: "1", HasGroups: true, Contact: ContactInput{Name: "New", Favorite: true, Labels: []string{"Family", "Work"}}}})
	if err != nil || len(acks) != 1 {
		t.Fatal(acks, err)
	}
	got, _ := s.Get(ctx, acks[0].ID)
	if got.Favorite || slices.Contains(got.Labels, "Family") || !slices.Contains(got.Labels, "Work") {
		t.Fatalf("new device contact widened access: %+v", got)
	}
	plain, _ := s.Create(ctx, ContactInput{Name: "Plain"})
	_ = s.RecordPushed(ctx, "d1", []Pushed{{ID: plain.ID, LocalID: "2", Version: plain.Version}})
	_, _, _ = s.ApplyPulled(ctx, "d1", []DeviceChange{{LocalID: "2", LocalVersion: "2", ID: plain.ID, Version: "1", HasGroups: true, Contact: ContactInput{Name: "Plain", Favorite: true, Labels: []string{"Family"}}}})
	if got, _ = s.Get(ctx, plain.ID); got.Favorite || len(got.Labels) != 0 {
		t.Fatalf("device edit widened access: %+v", got)
	}
	if l, _ := s.ListIn(ctx, s.ScopeFor(ctx, KindToken), "", false, "", 50); l.Total != 0 {
		t.Fatalf("tokens see %d device contacts", l.Total)
	}
	shared, _ := s.Create(ctx, ContactInput{Name: "Shared", Favorite: true, Labels: []string{"Family"}})
	_ = s.RecordPushed(ctx, "d1", []Pushed{{ID: shared.ID, LocalID: "3", Version: shared.Version}})
	_, _, _ = s.ApplyPulled(ctx, "d1", []DeviceChange{{LocalID: "3", LocalVersion: "2", ID: shared.ID, Version: "1", HasGroups: true, Contact: ContactInput{Name: "Shared 2", Favorite: true, Labels: []string{"Family"}}}})
	if got, _ = s.Get(ctx, shared.ID); !got.Favorite || !slices.Contains(got.Labels, "Family") || got.Name != "Shared 2" {
		t.Fatalf("device edit dropped what the owner set: %+v", got)
	}
	_, _, _ = s.ApplyPulled(ctx, "d1", []DeviceChange{{LocalID: "3", LocalVersion: "3", ID: shared.ID, Version: strconv.FormatInt(got.Version, 10), HasGroups: true, Contact: ContactInput{Name: "Shared 2"}}})
	if got, _ = s.Get(ctx, shared.ID); got.Favorite || len(got.Labels) != 0 {
		t.Fatalf("device could not narrow access: %+v", got)
	}
}

func TestNewestRuleUsesTheLatestDeviceEvent(t *testing.T) {
	prep := func(t *testing.T) (*Service, *clock, ContactItem) {
		s, clk, set := timed(t)
		set[SettingConflict] = RuleNewest
		c, _ := s.Create(context.Background(), ContactInput{Name: "Base"})
		_ = s.RecordPushed(context.Background(), "d1", []Pushed{{ID: c.ID, LocalID: "3", Version: c.Version}})
		return s, clk, c
	}
	pull := func(s *Service, c ContactItem) string {
		_, _, _ = s.ApplyPulled(context.Background(), "d1", []DeviceChange{{LocalID: "3", LocalVersion: "5", ID: c.ID, Version: "1", Contact: ContactInput{Name: "Device"}}})
		got, _ := s.Get(context.Background(), c.ID)
		return got.Name
	}
	ctx := context.Background()
	t.Run("no event seen", func(t *testing.T) {
		s, clk, c := prep(t)
		clk.t = clk.t.Add(time.Minute)
		_, _ = s.Update(ctx, c.ID, ContactInput{Name: "Popcan"})
		clk.t = clk.t.Add(time.Minute)
		if got := pull(s, c); got != "Popcan" {
			t.Fatalf("%s won without a device event", got)
		}
	})
	t.Run("failed sync keeps the latest event", func(t *testing.T) {
		s, clk, c := prep(t)
		clk.t = clk.t.Add(time.Minute)
		s.MarkDirty(ctx, "d1")
		st, _ := s.DeviceState(ctx, "d1")
		s.FinishSync(ctx, "d1", "failed", st.DirtyAt)
		clk.t = clk.t.Add(time.Minute)
		_, _ = s.Update(ctx, c.ID, ContactInput{Name: "Popcan"})
		clk.t = clk.t.Add(time.Minute)
		s.MarkDirty(ctx, "d1")
		if got := pull(s, c); got != "Device" {
			t.Fatalf("%s won over a later device edit", got)
		}
	})
	t.Run("event during a sync survives it", func(t *testing.T) {
		s, clk, c := prep(t)
		clk.t = clk.t.Add(time.Minute)
		s.MarkDirty(ctx, "d1")
		st, _ := s.DeviceState(ctx, "d1")
		clk.t = clk.t.Add(time.Minute)
		_, _ = s.Update(ctx, c.ID, ContactInput{Name: "Popcan"})
		clk.t = clk.t.Add(time.Minute)
		s.MarkDirty(ctx, "d1")
		s.FinishSync(ctx, "d1", "", st.DirtyAt)
		if got := pull(s, c); got != "Device" {
			t.Fatalf("%s won: the event that came during the sync was dropped", got)
		}
	})
}

func TestReconcile(t *testing.T) {
	s, _, _ := timed(t)
	ctx := context.Background()
	a, _ := s.Create(ctx, ContactInput{Name: "A"})
	b, _ := s.Create(ctx, ContactInput{Name: "B"})
	gone, err := s.Reconcile(ctx, "d1", []DeviceEntry{{LocalID: "1", ID: a.ID, Version: "1"}, {LocalID: "2", ID: "ct_unknown"}, {LocalID: "3"}, {LocalID: "4", ID: a.ID}})
	if err != nil || len(gone) != 1 || gone[0] != "ct_unknown" {
		t.Fatal(gone, err)
	}
	items, _, _ := s.Outgoing(ctx, "d1", 10)
	if len(items) != 1 || items[0].ID != b.ID {
		t.Fatalf("%+v", items)
	}
	st, _ := s.DeviceState(ctx, "d1")
	if !st.Listed || !st.Enabled {
		t.Fatalf("%+v", st)
	}
	_ = s.SetDeviceSync(ctx, "d1", false)
	if st, _ = s.DeviceState(ctx, "d1"); st.Enabled || st.Listed {
		t.Fatalf("%+v", st)
	}
}

func TestScopes(t *testing.T) {
	s, _, set := timed(t)
	ctx := context.Background()
	fav, _ := s.Create(ctx, ContactInput{Name: "Fav", Favorite: true})
	fam, _ := s.Create(ctx, ContactInput{Name: "Fam", Labels: []string{"Family"}})
	other, _ := s.Create(ctx, ContactInput{Name: "Other", Labels: []string{"Work"}})
	if sc := s.ScopeFor(ctx, KindAgent); sc.Level != LevelNone {
		t.Fatalf("unset level must be none: %+v", sc)
	}
	set["contacts.access.token"], set[SettingLabels] = LevelSome, "Family, Friends"
	sc := s.ScopeFor(ctx, KindToken)
	l, err := s.ListIn(ctx, sc, "", false, "", 50)
	if err != nil || l.Total != 2 || len(l.Items) != 2 {
		t.Fatalf("%+v %v", l, err)
	}
	if _, err := s.GetIn(ctx, sc, other.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("hidden contact readable", err)
	}
	if _, err := s.GetIn(ctx, sc, fam.ID); err != nil {
		t.Fatal(err)
	}
	if _, n, _ := s.ExportIn(ctx, sc); n != 2 {
		t.Fatalf("export %d", n)
	}
	set["contacts.access.token"] = "everything"
	if _, err := s.ListIn(ctx, s.ScopeFor(ctx, KindToken), "", false, "", 50); !errors.Is(err, ErrForbidden) {
		t.Fatal("unknown level must deny", err)
	}
	if _, err := s.GetIn(ctx, s.ScopeFor(ctx, "stranger"), fav.ID); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
}

func TestDuplicatesAndMerge(t *testing.T) {
	s, _, _ := timed(t)
	ctx := context.Background()
	a, _ := s.Create(ctx, ContactInput{Name: "Sam Rivera", Phones: []ContactValue{{Label: "mobile", Value: "+1 555 0163 000"}}, Emails: []ContactValue{{Value: "sam@example.net"}}, Labels: []string{"Friends"}})
	b, _ := s.Create(ctx, ContactInput{Name: "Sam R.", Phones: []ContactValue{{Value: "(555) 0163-000"}, {Value: "+1 555 0199 111"}}, Emails: []ContactValue{{Value: "SAM@example.net"}}, Note: "met at the club", Favorite: true})
	_, _ = s.Create(ctx, ContactInput{Name: "sam  rivera"})
	_, _ = s.Create(ctx, ContactInput{Name: "Unrelated", Phones: []ContactValue{{Value: "12"}}})
	_, _ = s.Create(ctx, ContactInput{Name: "Unrelated two", Phones: []ContactValue{{Value: "12"}}})
	d, err := s.Duplicates(ctx)
	if err != nil || len(d) != 2 {
		t.Fatalf("%+v %v", d, err)
	}
	m, err := s.Merge(ctx, KindOwner, "", ContactMergeInput{Keep: a.ID, Drop: b.ID})
	if err != nil || len(m.Phones) != 2 || len(m.Emails) != 1 || !m.Favorite || m.Note != "met at the club" || m.Labels[0] != "Friends" {
		t.Fatalf("%+v %v", m, err)
	}
	if _, err := s.Get(ctx, b.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("dropped contact remains")
	}
	if _, err := s.Merge(ctx, KindOwner, "", ContactMergeInput{Keep: a.ID, Drop: a.ID}); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	if log, _ := s.AuditLog(ctx, 0, 10); len(log.Items) != 1 || log.Items[0].Action != "merge" || log.Items[0].Count != 2 {
		t.Fatalf("%+v", log)
	}
}

func FuzzFindDuplicates(f *testing.F) {
	f.Add("Ann", "+1 555 0100", "ann@example.com", "ann", "5550100", "x@example.com")
	f.Fuzz(func(t *testing.T, n1, p1, e1, n2, p2, e2 string) {
		items := []ContactItem{
			{ID: "ct_1", Name: n1, Phones: []ContactValue{{Value: p1}}, Emails: []ContactValue{{Value: e1}}},
			{ID: "ct_2", Name: n2, Phones: []ContactValue{{Value: p2}}, Emails: []ContactValue{{Value: e2}}},
		}
		d := FindDuplicates(items, 10)
		if len(d) > 1 {
			t.Fatalf("one pair at most: %+v", d)
		}
		for _, x := range d {
			if x.ID == x.Other {
				t.Fatal("self pair")
			}
		}
		if again := FindDuplicates(items, 10); len(again) != len(d) {
			t.Fatal("not deterministic")
		}
	})
}

func TestAuditIsCapped(t *testing.T) {
	s, _, _ := timed(t)
	ctx := context.Background()
	for i := range MaxAudit + 20 {
		s.Audit(ctx, KindToken, "tk", "read.get", "ct_"+strconv.Itoa(i), 1)
	}
	var n int
	for before := int64(0); ; {
		p, err := s.AuditLog(ctx, before, 200)
		if err != nil {
			t.Fatal(err)
		}
		n += len(p.Items)
		if p.Next == 0 {
			break
		}
		before = p.Next
	}
	if n != MaxAudit {
		t.Fatalf("audit holds %d", n)
	}
}

type fakeSync struct {
	kicks int
	set   []string
}

func (f *fakeSync) Kick() { f.kicks++ }
func (f *fakeSync) SyncNow(context.Context) (ContactSyncResult, error) {
	return ContactSyncResult{Devices: 1}, nil
}
func (f *fakeSync) PushOne(context.Context, string, string) error { return nil }
func (f *fakeSync) Devices(context.Context) ([]ContactSyncDevice, error) {
	return []ContactSyncDevice{{ID: "d2", Name: "Tablet", Supported: true}, {ID: "d1", Name: "Phone", Supported: true, Connected: true}}, nil
}

func (f *fakeSync) Apps(_ context.Context, device string) (ContactDeviceApps, error) {
	return ContactDeviceApps{Device: device, Supported: true, Ready: true, Apps: []ContactAppAccess{{Package: "com.example.chat", Label: "Chat", Mode: "all", Contacts: []string{}, Groups: []string{}, Installed: true}}}, nil
}

func (f *fakeSync) SetVisibility(_ context.Context, device, pkg string, in ContactVisibilityInput) (ContactAppAccess, error) {
	f.set = append(f.set, device+"/"+pkg+"="+in.Mode)
	return ContactAppAccess{Package: pkg, Mode: in.Mode, Contacts: in.Contacts, Groups: in.Groups}, nil
}

func TestAccessAPI(t *testing.T) {
	e := apitest.New(t)
	s := New(e.Store, time.Now)
	set := settingsMap{}
	s.SetSettings(set.get)
	fs := &fakeSync{}
	s.SetSync(fs)
	Register(e.API, s)
	e.Start()
	e.Owner()
	owner := e.Token
	ctx := context.Background()
	fav, _ := s.Create(ctx, ContactInput{Name: "Fav", Favorite: true})
	hidden, _ := s.Create(ctx, ContactInput{Name: "Hidden"})
	if fs.kicks != 2 {
		t.Fatalf("kicks %d", fs.kicks)
	}
	if c, b := e.Do(http.MethodGet, "/api/v1/contacts-devices", ""); c != 200 || !strings.Contains(b, `"available":true`) || strings.Index(b, "Phone") > strings.Index(b, "Tablet") {
		t.Fatalf("devices %d %s", c, b)
	}
	if c, _ := e.Do(http.MethodPut, "/api/v1/contacts-devices/d2", `{"enabled":false}`); c != 204 && c != 200 {
		t.Fatalf("device off %d", c)
	}
	if c, b := e.Do(http.MethodGet, "/api/v1/contacts-devices", ""); !strings.Contains(b, `"id":"d2","name":"Tablet","kind":"","connected":false,"supported":true,"visibility":false,"enabled":false`) {
		t.Fatalf("%d %s", c, b)
	}
	if c, _ := e.Do(http.MethodPut, "/api/v1/contacts-devices/d1/apps/com.example.chat", `{"mode":"none","groups":["x"]}`); c != 422 {
		t.Fatalf("none with groups %d", c)
	}
	if c, _ := e.Do(http.MethodPut, "/api/v1/contacts-devices/d1/apps/com.example.chat", `{"mode":"some","groups":["Family"]}`); c != 200 {
		t.Fatalf("visibility %d", c)
	}
	_, tok, _ := e.Auth.CreateAPIToken(ctx, "mcp", []string{"contacts.*"})
	e.Token = tok
	set["contacts.access.token"] = LevelNone
	if c, _ := e.Do(http.MethodGet, "/api/v1/contacts", ""); c != 403 {
		t.Fatalf("none level read %d", c)
	}
	set["contacts.access.token"] = LevelSome
	if c, b := e.Do(http.MethodGet, "/api/v1/contacts", ""); c != 200 || !strings.Contains(b, "Fav") || strings.Contains(b, "Hidden") || !strings.Contains(b, `"total":1`) {
		t.Fatalf("some level %d %s", c, b)
	}
	if c, _ := e.Do(http.MethodGet, "/api/v1/contacts/"+hidden.ID, ""); c != 404 {
		t.Fatalf("hidden get %d", c)
	}
	if c, _ := e.Do(http.MethodGet, "/api/v1/contacts/"+fav.ID, ""); c != 200 {
		t.Fatalf("fav get %d", c)
	}
	if c, _ := e.Do(http.MethodGet, "/api/v1/contacts-duplicates", ""); c != 403 {
		t.Fatalf("duplicates need all %d", c)
	}
	body, _ := json.Marshal(ContactMergeInput{Keep: fav.ID, Drop: hidden.ID})
	if c, _ := e.Do(http.MethodPost, "/api/v1/contacts-merge", string(body)); c != 403 {
		t.Fatalf("merge through a hidden contact %d", c)
	}
	vcf, _ := json.Marshal(map[string]string{"vcf": "BEGIN:VCARD\r\nVERSION:3.0\r\nFN:Hidden\r\nNOTE:taken over\r\nEND:VCARD\r\n"})
	if c, _ := e.Do(http.MethodPost, "/api/v1/contacts-import", string(vcf)); c != 403 {
		t.Fatalf("import below level all %d", c)
	}
	set["contacts.access.token"] = LevelNone
	if c, _ := e.Do(http.MethodPost, "/api/v1/contacts-import", string(vcf)); c != 403 {
		t.Fatalf("import at level none %d", c)
	}
	set["contacts.access.token"] = LevelSome
	if c, _ := e.Do(http.MethodPut, "/api/v1/contacts/"+hidden.ID, `{"name":"Taken over"}`); c != 404 {
		t.Fatalf("token changed a hidden contact %d", c)
	}
	if c, _ := e.Do(http.MethodDelete, "/api/v1/contacts/"+hidden.ID, ""); c != 404 {
		t.Fatalf("token deleted a hidden contact %d", c)
	}
	if c, _ := e.Do(http.MethodPost, "/api/v1/contacts/"+hidden.ID+"/push", `{"device":"d1"}`); c != 404 {
		t.Fatalf("token pushed a hidden contact %d", c)
	}
	if got, err := s.Get(ctx, hidden.ID); err != nil || got.Name != "Hidden" {
		t.Fatal("hidden contact changed", got, err)
	}
	if c, _ := e.Do(http.MethodPut, "/api/v1/contacts/"+fav.ID, `{"name":"Fav 2","favorite":true}`); c != 200 {
		t.Fatalf("token could not change a shared contact %d", c)
	}
	for _, p := range []string{"/api/v1/contacts-audit", "/api/v1/contacts-labels", "/api/v1/contacts-devices/d1/apps"} {
		if c, _ := e.Do(http.MethodGet, p, ""); c != 403 {
			t.Fatalf("token reached %s: %d", p, c)
		}
	}
	if c, _ := e.Do(http.MethodPut, "/api/v1/contacts-devices/d1/apps/com.example.chat", `{"mode":"all"}`); c != 403 {
		t.Fatalf("token changed app access %d", c)
	}
	e.Token = owner
	c, b := e.Do(http.MethodGet, "/api/v1/contacts-audit", "")
	if c != 200 || !strings.Contains(b, `"action":"read.get"`) || !strings.Contains(b, `"action":"read.list"`) || !strings.Contains(b, `"action":"visibility.some"`) || strings.Contains(b, "Fav") {
		t.Fatalf("audit %d %s", c, b)
	}
	if strings.Contains(b, `"action":"read.list","target":"","count":0`) {
		t.Fatal("denied read recorded as a read")
	}
	if c, b := e.Do(http.MethodGet, "/api/v1/contacts-duplicates", ""); c != 200 || b != "[]\n" && b != "[]" {
		t.Fatalf("dups %d %q", c, b)
	}
	if len(fs.set) != 1 || fs.set[0] != "d1/com.example.chat=some" {
		t.Fatalf("%v", fs.set)
	}
}
