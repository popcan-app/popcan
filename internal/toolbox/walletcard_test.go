package toolbox_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/toolbox"
)

type walletCardData struct {
	Items []struct {
		Kind, Title, Number, Headline string
		Code                          *struct{ Bars []int }
		Fields                        []struct{ Label, Value string }
		InPopcan                      bool
	}
	Total, ReadAt int64
	Saved, Link   string
	Next          string
}

func walletCard(t *testing.T, res toolbox.Result) walletCardData {
	t.Helper()
	var out walletCardData
	if res.Card == nil || res.Card.Name != "wallet" || json.Unmarshal(res.Card.Data, &out) != nil || out.ReadAt == 0 {
		t.Fatalf("%+v", res.Card)
	}
	return out
}

func TestWalletCardDrawsALoyaltyCode(t *testing.T) {
	t.Parallel()
	box, _ := walletSetup(t)
	c := walletAgent("wallet.read", "wallet.write")
	res, err := box.Call(toolbox.WithOrigin(t.Context(), "https://phone.example"), c, "wallet_upsert",
		json.RawMessage(`{"key":"iki","kind":"card","title":"IKI","number":"4006381333931","codeFormat":"ean13","balance":"335","unit":"pts"}`))
	if err != nil {
		t.Fatal(err)
	}
	got := walletCard(t, res)
	if got.Saved != "added" || len(got.Items) != 1 || got.Items[0].Number != "4006381333931" || got.Items[0].Code == nil || len(got.Items[0].Code.Bars) == 0 || got.Items[0].InPopcan ||
		!strings.HasPrefix(got.Link, "https://phone.example/wallet?item=wal_") {
		t.Fatalf("%+v", got)
	}
	if !strings.Contains(res.Text, `"number":"4006381333931"`) {
		t.Fatal("the text answer lost something", res.Text)
	}
}

// A ticket or a coupon opens with a tap in Popcan, and its maker may have repeated the code in other words.
func TestWalletCardLeavesCodesInPopcan(t *testing.T) {
	t.Parallel()
	box, _ := walletSetup(t)
	c := walletAgent("wallet.read", "wallet.write")
	for kind, code := range map[string]string{"ticket": "QX 471-902", "order": "QX 471-902", "giftcard": "QX 471-902", "promo": "QX 471-902", "pass": "QX 471-902"} {
		body := fmt.Sprintf(`{"key":"k-%s-qx471902","kind":%q,"title":"Show qx471902","subtitle":"Row 4","number":%q,"codeValue":"PAYLOAD-77","codeFormat":"qr",
			"data":{"headline":"Code QX-471-902","note":"use payload 77","fields":[{"label":"Entry","value":"QX471902"},{"label":"PIN","value":"1234"},{"label":"Booking code","value":"ZK81PQ"},{"label":"Seat","value":"12"}]}}`, kind, kind, code)
		for _, args := range [][2]string{{"wallet_upsert", body}, {"wallet_list", `{"kind":"` + kind + `"}`}} {
			res, err := box.Call(t.Context(), c, args[0], json.RawMessage(args[1]))
			if err != nil {
				t.Fatal(kind, err)
			}
			got := walletCard(t, res).Items[0]
			if !got.InPopcan || got.Number != "" || got.Code != nil {
				t.Errorf("%s: %+v", kind, got)
			}
			flat := strings.ToLower(strings.NewReplacer(" ", "", "-", "").Replace(string(res.Card.Data)))
			for _, leak := range []string{"471902", "payload77", "1234", "zk81pq"} {
				if strings.Contains(flat, leak) {
					t.Errorf("%s by %s: %s is in the card: %s", kind, args[0], leak, res.Card.Data)
				}
			}
			if !strings.Contains(string(res.Card.Data), "Seat") {
				t.Errorf("%s lost an ordinary field", kind)
			}
		}
	}
}

func TestWalletCardOfAnEmptyAndALongList(t *testing.T) {
	t.Parallel()
	box, _ := walletSetup(t)
	c := walletAgent("wallet.read", "wallet.write")
	res, err := box.Call(t.Context(), c, "wallet_list", json.RawMessage(`{"kind":"order"}`))
	if err != nil || len(walletCard(t, res).Items) != 0 {
		t.Fatal(err)
	}
	long := strings.Repeat("م", 60)
	for i := range 20 {
		body := fmt.Sprintf(`{"key":"o%d","kind":"order","title":%q,"data":{"steps":[%q,%q]}}`, i, long, long, long)
		if _, err := box.Call(t.Context(), c, "wallet_upsert", json.RawMessage(body)); err != nil {
			t.Fatal(err)
		}
	}
	res, err = box.Call(t.Context(), c, "wallet_list", json.RawMessage(`{"kind":"order"}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := walletCard(t, res); len(got.Items) != 20 || got.Total != 20 {
		t.Fatalf("%d of %d", len(got.Items), got.Total)
	}
	first, err := box.Call(t.Context(), c, "wallet_list", json.RawMessage(`{"kind":"order","limit":15}`))
	if err != nil {
		t.Fatal(err)
	}
	got := walletCard(t, first)
	if len(got.Items) != 15 || got.Next == "" || !strings.Contains(first.Text, got.Next) {
		t.Fatal("a client that gives its model only the data cannot read on", got.Next)
	}
}
