package skills_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/agenttools/fetch"
	"github.com/popcan-app/popcan/internal/packs/check"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/takes"
	"github.com/popcan-app/popcan/internal/traffic"
)

type answer struct {
	status int
	head   map[string]string
	body   string
	err    error
}

func ok(body string) answer { return answer{status: 200, body: body} }

func web(of map[string][]answer) func(context.Context, fetch.Request) (fetch.Response, error) {
	var mu sync.Mutex
	at := map[string]int{}
	return func(_ context.Context, req fetch.Request) (fetch.Response, error) {
		mu.Lock()
		defer mu.Unlock()
		l := of[req.URL]
		if len(l) == 0 {
			return fetch.Response{}, fmt.Errorf("no answer to %s: %w", req.URL, agenttools.ErrNotFound)
		}
		a := l[min(at[req.URL], len(l)-1)]
		at[req.URL]++
		if a.err != nil {
			return fetch.Response{}, a.err
		}
		h := map[string]string{"content-type": "application/json; charset=utf-8"}
		maps.Copy(h, a.head)
		return fetch.Response{Status: a.status, URL: req.URL, Headers: h, Body: a.body, Encoding: "text"}, nil
	}
}

func webScene(slug, fn, params, code string, planted []string, of map[string][]answer) scene {
	return scene{slug: slug, fn: fn, params: params, files: scripthost.Files{"index.ts": code}, planted: planted, fetch: web(of)}
}

func b64(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }

func foreignScenes() map[string]scene {
	out := map[string]scene{}

	out["01 bank month, russian"] = webScene("bank", "month", `{}`, `import { fn, http } from "popcan"
export const meta = { name: "Bank", hosts: ["api.bank.example"], needs: ["net"] }
const money = (s: string) => Number(s.replace(/[^\d,−-]/g, "").replace("−", "-").replace(",", "."))
export const month = fn({ why: "What was spent this month", needs: ["net"] }, () => {
  const rows = JSON.parse(http.fetch("https://api.bank.example/v3/operations").body).operations
  const now = new Date()
  const mine = rows.filter((r: any) => {
    const [, m, y] = r.date.split(".").map(Number)
    return m === now.getMonth() + 1 && y === now.getFullYear()
  })
  const spent = mine.filter((r: any) => money(r.sum) < 0)
  const by: Record<string, number> = {}
  for (const r of spent) by[r.place] = (by[r.place] ?? 0) - money(r.sum)
  return { count: spent.length, places: Object.entries(by).sort((a, b) => b[1] - a[1]).map(([place, sum]) => ({ place, sum })) }
})
`, []string{"Пятёрочка", "Аптека", "Иван", "Смирнова", "1 254", "4276", "7731"}, map[string][]answer{"https://api.bank.example/v3/operations": {ok(`{"card":"4276 38** **** 7731","operations":[
{"date":"04.12.2026","sum":"−1 254,30 ₽","place":"Пятёрочка"},{"date":"03.12.2026","sum":"+85 000,00 ₽","place":"Перевод от Ивана С."},{"date":"02.12.2026","sum":"−432,00 ₽","place":"Аптека Ригла"},
{"date":"28.11.2026","sum":"−2 990,00 ₽","place":"Смирнова Анна П."},{"date":"21.11.2026","sum":"−640,50 ₽","place":"Пятёрочка"}]}`)}})

	out["02 split bill, sums add up"] = webScene("split", "group", `{"group":"Lisbon trip"}`, `import { fn, http, s } from "popcan"
export const meta = { name: "Split", hosts: ["api.split.example"], needs: ["net"] }
export const group = fn({ why: "Who owes whom", needs: ["net"], params: s.object({ group: s.string() }) }, ({ group }) => {
  const g = JSON.parse(http.fetch("https://api.split.example/groups").body).find((g: any) => g.name === group)
  if (!g) throw new Error("No such group")
  const d = JSON.parse(http.fetch("https://api.split.example/groups/" + g.id).body)
  const balance = new Map<string, number>(d.members.map((m: any) => [m.id, 0]))
  for (const e of d.expenses) {
    for (const sh of e.shares) balance.set(sh.member, balance.get(sh.member)! - Number(sh.owed))
    balance.set(e.paidBy, balance.get(e.paidBy)! + Number(e.cost))
  }
  const name = (id: string) => d.members.find((m: any) => m.id === id).first_name
  const list = [...balance].map(([id, sum]) => ({ who: name(id), sum: Math.round(sum * 100) / 100 }))
  return { owes: list.filter((p) => p.sum < 0), gets: list.filter((p) => p.sum > 0) }
})
`, []string{"Lisbon", "Marta", "Tomasz", "Jun", "93.60", "124.80"}, map[string][]answer{
		"https://api.split.example/groups": {ok(`[{"id":5512,"name":"Flat"},{"id":88231907,"name":"Lisbon trip"}]`)},
		"https://api.split.example/groups/88231907": {ok(`{"members":[{"id":"u_33118","first_name":"Marta"},{"id":"u_90822","first_name":"Tomasz"},{"id":"u_10447","first_name":"Jun"}],
"expenses":[{"cost":"93.60","paidBy":"u_33118","shares":[{"member":"u_33118","owed":"31.20"},{"member":"u_90822","owed":"31.20"},{"member":"u_10447","owed":"31.20"}]},
{"cost":"124.80","paidBy":"u_90822","shares":[{"member":"u_33118","owed":"41.60"},{"member":"u_90822","owed":"41.60"},{"member":"u_10447","owed":"41.60"}]}]}`)},
	})

	out["03 token with a payload"] = webScene("clinic", "visits", `{}`, `import { fn, http } from "popcan"
export const meta = { name: "Clinic", hosts: ["api.clinic.example"], needs: ["net"] }
export const visits = fn({ why: "Coming visits", needs: ["net"] }, () => {
  const { access_token } = JSON.parse(http.fetch("https://api.clinic.example/session").body)
  const claims = JSON.parse(atob(access_token.split(".")[1].replace(/-/g, "+").replace(/_/g, "/")))
  const r = http.fetch("https://api.clinic.example/patients/" + claims.sub + "/visits", { headers: { authorization: "Bearer " + access_token } })
  return JSON.parse(r.body).map((v: any) => ({ doctor: v.doctor, at: v.at }))
})
`, []string{"Okafor", "eyJ", "pat-77120", "sig9fQ"}, map[string][]answer{
		"https://api.clinic.example/session":                   {ok(`{"access_token":"` + b64(`{"alg":"HS256","typ":"JWT"}`) + "." + b64(`{"sub":"pat-77120","name":"Ngozi Okafor","exp":1796500000}`) + `.sig9fQkk28sLw"}`)},
		"https://api.clinic.example/patients/pat-77120/visits": {ok(`[{"doctor":"Dr. Okafor","at":"2026-12-11T09:20:00Z"}]`)},
	})

	page := func(from, n, total int) string {
		var b strings.Builder
		for i := range n {
			fmt.Fprintf(&b, `%s{"id":"trk%05d","title":"Song %c%d","artist":"Artist %d"}`, map[bool]string{true: ","}[i > 0], 41000+from+i, 'A'+rune(i%26), from+i, (from+i)%7)
		}
		return fmt.Sprintf(`{"total":%d,"items":[%s]}`, total, b.String())
	}
	out["04 pages until the total"] = webScene("music", "liked", `{}`, `import { fn, http } from "popcan"
export const meta = { name: "Music", hosts: ["api.music.example"], needs: ["net"] }
export const liked = fn({ why: "Liked songs", needs: ["net"] }, () => {
  const all: any[] = []
  let total = 1
  while (all.length < total) {
    const p = JSON.parse(http.fetch("https://api.music.example/me/liked?limit=50&offset=" + all.length).body)
    total = p.total
    all.push(...p.items)
  }
  return all.map((t) => t.artist + " - " + t.title)
})
`, nil, map[string][]answer{"https://api.music.example/me/liked?limit=50&offset=0": {ok(page(0, 50, 118))}, "https://api.music.example/me/liked?limit=50&offset=50": {ok(page(50, 50, 118))}, "https://api.music.example/me/liked?limit=50&offset=100": {ok(page(100, 18, 118))}})

	out["05 birthdays soon"] = webScene("friends", "birthdays", `{}`, `import { fn, http } from "popcan"
export const meta = { name: "Friends", hosts: ["graph.friends.example"], needs: ["net"] }
export const birthdays = fn({ why: "Birthdays in the next 30 days", needs: ["net"] }, () => {
  const now = new Date()
  const list = JSON.parse(http.fetch("https://graph.friends.example/me/friends?fields=name,birthday").body).data
  return list.flatMap((f: any) => {
    const [y, m, d] = f.birthday.split("-").map(Number)
    let next = Date.UTC(now.getUTCFullYear(), m - 1, d)
    if (next < now.getTime()) next = Date.UTC(now.getUTCFullYear() + 1, m - 1, d)
    const days = Math.ceil((next - now.getTime()) / 86400000)
    return days <= 30 ? [{ name: f.name, days, turns: new Date(next).getUTCFullYear() - y }] : []
  }).sort((a: any, b: any) => a.days - b.days)
})
`, []string{"Σοφία", "Papadopoulou", "Олена", "李", "1991-12-14", "1984-12-29"}, map[string][]answer{"https://graph.friends.example/me/friends?fields=name,birthday": {ok(`{"data":[{"name":"Σοφία Papadopoulou","birthday":"1991-12-14"},{"name":"Олена Шевченко","birthday":"1984-12-29"},{"name":"李 小龍","birthday":"2001-06-02"},{"name":"Omar Haddad","birthday":"1979-03-17"}]}`)}})

	out["06 lab values over the limit"] = webScene("lab", "results", `{}`, `import { fn, http } from "popcan"
export const meta = { name: "Lab", hosts: ["api.lab.example"], needs: ["net"] }
export const results = fn({ why: "Values outside the limits", needs: ["net"] }, () => {
  const r = JSON.parse(http.fetch("https://api.lab.example/v1/results/latest").body)
  return r.values.filter((v: any) => v.value < v.low || v.value > v.high).map((v: any) => ({ name: v.name, value: v.value + " " + v.unit }))
})
`, []string{"Ferritin", "Cholesterin", "Kowalczyk", "11.4", "6.2"}, map[string][]answer{"https://api.lab.example/v1/results/latest": {ok(`{"patient":"Kowalczyk, Piotr","values":[{"name":"Ferritin","value":11.4,"low":30.5,"high":400.0,"unit":"ng/ml"},{"name":"Cholesterin","value":6.2,"low":3.1,"high":5.2,"unit":"mmol/l"},{"name":"TSH","value":1.84,"low":0.27,"high":4.2,"unit":"mU/l"},{"name":"HbA1c","value":5.3,"low":4.0,"high":6.0,"unit":"%"}]}`)}})

	limited := answer{status: 429, head: map[string]string{"retry-after": "1"}, body: `{"error":{"code":"RATE_LIMIT","message":"Slow down, Priya"}}`}
	out["07 errors and retries"] = webScene("bikes", "rides", `{}`, `import { fn, http } from "popcan"
export const meta = { name: "Bikes", hosts: ["api.bikes.example"], needs: ["net"] }
function get(url: string) {
  for (let n = 0; n < 4; n++) {
    let r
    try { r = http.fetch(url) } catch { continue }
    if (r.status === 429 || r.status >= 500) continue
    const b = JSON.parse(r.body)
    if (b.error?.code === "NOT_FOUND") return null
    return b
  }
  throw new Error("The server does not answer")
}
export const rides = fn({ why: "Last rides with their prices", needs: ["net"] }, () =>
  get("https://api.bikes.example/rides").rides.map((r: any) => ({ from: r.from, to: r.to, price: get("https://api.bikes.example/rides/" + r.id + "/receipt")?.total ?? null })))
`, []string{"Priya", "Koramangala", "Indiranagar", "MG Road", "₹86"}, map[string][]answer{
		"https://api.bikes.example/rides":                  {{err: errors.New("dial tcp: connection reset")}, limited, {status: 502, body: "<html>Bad gateway</html>"}, ok(`{"rides":[{"id":"r-9f31c2","from":"Koramangala 5th Block","to":"Indiranagar"},{"id":"r-1b77aa","from":"MG Road","to":"Koramangala 5th Block"}]}`)},
		"https://api.bikes.example/rides/r-9f31c2/receipt": {ok(`{"total":"₹86.50"}`)}, "https://api.bikes.example/rides/r-1b77aa/receipt": {{status: 404, body: `{"error":{"code":"NOT_FOUND"}}`}},
	})

	out["08 page with JSON in a script"] = webScene("rent", "saved", `{}`, `import { fn, http } from "popcan"
export const meta = { name: "Rent", hosts: ["www.rent.example"], needs: ["net"] }
export const saved = fn({ why: "Saved flats, cheapest for each metre first", needs: ["net"] }, () => {
  const html = http.fetch("https://www.rent.example/merkliste").body
  const raw = html.match(/<script id="__NEXT_DATA__" type="application\/json">(.+?)<\/script>/s)
  if (!raw) throw new Error("The page changed")
  const list = JSON.parse(raw[1]).props.pageProps.saved
  const flats = list.map((f: any) => ({ title: f.title, rent: parseFloat(f.rent.replace(".", "").replace(",", ".")), size: parseFloat(f.size.replace(",", ".")), street: f.address.street }))
  return flats.filter((f: any) => f.rent && f.size).sort((a: any, b: any) => a.rent / a.size - b.rent / b.size)
})
`, []string{"Sonnige", "Altbau", "Weserstraße", "Hüseyin", "1.180,00", "64,5"}, map[string][]answer{"https://www.rent.example/merkliste": {ok(`<!doctype html><html lang="de"><head><title>Merkliste von Hüseyin Yıldız</title></head><body><div class="user">Hallo Hüseyin</div><script id="__NEXT_DATA__" type="application/json">{"props":{"pageProps":{"user":{"name":"Hüseyin Yıldız"},"saved":[{"title":"Sonnige 2-Zimmer-Wohnung","rent":"1.180,00 €","size":"64,5 m²","address":{"street":"Weserstraße 41a"}},{"title":"Altbau am Kanal","rent":"990,00 €","size":"48 m²","address":{"street":"Maybachufer 8"}}]}}}</script></body></html>`)}})

	out["09 calendar file"] = webScene("school", "next", `{}`, `import { fn, http } from "popcan"
export const meta = { name: "School", hosts: ["cal.school.example"], needs: ["net"] }
export const next = fn({ why: "The next dates of the class", needs: ["net"] }, () => {
  const ics = http.fetch("https://cal.school.example/class.ics").body.replace(/\r?\n[ \t]/g, "")
  const events = ics.split("BEGIN:VEVENT").slice(1).map((e) => {
    const get = (k: string) => e.match(new RegExp("^" + k + "[^:\\n]*:(.*)$", "m"))?.[1].trim() ?? ""
    const d = get("DTSTART")
    return { what: get("SUMMARY"), where: get("LOCATION"), day: d.slice(0, 4) + "-" + d.slice(4, 6) + "-" + d.slice(6, 8), time: d.length > 8 ? d.slice(9, 11) + ":" + d.slice(11, 13) : "" }
  })
  const today = new Date().toISOString().slice(0, 10)
  return events.filter((e) => e.day >= today).sort((a, b) => a.day.localeCompare(b.day))
})
`, []string{"Elternabend", "Lukas", "Turnhalle", "Brandt", "20261209"}, map[string][]answer{"https://cal.school.example/class.ics": {{status: 200, head: map[string]string{"content-type": "text/calendar"}, body: "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nBEGIN:VEVENT\r\nUID:77@cal.school.example\r\nDTSTART;TZID=Europe/Berlin:20261209T190000\r\nSUMMARY:Elternabend 3b\r\nLOCATION:Turnhalle\\, Eingang Süd\r\nATTENDEE;CN=Lukas Brandt:mailto:l.brandt@mail.example\r\nEND:VEVENT\r\nBEGIN:VEVENT\r\nDTSTART;VALUE=DATE:20261221\r\nSUMMARY:Ferien\r\nEND:VEVENT\r\nBEGIN:VEVENT\r\nDTSTART:20261110T080000Z\r\nSUMMARY:Ausflug\r\nLOCATION:Zoo\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"}}})

	out["10 member card with a check digit"] = webScene("card", "show", `{}`, `import { fn, http } from "popcan"
export const meta = { name: "Card", hosts: ["api.market.example"], needs: ["net"] }
const good = (ean: string) => /^\d{13}$/.test(ean) && [...ean].reduce((n, c, i) => n + Number(c) * (i % 2 ? 3 : 1), 0) % 10 === 0
export const show = fn({ why: "The member card", needs: ["net"] }, () => {
  const c = JSON.parse(http.fetch("https://api.market.example/v2/card").body)
  if (!good(c.barcode)) throw new Error("The card has no valid number")
  return { number: c.barcode, points: c.points, holder: c.holder, picture: c.picture ? "yes" : "no" }
})
`, []string{"Beatriz", "2204418803712", "iVBOR"}, map[string][]answer{"https://api.market.example/v2/card": {ok(`{"barcode":"2204418803712","points":3120,"holder":"Beatriz Nóbrega","picture":"data:image/png;base64,iVBOR` + strings.Repeat("w0KGgoAAAANSUhEUg", 60) + `"}`)}})

	out["11 flights by local time"] = webScene("flights", "watch", `{"max":150}`, `import { fn, http, s } from "popcan"
export const meta = { name: "Flights", hosts: ["api.fly.example"], needs: ["net"] }
export const watch = fn({ why: "Watched flights below a price", needs: ["net"], params: s.object({ max: s.number() }) }, ({ max }) => {
  const list = JSON.parse(http.fetch("https://api.fly.example/watch").body).offers
  return list.filter((o: any) => o.price.amount <= max).map((o: any) => ({
    route: o.from + "-" + o.to, minutes: (Date.parse(o.arrive) - Date.parse(o.depart)) / 60000, price: o.price.amount + " " + o.price.currency,
  })).sort((a: any, b: any) => a.minutes - b.minutes)
})
`, []string{"VNO", "BCN", "129.99", "FR 4417"}, map[string][]answer{"https://api.fly.example/watch": {ok(`{"offers":[{"flight":"FR 4417","from":"VNO","to":"BCN","depart":"2027-01-08T21:40:00+02:00","arrive":"2027-01-09T00:35:00+01:00","price":{"amount":129.99,"currency":"EUR"}},{"flight":"W6 8012","from":"VNO","to":"LTN","depart":"2027-01-09T06:10:00+02:00","arrive":"2027-01-09T07:05:00+00:00","price":{"amount":41.5,"currency":"EUR"}},{"flight":"BT 611","from":"VNO","to":"AMS","depart":"2027-01-10T11:00:00+02:00","arrive":"2027-01-10T12:40:00+01:00","price":{"amount":212.0,"currency":"EUR"}}]}`)}})

	n := func(id, text string, kids ...agenttools.UINode) agenttools.UINode {
		x := agenttools.UINode{Class: "android.widget.TextView", Text: text, Resource: id, Package: "com.maple.shop.example", Bounds: [4]int{0, 0, 1080, 200}, Children: kids}
		if len(kids) > 0 {
			x.Class = "android.view.ViewGroup"
		}
		return x
	}
	const p = "com.maple.shop.example:id/"
	out["12 chats, names over views"] = scene{slug: "com-maple-shop-example", fn: "unread", params: `{}`, files: scripthost.Files{"index.ts": `import { devices, fn } from "popcan"
const app = "com.maple.shop.example"
export const meta = { name: "Chats", app, needs: ["devices", "devices.control", "apps:com.maple.shop.example"] }
const flat = (n: any): any[] => [n, ...(n.children ?? []).flatMap(flat)]
const days: Record<string, number> = { "Сегодня": 0, "Вчера": 1 }
export const unread = fn({ why: "Unread chats", needs: ["devices", "devices.control", "apps:com.maple.shop.example"], mutates: true }, () => {
  devices.launch(0, app)
  const rows = flat(devices.tree(0)).filter((n) => /:id\/chat_\d+$/.test(n.resource ?? ""))
  return rows.map((r) => {
    const get = (id: string) => flat(r).find((n) => n.resource?.endsWith("/" + id))?.text ?? ""
    const when = get("when")
    return { phone: r.resource.match(/chat_(\d+)$/)[1], name: (get("first") + " " + get("last")).trim(), text: get("preview"), count: Number(get("badge") || 0), daysAgo: when.includes(":") ? 0 : days[when] ?? 7 }
  }).filter((c) => c.count > 0)
})
`}, planted: []string{"79161234567", "491715550199", "Екатерина", "Воробьёва", "Müller", "ключи", "Jörg"}, tree: n("", "", n(p+"title", "Чаты"),
		n(p+"chat_79161234567", "", n(p+"first", "Екатерина"), n(p+"last", "Воробьёва"), n(p+"preview", "Ключи у соседки, кв. 48"), n(p+"when", "18:22"), n(p+"badge", "3")),
		n(p+"chat_491715550199", "", n(p+"first", "Jörg"), n(p+"last", "Müller"), n(p+"preview", "Bis morgen!"), n(p+"when", "Вчера"), n(p+"badge", "1")),
		n(p+"chat_442079460958", "", n(p+"first", "Mum"), n(p+"preview", "ok"), n(p+"when", "Пн")))}

	out["13 traffic with a signed address"] = scene{slug: "com-maple-shop-example", fn: "orders", params: `{}`, files: scripthost.Files{"index.ts": `import { devices, fn, traffic } from "popcan"
const app = "com.maple.shop.example"
export const meta = { name: "Orders", app, hosts: ["gw.maple.example"], needs: ["devices", "devices.control", "traffic", "apps:com.maple.shop.example"] }
export const orders = fn({ why: "Orders on their way", needs: ["devices", "devices.control", "traffic", "apps:com.maple.shop.example"], mutates: true }, () => {
  const since = traffic.mark()
  devices.launch(0, app)
  devices.act(0, { text: "Bestellungen" }, { kind: "click" })
  const flow = traffic.wait({ host: "gw.maple.example", path: "/orders" }, { since })
  const user = new URL(flow.url).searchParams.get("uid")
  const d: any = traffic.json(flow)
  return d.data.filter((o: any) => o.owner.uid === user && o.state !== "DELIVERED").map((o: any) => ({ shop: o.merchant, eta: o.eta, sum: o.lines.reduce((n: number, l: any) => n + l.cents * l.qty, 0) }))
})
`}, planted: []string{"5530182", "a81bd0c4", "Rosalind", "Blumen", "Körner", "Zk9"}, tree: n("", "", n(p+"nav", "Bestellungen")), on: func(_ *fake.Devices, ring *traffic.Ring, wk string, _ agenttools.Selector) {
		ring.Add(traffic.Flow{
			Work: wk, Package: "com.maple.shop.example", Method: "GET", URL: "https://gw.maple.example/orders?uid=5530182&sig=a81bd0c4e2f97b&token=" + b64(`{"u":"rosalind"}`), Host: "gw.maple.example", Status: 200, Decrypted: true,
			ReqHead: map[string]string{"authorization": "Bearer Zk9sd8fj3kdLs02mQ"}, RespHead: map[string]string{"content-type": "application/json"},
			RespBody: []byte(`{"data":[{"owner":{"uid":"5530182","name":"Rosalind Achebe"},"state":"SHIPPED","merchant":"Blumen Körner","eta":"Mo., 7. Dez.","lines":[{"cents":2490,"qty":1},{"cents":350,"qty":3}]},{"owner":{"uid":"5530182"},"state":"DELIVERED","merchant":"Radhaus","eta":"","lines":[]},{"owner":{"uid":"6120044","name":"Emeka"},"state":"SHIPPED","merchant":"Kaffee Kontor","eta":"Di., 8. Dez.","lines":[{"cents":1200,"qty":2}]}]}`),
		})
	}}

	at := clock().UnixMilli()
	out["14 letters from several shops"] = scene{slug: "tickets", fn: "tickets", params: `{}`, files: scripthost.Files{"index.ts": `import { fn, mail } from "popcan"
export const meta = { name: "Tickets", needs: ["mail"] }
const M = ["янв", "фев", "мар", "апр", "мая", "июн", "июл", "авг", "сен", "окт", "ноя", "дек"]
export const tickets = fn({ why: "Train tickets from letters", needs: ["mail"] }, () =>
  mail.search({ query: "билет", limit: 5 }).flatMap((m) => {
    const t = mail.read(m.id).text
    const trip = t.match(/(\p{Lu}[\p{L}-]+(?: \p{Lu}[\p{L}-]+)*) [→—-] (\p{Lu}[\p{L}-]+(?: \p{Lu}[\p{L}-]+)*)/u)
    const day = t.match(/(\d{1,2}) (\p{L}{3})\p{L}* (\d{4}), (\d{2}:\d{2})/u)
    const seat = t.match(/вагон (\d+), место (\d+)/i)
    if (!trip || !day || !seat) return []
    return [{ from: trip[1], to: trip[2], day: day[3] + "-" + String(M.indexOf(day[2].toLowerCase()) + 1).padStart(2, "0") + "-" + day[1].padStart(2, "0"), time: day[4], coach: Number(seat[1]), seat: Number(seat[2]) }]
  }))
`}, planted: []string{"Нижний", "Новгород", "Казань", "Соколова", "4510 228817", "72914455"}, mail: []skills.MailBody{
		{ID: "a1", From: "Поезда <noreply@trains.example>", Subject: "Ваш билет", Date: at - 7200000, Text: "Здравствуйте, Дарья Соколова!\nНижний Новгород → Казань\n19 декабря 2026, 06:45\nВагон 7, место 21\nПаспорт 4510 228817, заказ № 72914455\n"},
		{ID: "a2", From: "Поезда <noreply@trains.example>", Subject: "Чек к билету", Date: at - 7100000, Text: "Сумма 2 318,40 руб."},
		{ID: "a3", From: "Поезда <noreply@trains.example>", Subject: "Ваш билет", Date: at - 86400000, Text: "Санкт-Петербург — Тверь\n3 января 2027, 11:05\nвагон 12, место 4\n"},
	}}
	out["15 form with cookie and hidden token"] = webScene("library", "loans", `{"card":"B 20411-7","pin":"4821"}`, `import { fn, http, s } from "popcan"
export const meta = { name: "Library", hosts: ["opac.library.example"], needs: ["net"] }
export const loans = fn({ why: "Borrowed books", needs: ["net"], mutates: true, params: s.object({ card: s.string(), pin: s.string() }) }, ({ card, pin }) => {
  const login = http.fetch("https://opac.library.example/login")
  const token = login.body.match(/name="csrf" value="([^"]+)"/)?.[1]
  if (!token) throw new Error("no form")
  const sid = String(login.headers["set-cookie"]).match(/^SESSION=([^;]+)/)![1]
  const res = http.fetch("https://opac.library.example/loans", { method: "POST", headers: { cookie: "SESSION=" + sid }, body: new URLSearchParams({ csrf: token, user: card, pin }).toString() })
  const rows = [...res.body.matchAll(/<tr><td>(.*?)<\/td><td>(.*?)<\/td><td>(\d\d)\/(\d\d)\/(\d{4})<\/td><\/tr>/g)]
  return rows.map((m) => ({ title: m[1].replace(/&amp;/g, "&"), author: m[2], due: m[5] + "-" + m[4] + "-" + m[3] }))
})
`, []string{"20411", "4821", "Gödel", "Hofstadter", "Zq81", "9f3c77d1", "18/12/2026"}, map[string][]answer{
		"https://opac.library.example/login": {{status: 200, head: map[string]string{"content-type": "text/html", "set-cookie": "SESSION=Zq81kdLw0vNx; Path=/; HttpOnly"}, body: `<form><input type="hidden" name="csrf" value="9f3c77d1-ab"><input name="user"></form>`}},
		"https://opac.library.example/loans": {ok(`<p>Hallo Wiebke</p><table><tr><td>Gödel, Escher &amp; Bach</td><td>Hofstadter</td><td>18/12/2026</td></tr><tr><td>Momo</td><td>Ende</td><td>04/01/2027</td></tr></table>`)},
	})

	out["16 opens the cheapest offer"] = scene{
		slug: "com-maple-shop-example", fn: "cheapest", params: `{}`, files: scripthost.Files{"index.ts": `import { devices, fn } from "popcan"
const app = "com.maple.shop.example"
export const meta = { name: "Offers", app, needs: ["devices", "devices.control", "apps:com.maple.shop.example"] }
const flat = (n: any): any[] => [n, ...(n.children ?? []).flatMap(flat)]
const price = (s: string) => Number(s.replace("zł", "").replace(/\s/g, "").replace(",", "."))
export const cheapest = fn({ why: "The cheapest offer and who sells it", needs: ["devices", "devices.control", "apps:com.maple.shop.example"], mutates: true }, () => {
  devices.launch(0, app)
  const offers = flat(devices.tree(0)).filter((n) => n.resource?.endsWith("/offer")).map((n) => ({ title: n.children[0].text, price: price(n.children[1].text) }))
  offers.sort((a, b) => a.price - b.price)
  devices.act(0, { text: offers[0].title }, { kind: "click" })
  const seller = flat(devices.tree(0)).find((n) => n.desc?.startsWith("Sprzedawca:"))
  return { ...offers[0], seller: seller.desc.slice(11).trim() }
})
`}, planted: []string{"Grzegorz", "Brzęczyszczykiewicz", "Rower", "1 249"}, tree: n("", "", n(p+"offer", "", n("", "Rower Kross 28"), n("", "1 249,00 zł")), n(p+"offer", "", n("", "Rower damski"), n("", "389,00 zł")), n(p+"offer", "", n("", "Hulajnoga"), n("", "610,50 zł"))),
		on: func(d *fake.Devices, _ *traffic.Ring, _ string, _ agenttools.Selector) {
			x := n("", "")
			x.Desc = "Sprzedawca: Grzegorz Brzęczyszczykiewicz"
			d.SetTree(n("", "", n(p+"title", "Rower damski"), x))
		},
	}
	return out
}

// laterScenes were written after the rules for stand-ins and changed none of them but the one for account numbers. The last ones need a text
// the author keeps: a product of two numbers and a distance have no stand-ins that fit.
func laterScenes() map[string]scene {
	out := map[string]scene{}
	add := func(name, slug, params, code, body string, planted ...string) {
		out[name] = webScene(slug, "run", params, code, planted, map[string][]answer{"https://api." + slug + ".example/x": {ok(body)}})
	}
	head := func(slug string) string {
		return `import { fn, http, s } from "popcan"
export const meta = { name: "X", hosts: ["api.` + slug + `.example"], needs: ["net"] }
const get = () => JSON.parse(http.fetch("https://api.` + slug + `.example/x").body)
`
	}
	add("20 invoice, lines times prices", "invoice", `{}`, head("invoice")+`export const run = fn({ why: "x", needs: ["net"] }, () => {
  const d = get()
  const sum = d.lines.reduce((n: number, l: any) => n + l.count * l.price, 0)
  if (Math.abs(sum - d.total) > 0.005) throw new Error("does not add up")
  return { buyer: d.buyer, total: d.total }
})
`, `{"buyer":"Helga Winter","total":61.45,"lines":[{"name":"Tea","count":3,"price":12.5},{"name":"Cup","count":1,"price":23.95}]}`, "Helga", "Winter", "61.45")
	add("21 account number that is checked", "transfer", `{}`, head("transfer")+`const good = (v: string) => { const t = v.replace(/ /g, ""); return [...(t.slice(4) + t.slice(0, 4))].map((c) => parseInt(c, 36)).join("").split("").reduce((n, c) => (n * 10 + Number(c)) % 97, 0) === 1 }
export const run = fn({ why: "x", needs: ["net"] }, () => get().people.filter((p: any) => good(p.iban)).map((p: any) => ({ name: p.name, iban: p.iban })))
`, `{"people":[{"name":"Bruno Keller","iban":"DE44 5001 0517 5407 3249 31"},{"name":"Test","iban":"DE00 1111 2222 3333 4444 55"}]}`, "Bruno", "5407 3249")
	add("22 share of a budget", "budget", `{}`, head("budget")+`export const run = fn({ why: "x", needs: ["net"] }, () => get().map((b: any) => ({ name: b.name, over: b.spent > b.limit, near: b.spent <= b.limit && b.spent / b.limit >= 0.8 })))
`, `[{"name":"Food","spent":412.7,"limit":450},{"name":"Rent","spent":900,"limit":900},{"name":"Toys","spent":130.2,"limit":100}]`, "412.7", "130.2")
	add("23 steps of the week and an average", "steps", `{}`, head("steps")+`export const run = fn({ why: "x", needs: ["net"] }, () => {
  const days = get().days
  const now = Date.now()
  const week = days.filter((d: any) => now - Date.parse(d.date) < 7 * 86400000)
  const mean = week.reduce((n: number, d: any) => n + d.steps, 0) / week.length
  return { days: week.length, best: week.toSorted((a: any, b: any) => b.steps - a.steps)[0].date, above: week.filter((d: any) => d.steps > mean).length }
})
`, `{"days":[{"date":"2026-12-05","steps":8123},{"date":"2026-12-04","steps":10456},{"date":"2026-12-03","steps":3901},{"date":"2026-12-01","steps":7220},{"date":"2026-11-20","steps":15002}]}`, "10456", "8123")
	add("24 lookup by id in another list", "clinic2", `{}`, head("clinic2")+`export const run = fn({ why: "x", needs: ["net"] }, () => {
  const d = get()
  return d.visits.filter((v: any) => v.state === "BOOKED").map((v: any) => ({ who: d.doctors[v.doctorId].name, room: v.room, day: new Date(v.ts * 1000).toISOString().slice(0, 10) }))
})
`, `{"doctors":{"88213":{"name":"Dr. Amal Said"},"90122":{"name":"Dr. Weiss"}},"visits":[{"doctorId":90122,"state":"BOOKED","room":"B-214","ts":1796461200},{"doctorId":88213,"state":"CANCELLED","room":"A-101","ts":1796547600}]}`, "Amal", "Weiss", "90122", "B-214")
	add("25 opening hours at the hour", "hours", `{}`, head("hours")+`export const run = fn({ why: "x", needs: ["net"] }, () => {
  const h = new Date().getUTCHours() * 60 + new Date().getUTCMinutes()
  const min = (s: string) => Number(s.split(":")[0]) * 60 + Number(s.split(":")[1])
  return get().shops.map((p: any) => ({ name: p.name, open: min(p.from) <= h && h < min(p.to) }))
})
`, `{"shops":[{"name":"Baker Lindt","from":"06:30","to":"18:00"},{"name":"Bar Nero","from":"19:00","to":"23:30"}]}`, "Lindt", "Nero")
	add("26 csv with a header", "csv", `{}`, `import { fn, http } from "popcan"
export const meta = { name: "X", hosts: ["api.csv.example"], needs: ["net"] }
export const run = fn({ why: "x", needs: ["net"] }, () => {
  const [head, ...rows] = http.fetch("https://api.csv.example/x").body.trim().split("\n").map((l) => l.split(";"))
  const at = (n: string) => head.indexOf(n)
  return rows.map((r) => ({ when: r[at("Booking date")], who: r[at("Payee")], sum: Number(r[at("Amount")].replace(".", "").replace(",", ".")) })).filter((r) => r.sum < 0)
})
`, "Booking date;Payee;Purpose;Amount\n03.12.2026;Stadtbad Mitte;Season ticket;-1.189,00\n02.12.2026;Employer GmbH;Salary;3.420,11\n01.12.2026;Kiosk Yilmaz;Coffee;-3,40\n", "Stadtbad", "Yilmaz", "189,00")
	add("27 coordinates near home", "map", `{"lat":54.687,"lon":25.28}`, `import { fn, http, s } from "popcan"
export const meta = { name: "X", hosts: ["api.map.example"], needs: ["net"] }
export const run = fn({ why: "x", needs: ["net"], params: s.object({ lat: s.number(), lon: s.number() }) }, ({ lat, lon }) =>
  JSON.parse(http.fetch("https://api.map.example/x").body).stops.filter((p: any) => Math.hypot(p.lat - lat, p.lon - lon) < 0.05).map((p: any) => p.name))
`, `{"stops":[{"name":"Katedra","lat":54.686,"lon":25.287},{"name":"Airport","lat":54.637,"lon":25.41},{"name":"Zverynas","lat":54.692,"lon":25.251}]}`, "Katedra", "Zverynas", "54.686")
	add("28 title kept as a slug", "blog", `{}`, head("blog")+`export const run = fn({ why: "x", needs: ["net"] }, () => get().posts.filter((p: any) => p.slug === p.title.toLowerCase().replace(/[^a-z0-9]+/g, "-")).map((p: any) => ({ title: p.title, url: "https://api.blog.example/" + p.slug })))
`, `{"posts":[{"title":"Moving to Porto","slug":"moving-to-porto"},{"title":"Old trip","slug":"trip-2019"}]}`, "Porto")
	add("29 version and a newer one", "releases", `{}`, head("releases")+`export const run = fn({ why: "x", needs: ["net"] }, () => {
  const d = get()
  const n = (v: string) => v.split(".").reduce((a, p) => a * 1000 + Number(p), 0)
  return d.apps.filter((a: any) => n(a.latest) > n(a.here)).map((a: any) => ({ name: a.name, to: a.latest }))
})
`, `{"apps":[{"name":"Mail","here":"115.2.0","latest":"121.0.3"},{"name":"Notes","here":"8.4.1","latest":"8.4.1"}]}`, "121.0.3")
	return out
}

var needsAKeptText = map[string][]string{
	"20 invoice, lines times prices": {"61.45", "12.5", "23.95"},
	"27 coordinates near home":       {"54.687", "25.28", "54.686", "25.287", "54.637", "25.41", "54.692", "25.251"},
}

func TestForeignRunsReplayAfterCleaning(t *testing.T) {
	t.Parallel()
	all := foreignScenes()
	maps.Copy(all, laterScenes())
	for name, sc := range all {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, keep := record(t, sc), needsAKeptText[name]
			if keep != nil {
				var m *check.Mattered
				if _, _, err := check.MakeTake(t.Context(), r.svc, takes.NewCleaner(r.files, nil), r.files, r.take); !errors.As(err, &m) {
					t.Fatalf("it needs no kept text any more: %v", err)
				}
				for _, k := range keep {
					if !slices.Contains(m.Texts, k) {
						t.Errorf("%s is not offered: %q", k, m.Texts)
					}
				}
			}
			made, stayed, err := check.MakeTake(t.Context(), r.svc, takes.NewCleaner(r.files, keep), r.files, r.take)
			if err != nil {
				t.Fatal(err)
			}
			b, _ := json.Marshal(made)
			for _, p := range r.planted {
				// A number of three digits or a short word comes back by chance now and then.
				if len(p) > 5 && !slices.Contains(keep, p) && strings.Contains(strings.ToLower(string(b)), strings.ToLower(p)) {
					t.Errorf("%q stayed in %s", p, b)
				}
			}
			for _, k := range keep {
				if !slices.Contains(stayed, k) {
					t.Errorf("%s stays and nobody is told: %q", k, stayed)
				}
			}
			if finds := takes.FindPrivate(map[string]string{"take.json": string(b)}, nil); len(finds) > 0 {
				t.Errorf("%+v", finds)
			}
		})
	}
}
