package vcard

import (
	"bytes"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

var programs = []string{"google", "apple", "outlook", "nextcloud", "thunderbird"}

var made = time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)

func object(t testing.TB, name string) (*Object, string) {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name + ".vcf")
	if err != nil {
		t.Fatal(err)
	}
	f, err := Read(b)
	if err != nil || len(f.Objects) != 1 || f.Skipped != 0 {
		t.Fatalf("%v %+v", err, f)
	}
	return f.Objects[0], strings.ReplaceAll(string(b), "\n", "\r\n")
}

func differs(a, b string) (gone, come []string) {
	x, y := strings.Split(a, "\r\n"), strings.Split(b, "\r\n")
	only := func(x, y []string) []string {
		var out []string
		for _, l := range x {
			if !slices.Contains(y, l) && !strings.HasPrefix(l, "REV") {
				out = append(out, l)
			}
		}
		return out
	}
	return only(x, y), only(y, x)
}

func TestWhatOtherProgramsWrite(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]Card{
		"google": {
			Name: "Mara Example", Given: "Mara", Family: "Example", Org: "Example Studio", Title: "Potter", Note: "Met at the fair", Birthday: "1988-02-29",
			Phones: []Value{{"mobile", "+1 555-0100"}, {"work", "+1 555-0101"}}, Emails: []Value{{"home", "mara@example.com"}, {"studio", "office@example.org"}},
			Addresses: []Value{{"", "1 Main St, Springfield, IL, 62701, US"}},
		},
		"apple": {
			UID: "3b1f0000-0000-4000-8000-0000000000c1:ABPerson", Name: "Jon Sample", Given: "Jon", Family: "Sample", Org: "Sample Lab", Title: "Engineer", Birthday: "1604-07-14",
			Phones: []Value{{"mobile", "+1 (555) 010-0102"}, {"mobile", "+1 (555) 010-0103"}, {"lake house", "+1 (555) 010-0104"}}, Emails: []Value{{"work", "jon@example.org"}},
			Addresses: []Value{{"home", "12 Hill Rd Flat 3, Springfield, IL, 62701, United States"}},
		},
		"outlook": {
			Name: "Rita Sample", Given: "Rita", Family: "Sample", Org: "Example Ltd", Title: "Buyer", Note: "Café on Mondays\nSecond line",
			Phones: []Value{{"work", "+1 (555) 010-0105"}, {"mobile", "+1 (555) 010-0106"}, {"fax", "+1 (555) 010-0107"}}, Emails: []Value{{"", "rita@example.com"}},
			Addresses: []Value{{"work", "5 Dock St, Springfield, IL, 62701, United States of America"}},
		},
		"nextcloud": {
			UID: "7c2d0000-0000-4000-8000-0000000000d1", Name: "Ona Pavyzdė", Given: "Ona", Family: "Pavyzdė", Birthday: "--0412",
			Phones: []Value{{"home", "+1 555 0110"}, {"mobile", "+1-555-0111"}}, Emails: []Value{{"home", "ona@example.net"}}, Addresses: []Value{{"home", "7 Lake St, Vilnius, 01100, Lithuania"}},
		},
		"thunderbird": {
			UID: "9e4f0000-0000-4000-8000-0000000000e1", Name: "Tomas Example", Given: "Tomas", Family: "Example",
			Phones: []Value{{"", "+1 555 0120"}}, Emails: []Value{{"", "tomas@example.com"}, {"work", "tomas@example.org"}},
		},
	} {
		o, text := object(t, name)
		got := o.Card()
		if !slices.Equal(got.Phones, want.Phones) || !slices.Equal(got.Emails, want.Emails) || !slices.Equal(got.Addresses, want.Addresses) {
			t.Errorf("%s: %+v", name, got)
		}
		got.Phones, got.Emails, got.Addresses, want.Phones, want.Emails, want.Addresses = nil, nil, nil, nil, nil, nil
		if got.UID != want.UID || got.Name != want.Name || got.Given != want.Given || got.Family != want.Family || got.Org != want.Org || got.Title != want.Title || got.Note != want.Note || got.Birthday != want.Birthday {
			t.Errorf("%s: %+v", name, got)
		}
		if string(o.Bytes()) != text {
			gone, come := differs(text, string(o.Bytes()))
			t.Errorf("%s: gone %q come %q", name, gone, come)
		}
	}
}

func TestOneFieldChangesOneLine(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name, file string
		change     func(*Card)
		gone, come []string
	}{
		{"a number", "apple", func(c *Card) { c.Phones[0].Value = "+1 555 0199" }, []string{"TEL;type=CELL;type=VOICE;type=pref:+1 (555) 010-0102"}, []string{"TEL;type=CELL;type=VOICE;type=pref:+1 555 0199"}},
		{"a number less", "apple", func(c *Card) { c.Phones = c.Phones[:2] }, []string{"item1.TEL:+1 (555) 010-0104", "item1.X-ABLabel:Lake house"}, nil},
		{"a number more", "google", func(c *Card) { c.Phones = append(c.Phones, Value{"mobile", "+1 555 0199"}) }, nil, []string{"TEL;TYPE=CELL:+1 555 0199"}},
		{"a word for a number", "nextcloud", func(c *Card) { c.Phones[0].Label = "boat" }, []string{`TEL;TYPE="HOME,VOICE":+1 555 0110`}, []string{"item1.TEL;TYPE=VOICE:+1 555 0110", "item1.X-ABLabel:boat"}},
		{"another kind", "outlook", func(c *Card) { c.Phones[0].Label = "home" }, []string{"TEL;WORK;VOICE:+1 (555) 010-0105"}, []string{"TEL;VOICE;HOME:+1 (555) 010-0105"}},
		{"no word any more", "google", func(c *Card) { c.Emails[1].Label = "work" }, []string{"item1.EMAIL;TYPE=INTERNET:office@example.org", "item1.X-ABLabel:Studio"}, []string{"item1.EMAIL;TYPE=INTERNET;TYPE=WORK:office@example.org", "item1.X-ABLabel:"}},
		{"family", "google", func(c *Card) { c.Family = "Muster" }, []string{"N:Example;Mara;Lee;Dr.;"}, []string{"N:Muster;Mara;Lee;Dr.;"}},
		{"company", "apple", func(c *Card) { c.Org = "New Lab" }, []string{"ORG:Sample Lab;Optics;"}, []string{"ORG:New Lab;Optics;"}},
		{"note of 2.1", "outlook", func(c *Card) { c.Note = "Tea; é" }, []string{"NOTE;ENCODING=QUOTED-PRINTABLE;CHARSET=windows-1252:Caf=E9 on Mondays=0D=0A=", "Second line=0D=0A"}, []string{`NOTE;CHARSET=UTF-8;ENCODING=QUOTED-PRINTABLE:Tea\; =C3=A9`}},
		{"an address", "nextcloud", func(c *Card) { c.Addresses[0].Value = "8 Lake St, Vilnius" }, []string{`ADR;TYPE=HOME;LABEL="7 Lake St\nVilnius":;;7 Lake St;Vilnius;;01100;Lithuania`}, []string{`ADR;TYPE=HOME:;;8 Lake St\, Vilnius;;;;`}},
		{"no birthday", "apple", func(c *Card) { c.Birthday = "" }, []string{"BDAY;X-APPLE-OMIT-YEAR=1604:1604-07-14"}, nil},
	} {
		o, text := object(t, tt.file)
		old := o.Card()
		now := old
		now.Phones, now.Emails, now.Addresses = slices.Clone(old.Phones), slices.Clone(old.Emails), slices.Clone(old.Addresses)
		tt.change(&now)
		o.Set(old, now, made)
		gone, come := differs(text, string(o.Bytes()))
		if !slices.Equal(gone, tt.gone) || !slices.Equal(come, tt.come) {
			t.Errorf("%s: gone %q come %q", tt.name, gone, come)
		}
		again, err := Open(o.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		if got := again.Card(); !alike(got, now) {
			t.Errorf("%s: %+v, want %+v", tt.name, got, now)
		}
	}
}

func alike(a, b Card) bool {
	return a.Name == b.Name && a.Given == b.Given && a.Family == b.Family && a.Org == b.Org && a.Title == b.Title && a.Note == b.Note && a.Birthday == b.Birthday &&
		slices.Equal(a.Phones, b.Phones) && slices.Equal(a.Emails, b.Emails) && slices.Equal(a.Addresses, b.Addresses)
}

func TestTwoCardsOfOnePerson(t *testing.T) {
	t.Parallel()
	a, _ := object(t, "nextcloud")
	b, _ := object(t, "apple")
	a.Join(b)
	got := string(a.Bytes())
	for _, want := range []string{"X-ABDATE;type=pref:2015-06-20", "X-ABLabel:_$!<Spouse>!$_", "IMPP;X-SERVICE-TYPE=Jabber", "iVBORw0KGgo", "X-SOCIALPROFILE;type=twitter:"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %s in %s", want, got)
		}
	}
	if strings.Count(got, "PHOTO") != 1 || strings.Count(got, "\r\nUID:") != 1 {
		t.Error("two pictures or names of one card")
	}
	c, _ := object(t, "thunderbird")
	c.Join(b)
	if got := strings.ReplaceAll(string(c.Bytes()), "\r\n ", ""); !strings.Contains(got, "PHOTO:data:image/jpeg;base64,/9j/4AAQ") {
		t.Errorf("a picture in the form of another version: %s", got)
	}
}

func TestLargeAndBrokenCards(t *testing.T) {
	t.Parallel()
	ok := "BEGIN:VCARD\nFN:A\nEND:VCARD\n"
	for name, in := range map[string]string{
		"too large": "BEGIN:VCARD\nFN:B\n" + strings.Repeat("X-A:"+strings.Repeat("x", 1000)+"\n", 1100) + "END:VCARD\n",
		"no name":   "BEGIN:VCARD\nVERSION:4.0\nEND:VCARD\n",
		"cut off":   "BEGIN:VCARD\nFN:B\n",
	} {
		if f, err := Read([]byte(ok + in)); err != nil || len(f.Objects) != 1 || f.Skipped != 1 {
			t.Errorf("%s: %v %+v", name, err, f)
		}
	}
	photo := "BEGIN:VCARD\nFN:A\nPHOTO:data:image/png;base64," + strings.Repeat("A", 200_000) + "\nEND:VCARD\n"
	if f, err := Read([]byte(photo)); err != nil || !strings.Contains(strings.ReplaceAll(string(f.Objects[0].Bytes()), "\r\n ", ""), strings.Repeat("A", 200_000)) {
		t.Errorf("a card with a picture: %v", err)
	}
}

func FuzzRead(f *testing.F) {
	for _, name := range programs {
		b, err := os.ReadFile("testdata/" + name + ".vcf")
		if err != nil {
			f.Fatal(err)
		}
		f.Add(b, "New value", "home")
	}
	f.Add([]byte(sample), "a\nb", "x")
	f.Add([]byte("BEGIN:VCARD\nN:\\;;\\\nEND:VCARD"), "é", "")
	f.Fuzz(func(t *testing.T, b []byte, v, label string) {
		file, err := Read(b)
		if err != nil {
			return
		}
		v, label = text(v, 80), strings.ToLower(text(label, 40))
		for _, o := range file.Objects[:min(len(file.Objects), 20)] {
			kept, err := Open(o.Bytes())
			if err != nil {
				t.Fatalf("a kept card does not open: %v", err)
			}
			if !bytes.Equal(kept.Bytes(), o.Bytes()) {
				t.Fatal("a card changes when it is read")
			}
			old := kept.Card()
			if old.Name == "" || len(old.Phones) > maxValues {
				t.Fatalf("%+v", old)
			}
			now := old
			now.Phones = append(slices.Clone(old.Phones), Value{Label: label, Value: v})
			if len(old.Phones) > 0 {
				now.Phones = append(slices.Clone(old.Phones[1:]), Value{Label: label, Value: v})
			}
			if now.Name = v; v == "" {
				now.Name = "Somebody"
			}
			kept.Set(old, now, made)
			again, err := Open(kept.Bytes())
			if err != nil {
				t.Fatal(err)
			}
			if got := again.Card(); got.Name != now.Name && kept.version() != old21 {
				t.Fatalf("%q, want %q\n%s", got.Name, now.Name, kept.Bytes())
			}
			again.Join(o)
			if _, err := Open(again.Bytes()); err != nil {
				t.Fatal(err)
			}
		}
	})
}

func TestLongNamesInAnOldCardStayReadable(t *testing.T) {
	t.Parallel()
	for n := 1; n < 80; n++ {
		f, err := Read([]byte("BEGIN:VCARD\r\nVERSION:2.1\r\nFN:A\r\nTEL:1\r\nEND:VCARD\r\n"))
		if err != nil {
			t.Fatal(err)
		}
		o := f.Objects[0]
		old := o.Card()
		now := old
		now.Name = strings.Repeat("x", n%3) + strings.Repeat("é", n)
		o.Set(old, now, time.Time{})
		if back, err := Open(o.Bytes()); err != nil || back.Card().Name != now.Name {
			t.Fatalf("%d: %v\n%s", n, err, o.Bytes())
		}
	}
}

func TestTwoCardsOfManyLinesJoinQuickly(t *testing.T) {
	t.Parallel()
	many := func(group string) *Object {
		var b strings.Builder
		b.WriteString("BEGIN:VCARD\r\nVERSION:3.0\r\nFN:A\r\n")
		for i := range 25_000 {
			b.WriteString(group + strconv.Itoa(i) + ".X-A:" + group + strconv.Itoa(i) + "\r\n")
		}
		f, err := Read([]byte(b.String() + "END:VCARD\r\n"))
		if err != nil {
			t.Fatal(err)
		}
		return f.Objects[0]
	}
	o, other := many("a"), many("b")
	began := time.Now()
	o.Join(other)
	if took := time.Since(began); took > 10*time.Second || len(o.Bytes()) > MaxObject {
		t.Error(took, len(o.Bytes()))
	}
	if len(o.props) < 30_000 {
		t.Error("nothing joined", len(o.props))
	}
}
