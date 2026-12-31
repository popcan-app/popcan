package contacts

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/changes"
)

func sample(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("../vcard/testdata/" + name + ".vcf")
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(b), "\n", "\r\n")
}

func inputOf(it ContactItem) ContactInput {
	return ContactInput{Name: it.Name, Given: it.Given, Family: it.Family, Org: it.Org, Title: it.Title, Note: it.Note, Birthday: it.Birthday, Phones: slices.Clone(it.Phones), Emails: slices.Clone(it.Emails), Addresses: slices.Clone(it.Addresses), Labels: it.Labels, Favorite: it.Favorite}
}

func lost(before, after string) []string {
	var out []string
	have := strings.Split(after, "\r\n")
	for l := range strings.SplitSeq(before, "\r\n") {
		if !slices.Contains(have, l) && !strings.HasPrefix(l, "REV") {
			out = append(out, l)
		}
	}
	return out
}

func TestACardLosesNothingWhenAFieldIsChanged(t *testing.T) {
	t.Parallel()
	for name, phone := range map[string]string{
		"google": "TEL;TYPE=CELL:+1 555-0100", "apple": "TEL;type=CELL;type=VOICE;type=pref:+1 (555) 010-0102", "outlook": "TEL;WORK;VOICE:+1 (555) 010-0105",
		"nextcloud": `TEL;TYPE="HOME,VOICE":+1 555 0110`, "thunderbird": "TEL;VALUE=TEXT:+1 555 0120",
	} {
		s := svc(t)
		ctx := t.Context()
		if r, err := s.Import(ctx, []byte(sample(t, name))); err != nil || r.Added != 1 || r.Skipped != 0 {
			t.Fatalf("%s: %+v %v", name, r, err)
		}
		out, err := s.Export(ctx)
		if gone := lost(sample(t, name), string(out)); err != nil || len(gone) != 0 {
			t.Errorf("%s: lost %q %v", name, gone, err)
		}
		all, _ := s.List(ctx, "", false, "", 10)
		it := all.Items[0]
		in := inputOf(it)
		in.Phones[0].Value = "+1 555 0199"
		up, err := s.Update(ctx, it.ID, ContactChange{ContactInput: in})
		if err != nil || up.ETag == it.ETag || !slices.Equal(up.Phones, in.Phones) {
			t.Fatalf("%s: %+v %v", name, up, err)
		}
		out, _ = s.Export(ctx)
		if gone := lost(sample(t, name), string(out)); !slices.Equal(gone, []string{phone}) {
			t.Errorf("%s: lost %q", name, gone)
		}
		if raw, etag, err := s.Object(ctx, it.ID); err != nil || etag != up.ETag || string(raw) != string(out) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestChangesOfTheAddressBook(t *testing.T) {
	t.Parallel()
	s := svc(t)
	ctx := t.Context()
	state := func() int64 {
		n, err := changes.State(ctx, s.st.Q, changes.Contacts)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	a, _ := s.Create(ctx, ContactInput{Name: "A"})
	b, _ := s.Create(ctx, ContactInput{Name: "B"})
	first := state()
	in := inputOf(a)
	in.Labels, in.Favorite = []string{"Friends"}, true
	if _, err := s.Update(ctx, a.ID, ContactChange{ContactInput: in}); err != nil || state() != first {
		t.Error("a label is only in Popcan, but counts as a change of the card", err)
	}
	in.Note = "x"
	if _, err := s.Update(ctx, a.ID, ContactChange{ContactInput: in}); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, b.ID); err != nil {
		t.Fatal(err)
	}
	p, err := changes.Since(ctx, s.st.Q, changes.Contacts, first, 10)
	if err != nil || !slices.Equal(p.Objects, []changes.Object{{ID: a.ID}, {ID: b.ID, Gone: true}}) {
		t.Errorf("%+v %v", p, err)
	}
}

func TestAMergeKeepsWhatOnlyOneCardHad(t *testing.T) {
	t.Parallel()
	s := svc(t)
	ctx := t.Context()
	if _, err := s.Import(ctx, []byte(sample(t, "apple")+sample(t, "thunderbird"))); err != nil {
		t.Fatal(err)
	}
	all, _ := s.List(ctx, "", false, "", 10)
	m, err := s.Merge(ctx, KindOwner, "", ContactMergeInput{Keep: all.Items[1].ID, Drop: all.Items[0].ID})
	if err != nil || len(m.Phones) != 4 {
		t.Fatalf("%+v %v", m, err)
	}
	raw, _, _ := s.Object(ctx, m.ID)
	for _, want := range []string{"sings bass", "+1 (555) 010-0104", "PHOTO:data:image/jpeg", "X-SOCIALPROFILE", "UID:9e4f0000", "Lake house"} {
		if !strings.Contains(strings.ToLower(string(raw)), strings.ToLower(want)) {
			t.Errorf("no %s in %s", want, raw)
		}
	}
	if n := s.Count(ctx); n != 1 {
		t.Errorf("%d contacts", n)
	}
}

func TestAnExportComesBackToItsContacts(t *testing.T) {
	t.Parallel()
	s := svc(t)
	ctx := t.Context()
	it, _ := s.Create(ctx, ContactInput{Name: "Ann", Labels: []string{"Friends"}})
	out, _ := s.Export(ctx)
	r, err := s.Import(ctx, []byte(strings.Replace(string(out), "FN:Ann", "FN:Ann\r\nX-A:kept", 1)))
	if err != nil || r.Added != 0 || r.Updated != 1 {
		t.Fatalf("%+v %v", r, err)
	}
	got, _ := s.Get(ctx, it.ID)
	if raw, _, _ := s.Object(ctx, it.ID); !strings.Contains(string(raw), "X-A:kept") || !slices.Equal(got.Labels, []string{"Friends"}) {
		t.Errorf("%+v %s", got, raw)
	}
}

func TestTheRoomForContactsEnds(t *testing.T) {
	t.Parallel()
	for _, r := range []room{{contacts: MaxContacts}, {bytes: MaxBytes}} {
		if err := r.take(1, 1); !errors.Is(err, ErrFull) {
			t.Errorf("%+v: %v", r, err)
		}
	}
	full := room{contacts: MaxContacts, bytes: MaxBytes + 5}
	if err := full.take(0, -1); err != nil {
		t.Error(err)
	}
}
