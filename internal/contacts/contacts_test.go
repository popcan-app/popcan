package contacts

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/vcard"
)

func svc(t *testing.T) *Service {
	st, err := store.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return New(st, func() time.Time { return time.Unix(1_800_000_000, 0) })
}

func TestCRUDAndList(t *testing.T) {
	s := svc(t)
	ctx := context.Background()
	if _, err := s.Create(ctx, ContactInput{}); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	names := []string{"zoe", "Adam", "bea", "Adam"}
	for i, n := range names {
		_, err := s.Create(ctx, ContactInput{Name: n, Phones: []ContactValue{{Label: "Mobile", Value: "+1 (555) 010" + string(rune('0'+i))}}, Favorite: i == 2})
		if err != nil {
			t.Fatal(err)
		}
	}
	p1, err := s.List(ctx, "", false, "", 2)
	if err != nil || len(p1.Items) != 2 || p1.Items[0].Name != "Adam" || p1.Items[1].Name != "Adam" || p1.Next == "" || p1.Total != 4 {
		t.Fatalf("%+v %v", p1, err)
	}
	p2, _ := s.List(ctx, "", false, p1.Next, 2)
	if len(p2.Items) != 2 || p2.Items[0].Name != "bea" || p2.Items[1].Name != "zoe" || p2.Next != "" {
		t.Fatalf("%+v", p2)
	}
	if r, _ := s.List(ctx, "5550102", false, "", 50); len(r.Items) != 1 || r.Items[0].Name != "bea" {
		t.Fatalf("digit search %+v", r.Items)
	}
	if r, _ := s.List(ctx, "", true, "", 50); len(r.Items) != 1 || !r.Items[0].Favorite {
		t.Fatal("favorites")
	}
	if _, err := s.List(ctx, "", false, "!!", 50); !errors.Is(err, ErrInvalid) {
		t.Fatal("bad cursor")
	}
	it := p2.Items[0]
	if it.Phones[0].Label != "mobile" {
		t.Fatalf("label %q", it.Phones[0].Label)
	}
	up, err := s.Update(ctx, it.ID, ContactInput{Given: "Bea", Family: "Example"})
	if err != nil || up.Name != "Bea Example" {
		t.Fatalf("%+v %v", up, err)
	}
	if err := s.Delete(ctx, it.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, it.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

const book = "BEGIN:VCARD\nUID:a\nFN:Ann Example\nTEL:+1 555 0100\nEND:VCARD\nBEGIN:VCARD\nFN:Bob Example\nEMAIL:bob@example.com\nEND:VCARD\n"

func TestImportExport(t *testing.T) {
	s := svc(t)
	ctx := context.Background()
	r, err := s.Import(ctx, []byte(book))
	if err != nil || r.Added != 2 {
		t.Fatalf("%+v %v", r, err)
	}
	r, _ = s.Import(ctx, []byte(book))
	if r.Added != 0 || r.Updated != 2 {
		t.Fatalf("reimport %+v", r)
	}
	if _, err := s.Import(ctx, []byte("junk")); !errors.Is(err, vcard.ErrEmpty) {
		t.Fatal(err)
	}
	out, _ := s.Export(ctx)
	cards, err := vcard.Parse(out)
	if err != nil || len(cards) != 2 || cards[0].Name != "Ann Example" {
		t.Fatalf("%v %+v", err, cards)
	}
}

func TestSync(t *testing.T) {
	s := svc(t)
	ctx := context.Background()
	if _, err := s.SyncNow(ctx); !errors.Is(err, ErrUnavailable) {
		t.Fatal("nil sync")
	}
	fake := &FakeSync{Books: []DeviceBook{{Device: "pixel", Cards: []vcard.Card{{UID: "1", Name: "Ann"}, {Name: "Bob", Phones: []vcard.Value{{Value: "1"}}}}}}}
	s.SetSync(fake)
	r, err := s.SyncNow(ctx)
	if err != nil || r.Added != 2 || r.Devices != 1 {
		t.Fatalf("%+v %v", r, err)
	}
	fake.Books[0].Cards = fake.Books[0].Cards[:1]
	r, _ = s.SyncNow(ctx)
	if r.Updated != 1 || r.Removed != 1 {
		t.Fatalf("mirror %+v", r)
	}
	d, _ := s.Devices(ctx)
	if len(d) != 1 || d[0].Count != 1 {
		t.Fatalf("%+v", d)
	}
	l, _ := s.List(ctx, "", false, "", 10)
	if err := s.PushToDevice(ctx, l.Items[0].ID, "tablet"); err != nil || len(fake.Pushed["tablet"]) != 1 {
		t.Fatal(err)
	}
	fake.Err = errors.New("down")
	if _, err := s.SyncNow(ctx); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
}

func TestAPI(t *testing.T) {
	e := apitest.New(t)
	s := New(e.Store, time.Now)
	Register(e.API, s)
	e.Start()
	e.Owner()
	body, _ := json.Marshal(map[string]string{"vcf": book})
	if c, b := e.Do(http.MethodPost, "/api/v1/contacts-import", string(body)); c != 200 || !strings.Contains(b, `"added":2`) {
		t.Fatalf("import %d %s", c, b)
	}
	if c, b := e.Do(http.MethodGet, "/api/v1/contacts?q=ann", ""); c != 200 || !strings.Contains(b, "Ann Example") || strings.Contains(b, "Bob") {
		t.Fatalf("list %d %s", c, b)
	}
	if c, b := e.Do(http.MethodGet, "/api/v1/contacts-export", ""); c != 200 || !strings.HasPrefix(b, "BEGIN:VCARD") {
		t.Fatalf("export %d", c)
	}
	if c, _ := e.Do(http.MethodPost, "/api/v1/contacts-sync", ""); c != 503 {
		t.Fatalf("sync %d", c)
	}
	if c, _ := e.Do(http.MethodPost, "/api/v1/contacts-import", `{"vcf":"x"}`); c != 422 {
		t.Fatalf("empty import %d", c)
	}
	_, tok, _ := e.Auth.CreateAPIToken(context.Background(), "r", []string{"contacts.read"})
	e.Token = tok
	if c, _ := e.Do(http.MethodPost, "/api/v1/contacts", `{"name":"x"}`); c != 403 {
		t.Fatalf("read token wrote: %d", c)
	}
}
