package wallet

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
)

const ikiPayload = "IKI|9440012345678|20261212T081500Z|5f3a9c1e7b2d4a60"

func TestCodeValueIsDrawnNumberIsPrinted(t *testing.T) {
	ctx := context.Background()
	s, _ := newSvc(t)
	u, err := s.Upsert(ctx, agentOwner, keyedJSON(t, `{"key":"iki","kind":"card","title":"IKI","number":"9440012345678","codeValue":"`+ikiPayload+`","codeFormat":"qr","balance":"335","unit":"points","balanceValue":"€3.35"}`), agent)
	if err != nil {
		t.Fatal(err)
	}
	it := u.Item
	if it.Number != "9440012345678" || it.CodeValue != ikiPayload || it.BalanceValue != "€3.35" {
		t.Fatalf("%+v", it)
	}
	drawn := WithCode(it).Code
	want := drawCode("qr", ikiPayload)
	if drawn == nil || want == nil || strings.Join(drawn.Modules, "") != strings.Join(want.Modules, "") {
		t.Fatal("the code does not encode codeValue")
	}
	if byNumber := drawCode("qr", it.Number); strings.Join(byNumber.Modules, "") == strings.Join(drawn.Modules, "") {
		t.Fatal("the code encodes the printed number")
	}

	again, err := s.Upsert(ctx, agentOwner, keyedJSON(t, `{"key":"iki","kind":"card","title":"IKI","balance":"400"}`), agent)
	if err != nil || again.Item.CodeValue != ikiPayload || again.Item.BalanceValue != "€3.35" || again.Item.Number != "9440012345678" {
		t.Fatalf("a refresh lost the code or the value: %+v %v", again.Item, err)
	}
	cleared, err := s.Upsert(ctx, agentOwner, keyedJSON(t, `{"key":"iki","kind":"card","title":"IKI","codeValue":"","balanceValue":""}`), agent)
	if err != nil || cleared.Item.CodeValue != "" || cleared.Item.BalanceValue != "" {
		t.Fatalf("%+v %v", cleared.Item, err)
	}
	if c := WithCode(cleared.Item).Code; c == nil || strings.Join(c.Modules, "") != strings.Join(drawCode("qr", "9440012345678").Modules, "") {
		t.Fatal("without codeValue the number is drawn")
	}
}

func TestCodeValueIsCheckedNotNumber(t *testing.T) {
	ctx := context.Background()
	s, _ := newSvc(t)
	if _, err := s.Create(ctx, WalletInput{Kind: KindCard, Title: "Shop", Number: "Card 12 34", CodeValue: "4006381333931", CodeFormat: "ean13"}, agent); err != nil {
		t.Fatalf("a printed number that is not EAN-13 is refused when codeValue is: %v", err)
	}
	secret := "4006381333932"
	_, err := s.Create(ctx, WalletInput{Kind: KindCard, Title: "Shop", Number: "4006381333931", CodeValue: secret, CodeFormat: "ean13"}, agent)
	if !errors.Is(err, ErrInvalid) || strings.Contains(err.Error(), secret) {
		t.Fatalf("a bad codeValue: %v", err)
	}
	long := strings.Repeat("x", maxCode+1)
	if _, err := s.Create(ctx, WalletInput{Kind: KindTicket, Title: "Train", Number: "A1", CodeValue: long}, agent); !errors.Is(err, ErrInvalid) || strings.Contains(err.Error(), long) {
		t.Fatalf("a codeValue over its cap is refused: %v", err)
	}
	for _, exact := range []string{"IKI|123\n456", "]d2\x1d0104006381333931\x1d10AB  12\t"} {
		it, err := s.Create(ctx, WalletInput{Kind: KindTicket, Title: "Train", CodeValue: exact, CodeFormat: "qr"}, agent)
		if err != nil || it.CodeValue != exact {
			t.Fatalf("codeValue is kept byte for byte: %q %v", it.CodeValue, err)
		}
	}
}

func TestChangesStamp(t *testing.T) {
	ctx := context.Background()
	s, _ := newSvc(t)
	seen := map[string]bool{s.Changes().Stamp: true}
	step := func(name string, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		st := s.Changes().Stamp
		if seen[st] {
			t.Fatalf("%s did not change the stamp", name)
		}
		seen[st] = true
	}
	c, err := s.Upsert(ctx, agentOwner, card("c1"), agent)
	step("upsert", err)
	_, err = s.SetOffers(ctx, agentOwner, "c1", []Keyed{offer("o1", "Coffee")}, agent)
	step("offers", err)
	_, err = s.SetOffers(ctx, agentOwner, "c1", nil, agent)
	step("offers ended", err)
	step("status", s.SetStatus(ctx, c.Item.ID, "later"))
	step("tx", s.AddTx(ctx, c.Item.ID, WalletTx{What: "Bought"}))
	step("delete", s.Delete(ctx, c.Item.ID, agent))
	before := s.Changes().Stamp
	if _, err := s.List(ctx, KindCard, "", "", 0, false); err != nil || s.Changes().Stamp != before {
		t.Fatal("a read changed the stamp")
	}
	if other := New(s.st, s.now).Changes().Stamp; other == before {
		t.Fatal("a restart keeps the stamp")
	}
}

func TestUpsertNamesTheLatestWriter(t *testing.T) {
	ctx := context.Background()
	s, _ := newSvc(t)
	first, err := s.Upsert(ctx, agentOwner, card("c1"), agent)
	if err != nil || first.Item.By != agent {
		t.Fatalf("%+v %v", first.Item.By, err)
	}
	claude := WalletActor{Kind: "agent", Name: "Claude Code"}
	again, err := s.Upsert(ctx, agentOwner, card("c1"), claude)
	if err != nil || again.Item.By != claude {
		t.Fatalf("%+v %v", again.Item.By, err)
	}
	if got, _ := s.Get(ctx, first.Item.ID); got.By != claude {
		t.Fatalf("stored %+v", got.By)
	}
	if _, err := s.Update(ctx, first.Item.ID, WalletInput{Title: "Mine"}, WalletActor{Kind: "you"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Get(ctx, first.Item.ID); got.By != claude {
		t.Fatalf("the owner's edit changed who found it: %+v", got.By)
	}
}

func TestAPIChangesAndCodeValue(t *testing.T) {
	e := apitest.New(t)
	s := New(e.Store, time.Now)
	Register(e.API, s, Auth{})
	e.Start()
	e.Owner()
	c, before := e.Do(http.MethodGet, "/api/v1/wallet/changes", "")
	if c != 200 || !strings.Contains(before, `"stamp"`) {
		t.Fatal(c, before)
	}
	c, b := e.Do(http.MethodPost, "/api/v1/wallet/items", `{"kind":"card","title":"IKI","number":"9440012345678","codeValue":"`+ikiPayload+`","codeFormat":"qr","balanceValue":"€3.35","data":{}}`)
	if c != 200 || !strings.Contains(b, `"codeValue":"`+ikiPayload) || !strings.Contains(b, `"balanceValue":"€3.35"`) || !strings.Contains(b, `"modules"`) {
		t.Fatal(c, b)
	}
	if _, after := e.Do(http.MethodGet, "/api/v1/wallet/changes", ""); after == before {
		t.Fatal("the stamp did not change")
	}
}
