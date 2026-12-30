package hooks

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestFilterHasToBeNarrow(t *testing.T) {
	for name, f := range map[string]Filter{
		"no kind":                   {},
		"unknown kind":              {On: "everything", App: "com.example.shop"},
		"a notification of any app": {On: Notification, Words: []string{"order"}},
		"not a package":             {On: Notification, App: "shop"},
		"an update of any app":      {On: AppUpdated},
		"an update with words":      {On: AppUpdated, App: "com.example.shop", Words: []string{"new"}},
		"every mail":                {On: Mail},
		"every SMS":                 {On: SMS},
		"every call":                {On: Call},
		"a mail of an app":          {On: Mail, App: "com.example.shop", From: []string{"@shop.example"}},
		"a mail from a name":        {On: Mail, From: []string{"Shop"}},
		"a mail from any domain":    {On: Mail, From: []string{"@"}},
		"a mail from all of a zone": {On: Mail, From: []string{"@com"}},
		"a word of one letter":      {On: Mail, Words: []string{"a"}},
		"spaces for a word":         {On: Mail, Words: []string{"      "}},
		"a quote in a word":         {On: Mail, Words: []string{`say "hi"`}},
		"two lines":                 {On: Mail, Words: []string{"a\x00bcd"}},
		"hidden letters":            {On: Mail, Words: []string{"ord\u202eer"}},
		"too many words":            {On: Mail, Words: strings.Split(strings.Repeat("word ", MaxValues+1), " ")[:MaxValues+1]},
		"a long word":               {On: Mail, Words: []string{strings.Repeat("a", MaxWord+1)}},
	} {
		if got, err := f.Valid(); !errors.Is(err, ErrFilter) {
			t.Errorf("%s is taken: %+v", name, got)
		}
	}
	f, err := Filter{On: Mail, From: []string{"News@Shop.example", "@bank.example", "news@shop.example"}, Words: []string{"  Your   ORDER "}}.Valid()
	if err != nil || !reflect.DeepEqual(f.From, []string{"@bank.example", "news@shop.example"}) || !reflect.DeepEqual(f.Words, []string{"your order"}) {
		t.Fatalf("%+v %v", f, err)
	}
	if got, ok := Parse(f.Key()); !ok || !reflect.DeepEqual(got, f) {
		t.Fatalf("the stored form reads differently: %+v", got)
	}
	if _, ok := Parse(`{"on":"mail"}`); ok {
		t.Fatal("a stored filter without limits is in use")
	}
	for _, k := range Kinds {
		if Need(k) == "" || names[k] == "" {
			t.Errorf("%s has no right or no name", k)
		}
	}
}

func TestMatch(t *testing.T) {
	const app = "com.example.shop"
	for _, c := range []struct {
		name string
		f    Filter
		e    Event
		want bool
	}{
		{"the app", Filter{On: Notification, App: app}, Event{Kind: Notification, App: app}, true},
		{"another app", Filter{On: Notification, App: app}, Event{Kind: Notification, App: app + ".two"}, false},
		{"another kind", Filter{On: Notification, App: app}, Event{Kind: AppUpdated, App: app}, false},
		{"somebody in a chat", Filter{On: Notification, App: app, From: []string{"anna"}}, Event{Kind: Notification, App: app, Title: "Team", Senders: []string{"Bob", "Anna"}}, true},
		{"part of a name", Filter{On: Notification, App: app, From: []string{"anna"}}, Event{Kind: Notification, App: app, Title: "Annabel"}, false},
		{"a word of the title", Filter{On: Notification, App: app, Words: []string{"order"}}, Event{Kind: Notification, App: app, Title: "Your ORDER"}, true},
		{"words over two lines", Filter{On: Mail, Words: []string{"your order"}}, Event{Kind: Mail, Text: "It is your\n order"}, true},
		{"sender and words", Filter{On: Mail, From: []string{"a@shop.example"}, Words: []string{"order"}}, Event{Kind: Mail, From: "a@shop.example", Text: "Hello"}, false},
		{"a domain", Filter{On: Mail, From: []string{"@shop.example"}}, Event{Kind: Mail, From: "Any@Shop.Example"}, true},
		{"a longer domain", Filter{On: Mail, From: []string{"@shop.example"}}, Event{Kind: Mail, From: "a@evilshop.example"}, false},
		{"a subdomain", Filter{On: Mail, From: []string{"@shop.example"}}, Event{Kind: Mail, From: "a@x.shop.example"}, false},
		{"an address in a name", Filter{On: Mail, From: []string{"a@shop.example"}}, Event{Kind: Mail, From: "b@evil.example", Name: "a@shop.example"}, false},
		{"a number", Filter{On: SMS, From: []string{"+49 30 1234"}}, Event{Kind: SMS, From: "+49301234"}, true},
		{"a longer number", Filter{On: SMS, From: []string{"+49301234"}}, Event{Kind: SMS, From: "+493012345"}, false},
		{"a sender name", Filter{On: SMS, From: []string{"shop"}}, Event{Kind: SMS, From: "Shop"}, true},
		{"a name with digits", Filter{On: SMS, From: []string{"123456"}}, Event{Kind: SMS, From: "AB123456"}, false},
		{"a call", Filter{On: Call, Words: []string{"call back"}}, Event{Kind: Call, Text: "caller: please call back"}, true},
	} {
		if got := c.f.Match(c.e); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

func TestCleanTakesCodesAndSecretLinksOut(t *testing.T) {
	e := Event{Kind: SMS, ID: "1", Text: "Your code is 482 913. Sign in at https://shop.example/magic?token=abcdefghijklmnopqrstuvwxyz0123456789"}.Clean("")
	if strings.Contains(e.Text, "482") || strings.Contains(e.Text, "abcdefghijk") || !e.Code || !strings.Contains(e.Text, "<code 6>") {
		t.Fatalf("%+v", e)
	}
	e = Event{Kind: SMS, ID: "1", Text: "Log in for your booking 48213"}.Clean("")
	if strings.Contains(e.Text, "48213") || !e.Code {
		t.Fatalf("a doubtful number is shown: %+v", e)
	}
	e = Event{Kind: SMS, ID: "1", Text: "Your code: #739\u00a0204"}.Clean("")
	if strings.Contains(e.Text, "204") || !e.Code {
		t.Fatalf("a code beside a sign is shown: %+v", e)
	}
	e = Event{Kind: Mail, Title: "551-204 is your code", Text: "Use 551204 now"}.Clean("551204")
	if strings.Contains(e.Title+e.Text, "551") || !e.Code {
		t.Fatalf("%+v", e)
	}
	e = Event{Kind: Mail, Title: "Your order", Text: strings.Repeat("a", 3*MaxText), From: strings.Repeat("b", 999)}.Clean("")
	if e.Code || len([]rune(e.Text)) > MaxText+1 || len([]rune(e.From)) > maxField+1 || e.Title != "Your order" {
		t.Fatalf("%d %d %q", len(e.Text), len(e.From), e.Title)
	}
	b, _ := json.Marshal(Event{Senders: []string{"Anna"}})
	if strings.Contains(string(b), "Anna") {
		t.Fatalf("%s", b)
	}
}

func TestHub(t *testing.T) {
	now := time.Unix(1000, 0)
	h := NewHub(func() time.Time { return now })
	mail := func(e Event) bool { return e.Kind == Mail }
	h.Add(Event{Kind: Mail, ID: "early"})
	now = now.Add(time.Minute)
	if _, err := h.Wait(t.Context(), now, 5*time.Millisecond, mail); !errors.Is(err, ErrTimeout) {
		t.Fatalf("what came before the wait counts: %v", err)
	}
	if e, err := h.Wait(t.Context(), now.Add(-2*time.Minute), time.Second, mail); err != nil || e.ID != "early" {
		t.Fatalf("%+v %v", e, err)
	}
	got := make(chan Event, 1)
	go func() {
		e, _ := h.Wait(t.Context(), now, 10*time.Second, mail)
		got <- e
	}()
	h.Add(Event{Kind: SMS, ID: "other"})
	h.Add(Event{Kind: Mail, ID: "new"})
	if e := <-got; e.ID != "new" {
		t.Fatalf("%+v", e)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := h.Wait(ctx, now.Add(time.Hour), time.Minute, mail); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	for range 2 * hubSize {
		h.Add(Event{Kind: SMS})
	}
	if len(h.ring) > hubSize {
		t.Fatalf("%d events are kept", len(h.ring))
	}
	now = now.Add(hubKeep + time.Second)
	h.Add(Event{Kind: SMS})
	if len(h.ring) != 1 {
		t.Fatalf("%d old events are kept", len(h.ring))
	}
}

func FuzzParse(f *testing.F) {
	f.Add(`{"on":"mail","from":["@shop.example"]}`)
	f.Add(`{"on":"notification","app":"com.example.shop","words":["order"]}`)
	f.Add(`{"on":"sms","from":["+49 30 1234"]}`)
	f.Fuzz(func(t *testing.T, s string) {
		got, ok := Parse(s)
		if !ok {
			return
		}
		if got.App == "" && len(got.From)+len(got.Words) == 0 {
			t.Fatalf("%+v takes everything", got)
		}
		if strings.ContainsAny(got.Text(), "\r\n\x00") {
			t.Fatalf("%q is not one line", got.Text())
		}
		if again, ok := Parse(got.Key()); !ok || again.Key() != got.Key() {
			t.Fatalf("%+v reads differently the second time: %+v", got, again)
		}
	})
}

func FuzzClean(f *testing.F) {
	f.Add("Your code", "482913 is your code", "482913")
	f.Add("", "open https://a.example/x?token=1", "")
	f.Add("\x01", "\n\x01\n", "12 34")
	f.Fuzz(func(t *testing.T, title, text, code string) {
		e := Event{Kind: Mail, Title: title, Text: text}.Clean(code)
		if strings.ContainsAny(e.Title, "\r\n") {
			t.Fatalf("%q is not one line", e.Title)
		}
		// A code is replaced by a shorter or longer note, so the caps hold up to the notes.
		if n := len([]rune(e.Text)); n > 12*MaxText {
			t.Fatalf("%d characters", n)
		}
		if len(code) >= 6 && strings.Trim(code, "0123456789") == "" && strings.Contains(e.Title+"\n"+e.Text, code) {
			t.Fatalf("%q is still in %+v", code, e)
		}
	})
}

func TestANoteInPlaceOfACodeIsNotAWord(t *testing.T) {
	e := Event{Kind: SMS, ID: "1", From: "Bank", Text: "482913 is your PIN, see https://bank.example/magic?token=abcdefghijklmnopqrstuvwxyz0123456789"}.Clean("482913")
	if !strings.Contains(e.Text, "<code 6>") {
		t.Fatalf("%+v", e)
	}
	for _, w := range []string{"code", "code 6", "link", "<co"} {
		if (Filter{On: SMS, Words: []string{w}}).Match(e) {
			t.Errorf("%q matches a message that never had it: %s", w, e.Text)
		}
	}
	if !(Filter{On: SMS, Words: []string{"your pin"}}).Match(e) {
		t.Error("the rest of the text no longer matches")
	}
}

func TestEveryCodeGoes(t *testing.T) {
	var text strings.Builder
	text.WriteString("Your backup codes:")
	for i := range 10 {
		text.WriteString("\n" + strings.Repeat(string(rune('1'+i%9)), 5) + string(rune('0'+i)))
	}
	e := Event{Kind: Mail, ID: "1", Text: text.String()}.Clean("")
	if strings.ContainsAny(strings.ReplaceAll(e.Text, "<code 6>", ""), "0123456789") {
		t.Fatal(e.Text)
	}
	e = Event{Kind: Mail, ID: "1", Name: "Shop 482-913", From: "Shop 482913", Title: "482913 is your code"}.Clean("482913")
	if strings.Contains(e.Name+e.From, "482") {
		t.Fatalf("%+v", e)
	}
}

func TestAFilterForFilesIsNarrow(t *testing.T) {
	for _, f := range []Filter{
		{On: File},
		{On: File, Kind: "saved"},
		{On: File, Kind: "fax"},
		{On: File, Type: "pdf"},
		{On: File, Type: "*/*"},
		{On: File, App: "no app"},
		{On: File, Kind: "print", From: []string{"ann"}},
		{On: SMS, Words: []string{"code"}, Kind: "print"},
		{On: Mail, Words: []string{"code"}, Type: "image/*"},
	} {
		if got, err := f.Valid(); err == nil {
			t.Errorf("%+v is taken as %+v", f, got)
		}
	}
	bill := Event{Kind: File, App: "com.example.shop@10", Title: "Bill 482913.pdf", Type: "application/pdf", Saved: "print", Path: "/Documents/Bill 482913.pdf"}.Clean("")
	if bill.Title != "Bill 482913.pdf" || bill.Code {
		t.Errorf("the name of a file is changed: %+v", bill)
	}
	for _, x := range []struct {
		f    Filter
		want bool
		text string
	}{
		{Filter{On: File, Kind: "print"}, true, "a printed file"},
		{Filter{On: File, Kind: "download"}, false, "a downloaded file"},
		{Filter{On: File, Type: "Application/PDF"}, true, "a new file of the type application/pdf"},
		{Filter{On: File, Type: "application/*"}, true, "a new file of the type application/*"},
		{Filter{On: File, Type: "image/*"}, false, "a new file of the type image/*"},
		{Filter{On: File, App: "com.example.shop@10", Kind: "print"}, true, "a printed file of com.example.shop in the Android profile 10"},
		{Filter{On: File, App: "com.example.shop"}, false, "a new file of com.example.shop"},
		{Filter{On: File, Words: []string{"BILL"}}, true, `a new file with "bill"`},
		{Filter{On: File, Words: []string{"letter"}}, false, `a new file with "letter"`},
	} {
		f, err := x.f.Valid()
		if err != nil {
			t.Fatal(x.f, err)
		}
		if f.Match(bill) != x.want || f.Text() != x.text {
			t.Errorf("%q matches %v", f.Text(), f.Match(bill))
		}
	}
}
