package appposts_test

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/appposts"
	"github.com/popcan-app/popcan/internal/inbox"
)

type examples struct {
	Job   appposts.AppPostJob                   `json:"job"`
	Lists map[string]appposts.AppPostList       `json:"lists"`
	Pages map[string]appposts.ServerAppMessages `json:"pages"`
	Posts map[string]appposts.AppPost           `json:"posts"`
	Rows  map[string]inbox.InboxPosts           `json:"rows"`
}

func read(t *testing.T) (examples, []byte) {
	t.Helper()
	b, err := os.ReadFile("testdata/examples.json")
	if err != nil {
		t.Fatal(err)
	}
	var x examples
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(&x); err != nil {
		t.Fatal(err)
	}
	return x, b
}

// The tests of the panel read the same examples.
func TestTheExamplesAreAnswersOfTheAPI(t *testing.T) {
	t.Parallel()
	x, b := read(t)
	var was bytes.Buffer
	if err := json.Compact(&was, b); err != nil {
		t.Fatal(err)
	}
	if got, err := json.Marshal(x); err != nil || string(got) != was.String() {
		t.Errorf("%v\n%s\n%s", err, got, was.String())
	}
	var raw any
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatal(err)
	}
	known := huma.NewMapRegistry("#/components/schemas/", huma.DefaultSchemaNamer)
	out := &huma.ValidateResult{}
	huma.Validate(known, known.Schema(reflect.TypeFor[examples](), true, ""), huma.NewPathBuffer(nil, 0), huma.ModeReadFromServer, raw, out)
	for _, err := range out.Errors {
		t.Error(err)
	}
}

func TestEveryStateHasAnExample(t *testing.T) {
	t.Parallel()
	x, _ := read(t)
	seen := map[appposts.State]bool{}
	for name, p := range x.Pages {
		seen[p.Messages.State], seen[p.Mail.State] = true, true
		for _, w := range []appposts.AppPostWay{p.Messages, p.Mail} {
			if (w.State == appposts.Failed) != (w.Why != "") || w.State == appposts.Working && w.Came == 0 {
				t.Errorf("%s: %+v", name, w)
			}
		}
	}
	f, ok := reflect.TypeFor[appposts.AppPostWay]().FieldByName("State")
	if !ok {
		t.Fatal("no state")
	}
	for s := range strings.SplitSeq(f.Tag.Get("enum"), ",") {
		if !seen[appposts.State(s)] {
			t.Errorf("no example of %s", s)
		}
	}
}

func TestWhatIsForSomebodyElseSaysNothing(t *testing.T) {
	t.Parallel()
	full := appposts.AppPost{For: appposts.AppPostFor{Who: appposts.Person, Person: "p", Name: "Ben", Address: "secret"}}
	v := reflect.ValueOf(&full).Elem()
	for i := range v.NumField() {
		switch f := v.Field(i); f.Kind() {
		case reflect.String:
			f.SetString("secret")
		case reflect.Int64:
			f.SetInt(7)
		case reflect.Bool:
			f.SetBool(true)
		case reflect.Pointer:
			f.Set(reflect.New(f.Type().Elem()))
		default:
			if f.Type() != reflect.TypeFor[appposts.AppPostFor]() {
				t.Fatalf("a field of a kind this test does not know: %s", v.Type().Field(i).Name)
			}
		}
	}
	got := full.Hide()
	stays := []string{"ID", "App", "AppTitle", "IconPath", "Kind", "For", "At", "Hidden", "Shown", "Until"}
	h := reflect.ValueOf(got)
	for i := range h.NumField() {
		name, listed := h.Type().Field(i).Name, false
		for _, s := range stays {
			listed = listed || s == name
		}
		if listed == h.Field(i).IsZero() {
			t.Errorf("%s: %v", name, h.Field(i))
		}
	}
	if got.For != (appposts.AppPostFor{Who: appposts.Person, Person: "p", Name: "Ben"}) {
		t.Errorf("%+v", got.For)
	}
	full.For = appposts.AppPostFor{Who: appposts.Nobodys, Address: "martin@example.com"}
	if full.Hide().For.Address != "martin@example.com" {
		t.Error("the owner cannot say whose an address is without seeing it")
	}

	x, _ := read(t)
	for name, p := range x.Posts {
		if p.Hidden && !reflect.DeepEqual(p, p.Hide()) || !p.Hidden && p.For.Who != appposts.You && p.Shown == 0 {
			t.Errorf("%s: %+v", name, p)
		}
	}
	for name, l := range x.Lists {
		for _, p := range l.Items {
			if (p.For.Who != appposts.You) != p.Hidden || p.Hidden && !reflect.DeepEqual(p, p.Hide()) {
				t.Errorf("%s: %+v", name, p)
			}
		}
	}
}

func TestAPostIsCheckedBeforeItIsHandedOn(t *testing.T) {
	t.Parallel()
	for name, p := range map[string]appposts.Post{
		"no app":           {Kind: appposts.Message, Title: "a"},
		"no kind":          {App: "a", Title: "a"},
		"an empty message": {App: "a", Kind: appposts.Message},
		"a zero byte":      {App: "a", Kind: appposts.Message, Title: "a\x00"},
		"broken text":      {App: "a", Kind: appposts.Message, Text: "\xff"},
		"many recipients":  {App: "a", Kind: appposts.Mail, To: strings.Split(strings.Repeat("a@example.com ", appposts.MaxRecipients)+"a@example.com", " ")},
	} {
		if p.Check() == nil {
			t.Errorf("%s is taken", name)
		}
	}
	if err := (appposts.Post{App: "a", Kind: appposts.Mail, To: []string{appposts.OwnerMail}}).Check(); err != nil {
		t.Errorf("a mail without a subject: %v", err)
	}
}
