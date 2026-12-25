package signin

import (
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/declare"
	"github.com/popcan-app/popcan/internal/vault"
)

func (e env) slot(t *testing.T, d declare.DeclaredSlot) *Slot {
	t.Helper()
	if d.Apps == nil {
		d.Apps = []string{shop}
	}
	if err := e.stash.SyncSlots(t.Context(), map[string]declare.Declared{"shop": {Slots: []declare.DeclaredSlot{d}}}); err != nil {
		t.Fatal(err)
	}
	return &Slot{Key: d.Key, Title: d.Title, Card: d.Kind == declare.KindCard}
}

func TestASlotIsFilledByItsAnswer(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	if tk := e.ask(t, agentA, "login", "password"); tk.ID != "" {
		if _, err := e.Answer(ctx, tk.ID, tk.nonce, Answer{Values: map[string]string{"login": "other@example.com", "password": "other-secret"}, Save: true}); err != nil {
			t.Fatal(err)
		}
	}
	tk := e.ask(t, Caller{Key: "token:b", Reader: "mcp"}, "password")
	if tk.Status != StatusAnswered {
		t.Fatalf("the login is not in Stash: %+v", tk)
	}
	sl := e.slot(t, declare.DeclaredSlot{Kind: declare.KindAccount, Key: "shop", Title: "Shop account", Fields: []string{"login", "password"}})
	if err := e.stash.LinkSlot(ctx, "shop", 0, ""); err != nil {
		t.Fatal(err)
	}
	skill := Caller{Key: "skill:shop", Label: "Skill shop", Reader: "skills", Run: "run_1"}
	req := Request{App: shop, Fields: []string{"login", "password"}, Reason: "To read", Slot: sl}
	asked, err := e.Request(ctx, skill, req)
	if err != nil || asked.Status != StatusPending {
		t.Fatalf("an empty slot was filled from elsewhere in Stash: %+v %v", asked, err)
	}
	plain := req
	plain.Slot = nil
	if got, err := e.Request(ctx, skill, plain); err != nil || got.ID == asked.ID {
		t.Fatalf("a request without the slot joined the one with it: %+v %v", got, err)
	}
	done, err := e.Answer(ctx, asked.ID, asked.nonce, Answer{Values: both, Save: true})
	if err != nil || done.Status != StatusAnswered {
		t.Fatalf("%+v %v", done, err)
	}
	b, ok, err := e.stash.SlotEntry(ctx, "shop", 0)
	if err != nil || !ok || b.Username != "kim@example.com" {
		t.Fatalf("%+v %v", b, err)
	}
	skill.Run = "run_2"
	again, err := e.Request(ctx, skill, req)
	if err != nil || again.Status != StatusAnswered {
		t.Fatalf("%+v %v", again, err)
	}
	if _, err := e.Fill(ctx, skill, again.Reference, "password", nil, nil); err != nil || e.phone.typed[len(e.phone.typed)-1] != marked {
		t.Fatalf("%v %v", e.phone.typed, err)
	}
}

func TestACardComesOnlyFromItsSlot(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	sl := e.slot(t, declare.DeclaredSlot{Kind: declare.KindCard, Key: "card", Title: "Shop card", Fields: declare.CardFields})
	number, cvc := "4242424242424242", "123"
	meta := &vault.StashMeta{Card: &vault.StashCard{Holder: "KIM LEE", Expires: "07/30"}}
	entry, err := e.stash.Create(ctx, vault.StashInput{Kind: vault.KindCard, Name: "Visa", Value: &number, CVC: &cvc, Meta: meta, Apps: []string{shop}}, vault.StashActor{Kind: "you"})
	if err != nil {
		t.Fatal(err)
	}
	skill := Caller{Key: "skill:shop", Label: "Skill shop", Reader: "skills", Run: "run_1"}
	req := Request{App: shop, Fields: declare.CardFields, Reason: "To pay", Slot: sl}
	if _, err := e.Request(ctx, skill, req); err == nil || !strings.Contains(err.Error(), "has not chosen a card") {
		t.Fatalf("a card nobody chose: %v", err)
	}
	if err := e.stash.LinkSlot(ctx, "card", 0, entry.ID); err != nil {
		t.Fatal(err)
	}
	tk, err := e.Request(ctx, skill, req)
	if err != nil || tk.Status != StatusAnswered {
		t.Fatalf("%+v %v", tk, err)
	}
	for _, f := range declare.CardFields {
		if _, err := e.Fill(ctx, skill, tk.Reference, f, nil, nil); err != nil {
			t.Fatal(f, err)
		}
	}
	if got := strings.Join(e.phone.typed, " "); got != "123 0730 KIM LEE "+number {
		t.Fatal(got)
	}
	if got := string(e.d.Mask.Bytes([]byte("pan " + number))); strings.Contains(got, number) {
		t.Fatalf("the number is not masked: %s", got)
	}
}

func TestACardNumberIsMaskedHoweverItIsGrouped(t *testing.T) {
	e := newEnv(t)
	for typed, shown := range map[string][]string{
		"4242424242424242":    {"4242 4242 4242 4242", "4242-4242-4242-4242", "4242 4242 4242 4242"},
		"5555 5555 5555 4444": {"5555555555554444", "5555-5555-5555-4444"},
		"378282246310005":     {"3782 822463 10005"},
	} {
		e.d.Mask.Add(typed, e.d.Now().Add(MaskTTL))
		for _, s := range shown {
			if got := e.d.Mask.Text("card " + s + " saved"); strings.Contains(got, s) {
				t.Errorf("%s is readable as %s", typed, got)
			}
		}
	}
}

func TestTheCodeBelongsToTheLoginOfTheSlot(t *testing.T) {
	for name, c := range map[string]struct {
		seed *string
		want string
	}{
		"another account's code is not taken": {nil, StatusPending},
		"its own code is":                     {new("GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"), StatusAnswered},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			ctx := t.Context()
			sl := e.slot(t, declare.DeclaredSlot{Kind: declare.KindAccount, Key: "shop", Title: "Shop account", Fields: []string{"login", "password"}})
			you := vault.StashActor{Kind: "you"}
			in, err := e.stash.Create(ctx, vault.StashInput{Kind: vault.KindLogin, Name: "Mine", Username: "kim", Value: new(marked), Seed: c.seed, Access: vault.AccessAll}, you)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := e.stash.Create(ctx, vault.StashInput{Kind: vault.KindLogin, Name: "Other", Username: "bob", Seed: new("JBSWY3DPEHPK3PXP"), Apps: []string{shop}, Access: vault.AccessAll}, you); err != nil {
				t.Fatal(err)
			}
			if err := e.stash.LinkSlot(ctx, "shop", 0, in.ID); err != nil {
				t.Fatal(err)
			}
			tk, err := e.Request(ctx, Caller{Key: "skill:shop", Reader: "skills", Run: "run_1"}, Request{App: shop, Fields: []string{"login", "password", "code"}, Reason: "To read", Slot: sl})
			if err != nil || tk.Status != c.want || c.seed != nil && tk.sources[KindCode].Entry != in.ID {
				t.Fatalf("%+v %v", tk, err)
			}
		})
	}
}
