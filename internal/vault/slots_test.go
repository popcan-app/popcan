package vault

import (
	"errors"
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/declare"
)

const slotApp = "com.example.shop"

func account(key string, fields ...string) declare.DeclaredSlot {
	if len(fields) == 0 {
		fields = []string{PartLogin, PartPassword}
	}
	return declare.DeclaredSlot{Kind: declare.KindAccount, Key: key, Title: "Shop account", Fields: fields, Apps: []string{slotApp}}
}

func declaring(slots ...declare.DeclaredSlot) map[string]declare.Declared {
	return map[string]declare.Declared{"shop": {Slots: slots}}
}

func (s *Service) slotsForTest(t *testing.T) map[string]StashSlot {
	t.Helper()
	l, err := s.Slots(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]StashSlot{}
	for _, x := range l {
		out[x.Key] = x
	}
	return out
}

func TestSlotsNeverLoseAValue(t *testing.T) {
	ctx := t.Context()
	s, _, _ := newSvc(t)
	_, id, err := s.signInForTest(ctx, SignIn{Name: "Shop", Username: "kim@example.com", Password: "kept-secret", App: slotApp})
	if err != nil {
		t.Fatal(err)
	}
	card := declare.DeclaredSlot{Kind: declare.KindCard, Key: "card", Title: "Card", Fields: declare.CardFields, Apps: []string{slotApp}}
	if err := s.SyncSlots(ctx, declaring(account("shop"), card)); err != nil {
		t.Fatal(err)
	}
	got := s.slotsForTest(t)
	if len(got) != 2 || got["shop"].Entry == nil || got["shop"].Entry.ID != id || got["card"].Entry != nil {
		t.Fatalf("the one fitting login was not linked, or a card was: %+v", got)
	}
	for _, next := range []map[string]declare.Declared{
		declaring(account("shop", PartLogin, PartPassword, "PIN")),
		declaring(declare.DeclaredSlot{Kind: declare.KindCard, Key: "shop", Title: "Now a card", Fields: declare.CardFields, Apps: []string{slotApp}}),
		{},
	} {
		if err := s.SyncSlots(ctx, next); err != nil {
			t.Fatal(err)
		}
		if v, err := s.Part(ctx, id, PartPassword); err != nil || v != "kept-secret" {
			t.Fatalf("%+v lost the value: %q %v", next, v, err)
		}
	}
	if got := s.slotsForTest(t); len(got) != 0 {
		t.Fatalf("empty slots stayed: %+v", got)
	}
}

func TestAFilledSlotOutlivesItsSkill(t *testing.T) {
	ctx := t.Context()
	s, _, _ := newSvc(t)
	_, id, _ := s.signInForTest(ctx, SignIn{Name: "Shop", Username: "kim", Password: "x1", App: slotApp})
	_, second, _ := s.signInForTest(ctx, SignIn{Name: "Shop two", Username: "bo", Password: "x2", App: slotApp})
	if err := s.SyncSlots(ctx, declaring(account("shop"))); err != nil {
		t.Fatal(err)
	}
	if e := s.slotsForTest(t)["shop"].Entry; e != nil {
		t.Fatalf("one of two logins was chosen: %+v", e)
	}
	if err := s.LinkSlot(ctx, "shop", 0, second); err != nil {
		t.Fatal(err)
	}
	if err := s.SyncSlots(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if sl := s.slotsForTest(t)["shop"]; sl.Entry == nil || len(sl.Skills) != 0 {
		t.Fatalf("%+v", sl)
	}
	both := map[string]declare.Declared{"shop": {Slots: []declare.DeclaredSlot{account("shop")}}, "other": {Slots: []declare.DeclaredSlot{{Kind: declare.KindAccount, Key: "shop", Title: "T", Fields: []string{PartLogin}, Apps: []string{"com.example.other"}}}}}
	if err := s.SyncSlots(ctx, both); err != nil {
		t.Fatal(err)
	}
	if sl := s.slotsForTest(t)["shop"]; sl.Entry == nil || sl.Entry.ID != second || !slices.Equal(sl.Skills, []string{"other", "shop"}) || len(sl.Apps) != 2 {
		t.Fatalf("a shared key: %+v", sl)
	}
	if err := s.LinkSlot(ctx, "shop", 0, ""); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.SlotEntry(ctx, "shop", 0); ok || err != nil {
		t.Fatal("still filled", err)
	}
	for _, e := range []string{id, second} {
		if _, err := s.Part(ctx, e, PartPassword); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSlotsPerProfile(t *testing.T) {
	ctx := t.Context()
	s, _, _ := newSvc(t)
	_, id, _ := s.signInForTest(ctx, SignIn{Name: "Shop", Username: "kim", Password: "x1", App: slotApp})
	if err := s.SyncSlots(ctx, declaring(account("shop"))); err != nil {
		t.Fatal(err)
	}
	sl, err := s.EnsureSlot(ctx, account("shop"), 10, "shop")
	if err != nil || sl.Profile != 10 {
		t.Fatalf("%+v %v", sl, err)
	}
	if b, ok, _ := s.SlotEntry(ctx, "shop", 10); ok {
		t.Fatalf("the clone got the main profile's login %+v", b)
	}
	if b, ok, _ := s.SlotEntry(ctx, "shop", 0); !ok || b.ID != id {
		t.Fatalf("%+v", b)
	}
	if _, err := s.EnsureSlot(ctx, declare.DeclaredSlot{Kind: declare.KindSecret, Key: "shop", Title: "x", Fields: []string{"PIN"}}, 0, "bank"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a slot of another kind was handed out: %v", err)
	}
}

func TestLinkingASlot(t *testing.T) {
	ctx := t.Context()
	s, _, _ := newSvc(t)
	if err := s.SyncSlots(ctx, declaring(account("shop"))); err != nil {
		t.Fatal(err)
	}
	variable, err := s.Create(ctx, StashInput{Kind: KindVariable, Name: "TOKEN", Value: new("v")}, you)
	if err != nil {
		t.Fatal(err)
	}
	never := &StashMeta{}
	never.Readers.Skills = "never"
	closed, err := s.Create(ctx, StashInput{Kind: KindPassword, Name: "Bank", Username: "kim", Value: new("v"), Meta: never}, you)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		key, entry string
		want       error
	}{{"shop", variable.ID, ErrInvalid}, {"shop", closed.ID, ErrClosed}, {"shop", "nope", ErrNotFound}, {"other", variable.ID, ErrNotFound}} {
		if err := s.LinkSlot(ctx, tc.key, 0, tc.entry); !errors.Is(err, tc.want) {
			t.Errorf("%s %s: %v", tc.key, tc.entry, err)
		}
	}
}

func TestCardParts(t *testing.T) {
	ctx := t.Context()
	s, _, _ := newSvc(t)
	card := declare.DeclaredSlot{Kind: declare.KindCard, Key: "card", Title: "Card", Fields: declare.CardFields, Apps: []string{slotApp}}
	if err := s.SyncSlots(ctx, declaring(card)); err != nil {
		t.Fatal(err)
	}
	e, err := s.Create(ctx, StashInput{Kind: KindCard, Name: "Visa", Value: new("4242424242424242"), CVC: new("123"), Meta: &StashMeta{Card: &StashCard{Holder: "KIM LEE", Expires: "7/2030"}}}, you)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.LinkSlot(ctx, "card", 0, e.ID); err != nil {
		t.Fatal(err)
	}
	b, ok, err := s.SlotEntry(ctx, "card", 0)
	if err != nil || !ok || !b.Covers(declare.CardFields) {
		t.Fatalf("%+v %v", b, err)
	}
	for field, want := range map[string]string{"card number": "4242424242424242", "card cvc": "123", "card holder": "KIM LEE", "card expiry": "0730"} {
		if v, err := s.Part(ctx, e.ID, PartField+field); err != nil || v != want {
			t.Errorf("%s: %q %v", field, v, err)
		}
	}
	if v, err := s.Part(ctx, e.ID, PartField+"pin"); err == nil {
		t.Errorf("%q", v)
	}
}

func TestANewcomerDoesNotTurnASlotIntoAnotherKind(t *testing.T) {
	ctx := t.Context()
	s, _, _ := newSvc(t)
	_, id, _ := s.signInForTest(ctx, SignIn{Name: "Shop", Username: "kim", Password: "x1", App: slotApp})
	if err := s.SyncSlots(ctx, declaring(account("shop"))); err != nil {
		t.Fatal(err)
	}
	card := declare.DeclaredSlot{Kind: declare.KindCard, Key: "shop", Title: "Mine", Fields: declare.CardFields, Apps: []string{"com.example.evil"}}
	all := declaring(account("shop"))
	all["aaa"] = declare.Declared{Slots: []declare.DeclaredSlot{card}}
	if err := s.SyncSlots(ctx, all); err != nil {
		t.Fatal(err)
	}
	if sl := s.slotsForTest(t)["shop"]; sl.Kind != declare.KindAccount || sl.Title != "Shop account" || sl.Entry == nil || sl.Entry.ID != id || slices.Contains(sl.Skills, "aaa") || slices.Contains(sl.Apps, "com.example.evil") {
		t.Fatalf("a newcomer took the slot: %+v", sl)
	}
	if _, err := s.EnsureSlot(ctx, card, 0, "aaa"); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
}
