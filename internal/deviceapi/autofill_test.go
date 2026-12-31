package deviceapi_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
)

func TestAutofillMethods(t *testing.T) {
	srv := deviceapitest.New(deviceapitest.Default())
	var offered deviceapi.AutofillOffer
	var answered deviceapi.AutofillResponse
	srv.Handle("autofill.offer", func(c *deviceapitest.Call) (any, error) {
		_ = json.Unmarshal(c.Params, &offered)
		return map[string]any{}, nil
	})
	srv.Handle("autofill.respond", func(c *deviceapitest.Call) (any, error) {
		_ = json.Unmarshal(c.Params, &answered)
		return map[string]bool{"answered": true}, nil
	})
	c, err := deviceapi.New(t.Context(), srv.Pipe(), deviceapi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	if err := c.AutofillOffer(t.Context(), deviceapi.AutofillOffer{RequestID: "r1", Entries: []deviceapi.AutofillEntry{{ID: "e1", Label: "Example", Username: "ada"}}}); err != nil {
		t.Fatal(err)
	}
	if offered.RequestID != "r1" || len(offered.Entries) != 1 || offered.Entries[0].ID != "e1" {
		t.Fatalf("offered %+v", offered)
	}
	ok, err := c.AutofillRespond(t.Context(), deviceapi.AutofillResponse{RequestID: "r1", Username: "ada", Password: "pw"})
	if err != nil || !ok {
		t.Fatalf("respond ok=%v err=%v", ok, err)
	}
	if answered.Password != "pw" || answered.Username != "ada" {
		t.Fatalf("answered %+v", answered)
	}
}

func TestAutofillOfferNilIsEmptyArray(t *testing.T) {
	srv := deviceapitest.New(deviceapitest.Default())
	var raw json.RawMessage
	srv.Handle("autofill.offer", func(c *deviceapitest.Call) (any, error) {
		raw = c.Params
		return map[string]any{}, nil
	})
	c, err := deviceapi.New(t.Context(), srv.Pipe(), deviceapi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.AutofillOffer(t.Context(), deviceapi.AutofillOffer{RequestID: "r1"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"entries":[]`) {
		t.Fatalf("want empty array, got %s", raw)
	}
}

func TestDecodeAutofillQuery(t *testing.T) {
	good := `{"requestId":"r1","package":"com.example","signers":["AAA","BBB"],"user":10,"webDomain":"https://example.com","fields":[{"hint":"username","type":"text","value":"typed"}]}`
	q, err := deviceapi.DecodeAutofillQuery([]byte(good))
	if err != nil || q.RequestID != "r1" || q.Package != "com.example" || q.WebDomain != "https://example.com" {
		t.Fatalf("q=%+v err=%v", q, err)
	}
	if len(q.Signers) != 2 || q.Signers[0] != "AAA" || q.User != 10 || len(q.Fields) != 1 {
		t.Fatalf("q=%+v", q)
	}
	for _, bad := range []string{``, `{}`, `{"package":"x"}`, `[1,2]`, `not json`} {
		if _, err := deviceapi.DecodeAutofillQuery([]byte(bad)); err == nil {
			t.Fatalf("want error for %q", bad)
		}
	}
	big := `{"requestId":"r","webDomain":"` + strings.Repeat("a", 128<<10) + `"}`
	if _, err := deviceapi.DecodeAutofillQuery([]byte(big)); err == nil {
		t.Fatal("want oversize error")
	}
}

func TestDecodeAutofillQueryCaps(t *testing.T) {
	var signers []string
	for range 40 {
		signers = append(signers, "s")
	}
	var fields []map[string]string
	for range 200 {
		fields = append(fields, map[string]string{"hint": "h"})
	}
	b, _ := json.Marshal(map[string]any{"requestId": "r1", "package": strings.Repeat("p", 500), "signers": signers, "fields": fields, "user": -5})
	q, err := deviceapi.DecodeAutofillQuery(b)
	if err != nil {
		t.Fatal(err)
	}
	if len(q.Signers) > 16 || len(q.Fields) > 64 || len(q.Package) > 255 || q.User != 0 {
		t.Fatalf("caps not applied: %+v", q)
	}
}

func TestDecodeAutofillGet(t *testing.T) {
	g, err := deviceapi.DecodeAutofillGet([]byte(`{"requestId":"r1","entryId":"stash_1"}`))
	if err != nil || g.RequestID != "r1" || g.EntryID != "stash_1" {
		t.Fatalf("g=%+v err=%v", g, err)
	}
	for _, bad := range []string{`{}`, `{"requestId":"r1"}`, `{"entryId":"e"}`, `not json`} {
		if _, err := deviceapi.DecodeAutofillGet([]byte(bad)); err == nil {
			t.Fatalf("want error for %q", bad)
		}
	}
}

func FuzzDecodeAutofillQuery(f *testing.F) {
	f.Add([]byte(`{"requestId":"r1","package":"com.example","signers":["a"],"webDomain":"https://example.com","fields":[{"hint":"username"}]}`))
	f.Add([]byte(`{}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		q, err := deviceapi.DecodeAutofillQuery(data)
		if err != nil {
			return
		}
		if len(q.Signers) > 16 || len(q.Fields) > 64 || len(q.Package) > 255 || len(q.WebDomain) > 2048 || q.User < 0 {
			t.Fatal("caps exceeded")
		}
	})
}

func FuzzDecodeAutofillGet(f *testing.F) {
	f.Add([]byte(`{"requestId":"r1","entryId":"e1"}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		g, err := deviceapi.DecodeAutofillGet(data)
		if err != nil {
			return
		}
		if len(g.EntryID) > 64 {
			t.Fatal("entryId cap")
		}
	})
}

func TestDecodeAutofillDone(t *testing.T) {
	for in, want := range map[string]deviceapi.AutofillDone{
		`{"requestId":"r","entryId":"e","filled":true,"reason":"failed"}`:    {RequestID: "r", EntryID: "e", Filled: true},
		`{"requestId":"r","entryId":"e","filled":false,"reason":"no_value"}`: {RequestID: "r", EntryID: "e", Reason: deviceapi.AutofillNoValue},
		`{"requestId":"r","entryId":"e","filled":false,"reason":"gone"}`:     {RequestID: "r", EntryID: "e", Reason: deviceapi.AutofillGone},
		`{"requestId":"r","entryId":"e","reason":"<b>words</b>"}`:            {RequestID: "r", EntryID: "e", Reason: deviceapi.AutofillFailed},
	} {
		if got, err := deviceapi.DecodeAutofillDone([]byte(in)); err != nil || got != want {
			t.Errorf("%s: %+v %v", in, got, err)
		}
	}
	for _, bad := range []string{``, `{}`, `{"requestId":"r","filled":true}`, `{"entryId":"e","filled":true}`, `{"requestId":"r","entryId":"` + strings.Repeat("e", 5000) + `"}`} {
		if _, err := deviceapi.DecodeAutofillDone([]byte(bad)); err == nil {
			t.Errorf("%.40s was read", bad)
		}
	}
}

func TestAutofillSaveIsOnlyForAPhoneThatKnowsIt(t *testing.T) {
	for name, features := range map[string][]string{"older": {"autofill"}, "newer": {"autofill", "autofillSave"}} {
		t.Run(name, func(t *testing.T) {
			srv := deviceapitest.New(deviceapitest.State{Features: features})
			var raw string
			srv.Handle("autofill.offer", func(c *deviceapitest.Call) (any, error) {
				raw = string(c.Params)
				return map[string]any{}, nil
			})
			c, err := deviceapi.New(t.Context(), srv.Pipe(), deviceapi.Options{})
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			if err := c.AutofillOffer(t.Context(), deviceapi.AutofillOffer{RequestID: "r1", Save: true}); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(raw, "save") != (name == "newer") {
				t.Fatal(raw)
			}
		})
	}
}

func TestAutofillTake(t *testing.T) {
	srv := deviceapitest.New(deviceapitest.Default())
	var give deviceapi.AutofillTyped
	srv.Handle("autofill.take", func(*deviceapitest.Call) (any, error) { return give, nil })
	c, err := deviceapi.New(t.Context(), srv.Pipe(), deviceapi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	for name, x := range map[string]struct {
		give deviceapi.AutofillTyped
		ok   bool
	}{
		"a login":           {deviceapi.AutofillTyped{Username: "ada", Password: "pw"}, true},
		"no name":           {deviceapi.AutofillTyped{Password: "pw"}, true},
		"no password":       {deviceapi.AutofillTyped{Username: "ada"}, false},
		"too long to keep":  {deviceapi.AutofillTyped{Password: strings.Repeat("x", 9<<10)}, false},
		"a name too long":   {deviceapi.AutofillTyped{Username: strings.Repeat("x", 2000), Password: "pw"}, false},
		"a NUL in the name": {deviceapi.AutofillTyped{Username: "a\x00", Password: "pw"}, false},
	} {
		give = x.give
		got, err := c.AutofillTake(t.Context(), "r1")
		if (err == nil) != x.ok || x.ok && got != x.give {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func FuzzDecodeAutofillSave(f *testing.F) {
	f.Add([]byte(`{"requestId":"s1","package":"com.example","signers":["C1"],"user":10,"webDomain":"https://example.com"}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		s, err := deviceapi.DecodeAutofillSave(b)
		if err == nil && (s.RequestID == "" || len(s.Package) > 255 || s.User < 0) {
			t.Fatalf("%+v", s)
		}
	})
}
