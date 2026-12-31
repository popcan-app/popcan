package contacts

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/vcard"
)

func TestAChangeBasedOnAnOldContactIsRefused(t *testing.T) {
	e := apitest.New(t)
	s := New(e.Store, time.Now)
	Register(e.API, s)
	e.Start()
	e.Owner()
	old, err := s.Create(t.Context(), ContactInput{Name: "Mara Example"})
	if err != nil {
		t.Fatal(err)
	}
	put := func(name, etag string) int {
		body, _ := json.Marshal(map[string]string{"name": name, "etag": etag})
		code, _ := e.Do(http.MethodPut, "/api/v1/contacts/"+old.ID, string(body))
		return code
	}
	if a, b := put("Mara One", old.ETag), put("Mara Two", old.ETag); a != http.StatusOK || b != http.StatusConflict {
		t.Error(a, b)
	}
	if got, err := s.Get(t.Context(), old.ID); err != nil || got.Name != "Mara One" {
		t.Errorf("%+v %v", got, err)
	}
}

func TestACardThatOnlyJustFitsDoesNotBreakTheExport(t *testing.T) {
	t.Parallel()
	s := svc(t)
	const head, end = "BEGIN:VCARD\r\nVERSION:3.0\r\nFN:Big\r\nX-A:", "\r\nEND:VCARD\r\n"
	big := head + strings.Repeat("x", vcard.MaxObject-len(head)-len(end)) + end
	r, err := s.Import(t.Context(), []byte(big+"BEGIN:VCARD\r\nVERSION:3.0\r\nFN:Small\r\nEND:VCARD\r\n"))
	if err != nil || r.Added != 1 || r.Skipped != 1 {
		t.Fatalf("%+v %v", r, err)
	}
	if out, err := s.Export(t.Context()); err != nil || !strings.Contains(string(out), "FN:Small") {
		t.Error(len(out), err)
	}
}

func TestAFullAddressBookDoesNotStopThePhone(t *testing.T) {
	s, _, _ := timed(t)
	c, err := s.Create(t.Context(), ContactInput{Name: "Mara"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RecordPushed(t.Context(), []Pushed{{ID: c.ID, LocalID: "3", Version: 1}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.st.DB.ExecContext(t.Context(), "UPDATE contact_objects SET raw = CAST(replace(raw, 'END:VCARD', 'X-A:' || replace(hex(zeroblob(524200)), '0', 'x') || char(13, 10) || 'END:VCARD') AS BLOB)"); err != nil {
		t.Fatal(err)
	}
	acks, _, err := s.ApplyPulled(t.Context(), []DeviceChange{
		{LocalID: "3", LocalVersion: "2", ID: c.ID, Version: "1", Contact: ContactInput{Name: "Mara", Note: strings.Repeat("n", 3000)}},
		{LocalID: "4", LocalVersion: "1", Contact: ContactInput{Name: "Next"}},
	})
	if err != nil || len(acks) != 1 || acks[0].LocalID != "4" {
		t.Errorf("%+v %v", acks, err)
	}
}
