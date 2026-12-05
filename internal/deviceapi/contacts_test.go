package deviceapi_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
)

func TestContactsAgainstFake(t *testing.T) {
	srv := deviceapitest.New(deviceapitest.Default())
	c, err := deviceapi.New(t.Context(), srv.Pipe(), deviceapi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx := t.Context()
	pushed, err := c.ContactsPush(ctx, []deviceapi.Contact{{ID: "ct_a", Version: "1", Name: deviceapi.ContactName{Display: "Ann Example"}, Groups: []string{"Family"}}})
	if err != nil || pushed.Upserted != 1 || len(pushed.Items) != 1 || pushed.Items[0].LocalID == "" {
		t.Fatal(pushed, err)
	}
	r := srv.DeviceContactAdd(deviceapi.Contact{Name: deviceapi.ContactName{Display: "Bob Example"}}, "com.example.chat")
	pull, err := c.ContactsPull(ctx, 500)
	if err != nil || len(pull.Changes) != 1 || pull.Changes[0].LocalID != r || pull.Changes[0].ID != "" || pull.Changes[0].CreatedBy[0] != "com.example.chat" {
		t.Fatalf("%+v %v", pull, err)
	}
	ch := pull.Changes[0]
	srv.DeviceContactEdit(r, func(x *deviceapi.Contact) { x.Note = "again" })
	ack, err := c.ContactsAck(ctx, []deviceapi.ContactAck{{LocalID: ch.LocalID, LocalVersion: ch.LocalVersion, ID: "ct_b", Version: "1"}})
	if err != nil || ack.Acked != 0 || len(ack.Stale) != 1 {
		t.Fatalf("stale ack %+v %v", ack, err)
	}
	pull, _ = c.ContactsPull(ctx, 500)
	ch = pull.Changes[0]
	if ack, err = c.ContactsAck(ctx, []deviceapi.ContactAck{{LocalID: ch.LocalID, LocalVersion: ch.LocalVersion, ID: "ct_b", Version: "1"}}); err != nil || ack.Acked != 1 {
		t.Fatal(ack, err)
	}
	list, err := c.ContactsList(ctx, 0, 500)
	if err != nil || list.Total != 2 || list.Contacts[1].ID != "ct_b" {
		t.Fatalf("%+v %v", list, err)
	}
	if _, err := c.ContactsPush(ctx, []deviceapi.Contact{{ID: "ct_a", Deleted: true}}); err != nil {
		t.Fatal(err)
	}
	if n, err := c.ContactsReset(ctx); err != nil || n != 1 {
		t.Fatal(n, err)
	}
}

func TestContactsRefuseBadRequests(t *testing.T) {
	srv := deviceapitest.New(deviceapitest.Default())
	c, err := deviceapi.New(t.Context(), srv.Pipe(), deviceapi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx := t.Context()
	many := make([]deviceapi.Contact, 501)
	for i := range many {
		many[i] = deviceapi.Contact{ID: "x"}
	}
	groups := make([]string, 51)
	for i := range groups {
		groups[i] = "g"
	}
	for name, call := range map[string]func() error{
		"empty push":   func() error { _, e := c.ContactsPush(ctx, nil); return e },
		"501 contacts": func() error { _, e := c.ContactsPush(ctx, many); return e },
		"no id":        func() error { _, e := c.ContactsPush(ctx, []deviceapi.Contact{{}}); return e },
		"long id": func() error {
			_, e := c.ContactsPush(ctx, []deviceapi.Contact{{ID: strings.Repeat("a", 257)}})
			return e
		},
		"giant note": func() error {
			_, e := c.ContactsPush(ctx, []deviceapi.Contact{{ID: "a", Note: strings.Repeat("a", 16<<10+1)}})
			return e
		},
		"51 groups": func() error { _, e := c.ContactsPush(ctx, []deviceapi.Contact{{ID: "a", Groups: groups}}); return e },
		"bad utf8":  func() error { _, e := c.ContactsPush(ctx, []deviceapi.Contact{{ID: "a", Note: "\xff"}}); return e },
		"pull 0":    func() error { _, e := c.ContactsPull(ctx, 0); return e },
		"pull 501":  func() error { _, e := c.ContactsPull(ctx, 501); return e },
		"ack bad ref": func() error {
			_, e := c.ContactsAck(ctx, []deviceapi.ContactAck{{LocalID: "x y", LocalVersion: "1"}})
			return e
		},
		"ack bare ref": func() error {
			_, e := c.ContactsAck(ctx, []deviceapi.ContactAck{{LocalID: "abc", LocalVersion: "1"}})
			return e
		},
		"ack none":       func() error { _, e := c.ContactsAck(ctx, nil); return e },
		"list negative":  func() error { _, e := c.ContactsList(ctx, -1, 10); return e },
		"list too large": func() error { _, e := c.ContactsList(ctx, 0, 501); return e },
	} {
		if err := call(); !errors.Is(err, deviceapi.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestRefRoundTrip(t *testing.T) {
	for in, want := range map[string]string{`7`: `7`, `"a-1"`: `"a-1"`, `"12"`: `"12"`} {
		var r deviceapi.Ref
		if err := json.Unmarshal([]byte(in), &r); err != nil {
			t.Fatal(err)
		}
		out, err := json.Marshal(r)
		if err != nil || string(out) != want {
			t.Errorf("%s: %s %v", in, out, err)
		}
	}
	for _, in := range []string{`-1`, `1.5`, `""`, `"a b"`, `null`, `{}`, `"` + strings.Repeat("a", 63) + `"`, `99999999999999999999`} {
		var r deviceapi.Ref
		_ = json.Unmarshal([]byte(in), &r)
		if deviceapi.ValidRef(r) {
			t.Errorf("%s accepted as %q", in, r)
		}
	}
}

func TestDecodeContactsPullHostile(t *testing.T) {
	big := strings.Repeat("\u202e", 10000)
	phones := make([]map[string]string, 80)
	for i := range phones {
		phones[i] = map[string]string{"number": "1"}
	}
	changes := []map[string]any{
		{"localId": 1, "localVersion": 1, "contact": map[string]any{"note": big, "phones": phones, "groups": []any{"", strings.Repeat("g", 300), "ok"}}},
		{"localId": 1, "localVersion": 2, "contact": map[string]any{}},
		{"localId": "bad id", "localVersion": 1, "contact": map[string]any{}},
		{"localId": 2, "localVersion": 1},
		{"localId": 3, "localVersion": 1, "deleted": true, "id": strings.Repeat("x", 300), "createdBy": []string{"com.example.a", "not a package!"}},
	}
	raw, _ := json.Marshal(map[string]any{"changes": changes, "more": true})
	out, err := deviceapi.DecodeContactsPull(raw, 500)
	if err != nil || len(out.Changes) != 2 || out.Skipped != 3 || !out.More {
		t.Fatalf("%+v %v", out, err)
	}
	c := out.Changes[0].Contact
	if len(c.Note) > deviceapi.MaxContactString || len(c.Phones) != deviceapi.MaxContactList || len(c.Groups) != 1 {
		t.Fatalf("caps %d %d %v", len(c.Note), len(c.Phones), c.Groups)
	}
	if d := out.Changes[1]; d.ID != "" || len(d.CreatedBy) != 1 || d.Contact != nil {
		t.Fatalf("%+v", d)
	}
	for _, junk := range []string{`[]`, `{"changes":7}`, `nul`} {
		if _, err := deviceapi.DecodeContactsPull([]byte(junk), 10); !errors.Is(err, deviceapi.ErrProtocol) {
			t.Errorf("%s: %v", junk, err)
		}
	}
}

func checkContact(t *testing.T, c *deviceapi.Contact) {
	if c == nil {
		return
	}
	for _, s := range []string{c.ID, c.Note, c.Name.Display, c.Organization.Company} {
		if len(s) > deviceapi.MaxContactString || !utf8.ValidString(s) {
			t.Fatal("string cap")
		}
	}
	if len(c.Phones) > deviceapi.MaxContactList || len(c.Emails) > deviceapi.MaxContactList || len(c.Addresses) > deviceapi.MaxContactList || len(c.Groups) > deviceapi.MaxContactList {
		t.Fatal("list cap")
	}
}

func FuzzDecodeContactsPull(f *testing.F) {
	f.Add([]byte(`{"changes":[{"localId":1,"localVersion":2,"contact":{"name":{"display":"A"},"phones":[{"number":"1"}]}}],"more":false}`))
	f.Add([]byte(`{"changes":[{"localId":"x","localVersion":"y","deleted":true,"id":"ct_1"}]}`))
	f.Fuzz(func(t *testing.T, raw []byte) {
		out, err := deviceapi.DecodeContactsPull(raw, 50)
		if err != nil {
			return
		}
		if len(out.Changes) > 50 {
			t.Fatal("limit")
		}
		for _, ch := range out.Changes {
			if !deviceapi.ValidRef(ch.LocalID) || !deviceapi.ValidRef(ch.LocalVersion) || (ch.ID != "" && !deviceapi.ValidContactID(ch.ID)) {
				t.Fatal("refs")
			}
			checkContact(t, ch.Contact)
		}
	})
}

func FuzzDecodeContactsList(f *testing.F) {
	f.Add([]byte(`{"contacts":[{"localId":1,"id":"ct_1","version":"3","contact":{"name":{"display":"A"}}}],"total":1}`))
	f.Fuzz(func(t *testing.T, raw []byte) {
		out, err := deviceapi.DecodeContactsList(raw, 20)
		if err != nil {
			return
		}
		if len(out.Contacts) > 20 || out.Total < 0 {
			t.Fatal("caps")
		}
		for _, c := range out.Contacts {
			if !deviceapi.ValidRef(c.LocalID) {
				t.Fatal("ref")
			}
			checkContact(t, c.Contact)
		}
	})
}

func FuzzDecodeContactsPush(f *testing.F) {
	f.Add([]byte(`{"upserted":1,"deleted":1,"items":[{"id":"a","localId":3},{"id":"b","deleted":true}]}`))
	f.Fuzz(func(t *testing.T, raw []byte) {
		out, err := deviceapi.DecodeContactsPush(raw)
		if err != nil {
			return
		}
		for _, it := range out.Items {
			if !deviceapi.ValidContactID(it.ID) || (!it.Deleted && !deviceapi.ValidRef(it.LocalID)) {
				t.Fatal("item")
			}
		}
	})
}

func FuzzDecodeContactsAck(f *testing.F) {
	f.Add([]byte(`{"acked":1,"stale":[4,"x"]}`))
	f.Fuzz(func(t *testing.T, raw []byte) {
		out, err := deviceapi.DecodeContactsAck(raw, 3)
		if err != nil {
			return
		}
		if out.Acked > 3 || len(out.Stale) > 3 {
			t.Fatal("caps")
		}
	})
}
