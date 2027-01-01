package toolbox_test

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/slots"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/traffic"
	"github.com/popcan-app/popcan/internal/work"
)

const shopApp = "com.greenleaf.example"

func shopList(n int, item func(i int) map[string]any) []any {
	out := make([]any, n)
	for i := range out {
		out[i] = item(i)
	}
	return out
}

func shopTraffic(add func(method, path string, body any)) {
	add("GET", "/v2/me/card", map[string]any{"card": map[string]any{"number": "9440001234567", "format": "ean13", "holder": "Kim Example", "tier": "gold", "accessToken": "GL-card-secret"}})
	add("GET", "/v2/me/balance", map[string]any{"balance": map[string]any{"points": 1240, "money": 12.4, "currency": "EUR", "expires": "2027-03-01"}})
	add("GET", "/v2/coupons?store=12", map[string]any{"data": map[string]any{"coupons": shopList(40, func(i int) map[string]any {
		return map[string]any{"id": 7000 + i, "title": fmt.Sprintf("Coupon %d for coffee and cake", i), "active": i%3 == 0, "discountPercent": 10 + i, "validFrom": "2026-12-01", "validTo": "2027-01-31", "imageUrl": fmt.Sprintf("https://cdn.greenleaf.example/coupons/%d.png", i), "conditions": strings.Repeat("Valid in all stores. ", 12), "categories": []any{"coffee", "bakery"}}
	}), "total": 40}})
	add("GET", "/v2/offers/personal", map[string]any{"offers": shopList(25, func(i int) map[string]any {
		return map[string]any{"offerId": fmt.Sprintf("of_%d", i), "name": fmt.Sprintf("Offer %d", i), "pricePoints": i % 4 * 50, "activated": false, "description": strings.Repeat("Only for you. ", 20)}
	})})
	for page := range 6 {
		add("GET", fmt.Sprintf("/v2/orders?page=%d", page), map[string]any{"orders": shopList(53, func(i int) map[string]any {
			return map[string]any{"id": 90000 + page*100 + i, "number": fmt.Sprintf("GL-%d", 48000+i), "total": 20.5 + float64(i), "currency": "EUR", "createdAt": "2026-12-20T10:00:00Z", "store": map[string]any{"id": 12, "name": "Greenleaf Main Street", "address": "1 Main Street"}, "items": shopList(6, func(k int) map[string]any {
				return map[string]any{"sku": strconv.Itoa(5000 + k), "name": fmt.Sprintf("Product %d of the order", k), "quantity": 1 + k, "price": 1.25, "vatRate": 21}
			})}
		}), "page": page, "pages": 6})
	}
	for i := range 20 {
		add("GET", fmt.Sprintf("/v2/orders/%d", 90000+i), map[string]any{"order": map[string]any{"id": 90000 + i, "total": 20.5, "receipt": strings.Repeat("line of the receipt\n", 60), "items": shopList(12, func(k int) map[string]any {
			return map[string]any{"sku": strconv.Itoa(k), "name": "Product", "price": 1.25}
		})}})
	}
	for i := range 25 {
		add("GET", fmt.Sprintf("/static/banner-%d.png", i), nil)
		add("POST", "/v1/events", map[string]any{"ok": true})
	}
}

func shopScreen(title string) agenttools.UINode {
	win := agenttools.UINode{Class: "window", Package: shopApp, Text: title, Focused: true, Bounds: [4]int{0, 0, 1080, 2400}}
	for i := range 24 {
		y := 100 + i*90
		win.Children = append(win.Children, agenttools.UINode{Class: "android.view.ViewGroup", Clickable: true, Enabled: true, Bounds: [4]int{0, y, 1080, y + 90}, Children: []agenttools.UINode{
			{Class: "android.widget.TextView", Text: fmt.Sprintf("%s row %d", title, i), Resource: shopApp + ":id/row_title", Enabled: true, Bounds: [4]int{40, y, 800, y + 40}},
			{Class: "android.widget.TextView", Text: fmt.Sprintf("Valid until %d January", i+1), Resource: shopApp + ":id/row_subtitle", Enabled: true, Bounds: [4]int{40, y + 40, 800, y + 80}},
		}})
	}
	return agenttools.UINode{Class: "display", Children: []agenttools.UINode{win}}
}

type shop struct {
	t    *testing.T
	box  *toolbox.Box
	dev  *fake.Devices
	ring *ring
	work *work.Work
	id   map[string]uint64
}

func newShop(t *testing.T) *shop {
	t.Helper()
	m := slots.NewManager(nil, time.Now)
	m.DisplaysPresent([]int{0})
	ws := work.New(work.Options{Slots: m})
	s := &shop{t: t, dev: fake.New(), ring: &ring{Ring: traffic.NewRing(500), visible: true}, id: map[string]uint64{}}
	box, err := toolbox.Default(toolbox.Deps{Devices: gated{s.dev, ws}, Works: ws, Traffic: s.ring, Settle: settle{}})
	if err != nil {
		t.Fatal(err)
	}
	s.box = box
	s.work, _ = ws.Begin(work.KindChat, "agent:builtin", "chat", 0)
	t.Cleanup(func() { ws.End(s.work) })
	return s
}

func (s *shop) add(method, path string, body any) {
	ct := "application/json"
	b, err := json.Marshal(body)
	if err != nil {
		s.t.Fatal(err)
	}
	if body == nil {
		ct, b = "image/png", []byte("not a picture")
	}
	s.id[path] = s.ring.Add(traffic.Flow{Work: s.work.ID, Package: shopApp, Method: method, URL: "https://api.greenleaf.example" + path, Host: "api.greenleaf.example", Decrypted: true, Status: 200, RespHead: map[string]string{"Content-Type": ct}, RespBody: b, RespSize: int64(len(b))})
}

func (s *shop) say(tool, args string) string {
	s.t.Helper()
	out, err := text(s.t, s.box, work.With(s.t.Context(), s.work), owner, tool, args)
	if err != nil {
		s.t.Fatalf("%s %s: %v", tool, args, err)
	}
	return out
}

func (s *shop) has(out string, want ...string) {
	s.t.Helper()
	for _, w := range want {
		if !strings.Contains(out, w) {
			s.t.Errorf("%q missing:\n%s", w, out)
		}
	}
}

func TestOneSurveyNamesWhatAnAppTalksTo(t *testing.T) {
	t.Parallel()
	s := newShop(t)
	shopTraffic(s.add)
	out := s.say("traffic_list", `{}`)
	t.Logf("%d bytes\n%s", len(out), out)
	s.has(out, "GET api.greenleaf.example/v2/orders?page ×6 · f"+itoa(s.id["/v2/orders?page=5"]), "GET api.greenleaf.example/v2/orders/{id} ×20", "[53×{", `number: "GL-48000"`, "[40×{", "discountPercent: 10", "pricePoints: ", `"9440001234567"`, "points: 1240", "+25 static")
	if len(out) > 5000 || strings.Contains(out, "GL-card-secret") || strings.Contains(out, "banner") {
		t.Fatalf("%d bytes:\n%s", len(out), out)
	}
	if out := s.say("traffic_list", `{"host":"greenlaef"}`); !strings.Contains(out, "other hosts: api.greenleaf.example.") {
		t.Fatal(out)
	}
}

func TestAFlowIsReadAsItsShapeFirst(t *testing.T) {
	t.Parallel()
	s := newShop(t)
	shopTraffic(s.add)
	orders := itoa(s.id["/v2/orders?page=5"])
	out := s.say("traffic_get", `{"flow":`+orders+`}`)
	s.has(out, "orders: [53×{", "items: [6×{", `number: "GL-48000"`, "pages: 6", "$.items[0:3]")
	if len(out) > 2000 || strings.Contains(out, "GL-48001") {
		t.Fatalf("%d bytes:\n%s", len(out), out)
	}
	s.has(s.say("traffic_get", `{"flow":`+orders+`,"path":"$.orders[1].store"}`), `{"address":"1 Main Street","id":12,"name":"Greenleaf Main Street"}`)
	if out := s.say("traffic_get", `{"flow":`+orders+`,"path":"$.orders[3:30]"}`); !strings.Contains(out, "[27×{") || !strings.Contains(out, `"GL-48003"`) || len(out) > 2000 {
		t.Fatal(out)
	}
	s.has(s.say("traffic_get", `{"flow":`+orders+`,"format":"json","path":"$.orders[3:5]"}`), `"GL-48003"`, `"GL-48004"`)
	if asJSON := s.say("traffic_get", `{"flow":`+orders+`,"format":"json"}`); asJSON != out {
		t.Fatalf("format json without a path is not the shape: %d bytes\n%s", len(asJSON), asJSON)
	}
	s.has(s.say("traffic_get", `{"flow":`+orders+`,"format":"json","whole":true}`), "GL-48001", "in all: ask for a part")
	order := itoa(s.id["/v2/orders/90000"])
	s.has(s.say("traffic_get", `{"flow":`+order+`,"format":"json"}`), "items: [12×{", "whole: true everything")
	if all := s.say("traffic_get", `{"flow":`+order+`,"whole":true}`); strings.Count(all, `"sku"`) != 12 || strings.Contains(all, "cut") {
		t.Fatal(all)
	}
	card := s.say("traffic_get", `{"flow":`+itoa(s.id["/v2/me/card"])+`}`)
	s.has(card, `"number":"9440001234567"`)
	if strings.Contains(card, "GL-card-secret") {
		t.Fatal(card)
	}
	if card := s.say("traffic_get", `{"flow":`+itoa(s.id["/v2/me/card"])+`,"format":"json","path":"$.card.accessToken"}`); strings.Contains(card, "GL-card-secret") {
		t.Fatal(card)
	}
	if card := s.say("traffic_get", `{"flow":`+itoa(s.id["/v2/me/card"])+`,"format":"text"}`); strings.Contains(card, "GL-card-secret") || !strings.Contains(card, "9440001234567") {
		t.Fatal(card)
	}
	_, err := text(t, s.box, work.With(t.Context(), s.work), owner, "traffic_get", `{"flow":`+orders+`,"path":"$.orders[0].price"}`)
	if err == nil || !strings.Contains(err.Error(), "nearest: $.orders[0].items[0].price") {
		t.Fatal(err)
	}
}

func TestASketchOfAPageSaysHowToReadIt(t *testing.T) {
	t.Parallel()
	s := newShop(t)
	id := s.ring.Add(traffic.Flow{Work: s.work.ID, Package: shopApp, Method: "GET", URL: "https://greenleaf.example/faq", Host: "greenleaf.example", Decrypted: true, Status: 200, RespHead: map[string]string{"Content-Type": "text/html"}, RespBody: []byte("<title>Questions</title>" + strings.Repeat("<p>Answer</p>", 300))})
	s.has(s.say("traffic_get", `{"flow":`+itoa(id)+`}`), "Questions", "format text gives the body")
}

func TestASearchWithoutAMatchNamesWhatThereIs(t *testing.T) {
	t.Parallel()
	s := newShop(t)
	shopTraffic(s.add)
	for pattern, want := range map[string]string{
		`discountPercents`:          "$.data.coupons[0].discountPercent = 10",
		`\"points\":\\s*\"[0-9]+\"`: "$.balance.points = 1240",
		`loyaltyBalance`:            "$.balance",
		`cupons\\d+`:                "api.greenleaf.example/v2/coupons",
		`zebra`:                     "Hosts: api.greenleaf.example. traffic_list",
		`GL-card-secret`:            "no match in",
	} {
		out := s.say("traffic_grep", `{"pattern":"`+pattern+`"}`)
		s.has(out, "no match in", want)
		if len(out) > 1500 || strings.Contains(out, "accessToken") {
			t.Errorf("%s: %d bytes\n%s", pattern, len(out), out)
		}
	}
}

func TestASearchFindsTheNamesOfFields(t *testing.T) {
	t.Parallel()
	s := newShop(t)
	shopTraffic(s.add)
	for pattern, want := range map[string][]string{
		`\"active\"`:             {`$.data.coupons[0].active`},
		`discountPercent`:        {`$.data.coupons[0].discountPercent`},
		`\"active\": true`:       {`$.data.coupons[0].active`, `$.data.coupons[3].active`},
		`\"pricePoints\":\\s*50`: {`$.offers[1].pricePoints`, `$.offers[5].pricePoints`},
		`GL-4800[12]|number`:     {`$.orders[1].number`, `$.card.number`},
	} {
		out := s.say("traffic_grep", `{"pattern":"`+pattern+`","limit":20}`)
		s.has(out, want...)
		if strings.Contains(out, "no match") || strings.Count(out, "discountPercent") > 2 {
			t.Errorf("%s:\n%s", pattern, out)
		}
	}
	s.has(s.say("traffic_grep", `{"pattern":"\"active\": true","limit":2}`), "$.data.coupons[3].active")
}

func TestAnUnchangedScreenIsNotPrintedAgain(t *testing.T) {
	t.Parallel()
	s := newShop(t)
	same := func(args string, want bool) string {
		t.Helper()
		out := s.say("device_ui_tree", args)
		if strings.HasPrefix(out, "Nothing changed") != want {
			t.Fatalf("want unchanged %v:\n%.600s", want, out)
		}
		return out
	}
	s.dev.SetTree(shopScreen("Coupons"))
	out := s.say("device_tap", `{"x":5,"y":5,"observe":"full"}`)
	s.has(out, `button "Coupons row 23" "Valid until 24 January" @540,2215`)
	s.has(same(`{}`, true), "Pictures and drawn content are not in it")
	s.has(same(`{"full":true}`, false), "[0,100,1080,190] clickable")
	same(`{}`, true)

	moved := shopScreen("Coupons")
	moved.Children[0].Children[3].Bounds[1]++
	s.dev.SetTree(moved)
	same(`{}`, false)
	same(`{}`, true)

	off := shopScreen("Coupons")
	off.Children[0].Children[3].Enabled = false
	s.dev.SetTree(off)
	s.has(s.say("device_tap", `{"x":5,"y":5,"observe":"full"}`), "screen s1 as you last saw it", `+ button "Coupons row 3" "Valid until 4 January" disabled @540,415`)
	same(`{}`, true)

	s.dev.SetTree(shopScreen("Orders"))
	s.say("device_tap", `{"x":5,"y":5}`)
	same(`{}`, false)
	s.dev.SetTree(shopScreen("Coupons"))
	s.say("device_tap", `{"x":5,"y":5}`)
	same(`{}`, false)

	for _, mark := range []func(*agenttools.UINode){func(n *agenttools.UINode) { n.Moving = true }, func(n *agenttools.UINode) { n.Truncated = true }} {
		tree := shopScreen("Coupons")
		mark(&tree)
		s.dev.SetTree(tree)
		s.say("device_tap", `{"x":5,"y":5,"observe":"full"}`)
		same(`{}`, false)
		same(`{}`, false)
	}
}

func TestTheAnswersOfALongSearchStayShort(t *testing.T) {
	t.Parallel()
	s := newShop(t)
	screens := []string{"Card", "Shop", "Coupons", "Card", "Orders", "Order", "Shop", "Offers", "Card", "Coupons", "Offers", "Orders"}
	taps, trees := 0, 0
	shopTraffic(s.add)
	for i, title := range screens {
		s.dev.SetTree(shopScreen(title))
		s.add("POST", "/v1/events", map[string]any{"ok": true})
		taps += len(s.say("device_tap", `{"x":5,"y":5,"observe":"full"}`))
		if i%2 == 0 && i < 10 {
			trees += len(s.say("device_ui_tree", `{}`))
		}
	}
	list := len(s.say("traffic_list", `{}`))
	misses := 0
	for _, p := range []string{"couponActivate", "loyalty", "purchaseHistory"} {
		misses += len(s.say("traffic_grep", `{"pattern":"`+p+`"}`))
	}
	asked := func(how string) int {
		n := 0
		for _, g := range []struct{ path, at string }{
			{"/v2/me/card", ""},
			{"/v2/me/balance", ""},
			{"/v2/coupons?store=12", ""},
			{"/v2/coupons?store=12", "$.data.coupons[0:10]"},
			{"/v2/coupons?store=12", "$.data.coupons[0:20]"},
			{"/v2/offers/personal", ""},
			{"/v2/offers/personal", "$.offers[0:10]"},
			{"/v2/offers/personal", "$.offers[0]"},
			{"/v2/orders?page=0", ""},
			{"/v2/orders?page=1", ""},
			{"/v2/orders?page=5", ""},
			{"/v2/orders?page=5", "$.orders[0:5]"},
			{"/v2/orders?page=5", "$.orders[0]"},
			{"/v2/orders/90000", ""},
			{"/v2/orders/90001", ""},
			{"/v2/orders/90002", ""},
			{"/v2/orders?page=0", "$.orders[0:10]"},
		} {
			n += len(s.say("traffic_get", fmt.Sprintf(`{"flow":%d,"path":%q%s}`, s.id[g.path], g.at, how)))
		}
		return n
	}
	whole, short := asked(`,"format":"json","whole":true`), asked("")
	t.Logf("traffic_list %d, 3 misses %d, 17 reads as json %d, 17 reads by default %d, 12 taps with observe full %d, 5 trees after them %d", list, misses, whole, short, taps, trees)
	if short > whole/3 || trees > 1000 || taps > 15000 {
		t.Error("the answers grew")
	}
}
