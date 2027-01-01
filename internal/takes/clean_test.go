package takes

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

var ran = time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)

func answer(t *testing.T, name string, v any) Take {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return Take{Format: Format, Ref: "a#b", On: "2026-12-05", Now: []int64{ran.UnixNano()}, Params: json.RawMessage(`{}`), Calls: []Call{{Kind: kindCall, Name: name, Result: b}}}
}

func cleanText(t *testing.T, c *Cleaner, s string) string {
	t.Helper()
	got, _, err := c.Clean(answer(t, "ai.text", s))
	if err != nil {
		t.Fatal(err)
	}
	var out string
	if err := json.Unmarshal(got.Calls[0].Result, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestNothingPersonalSurvives(t *testing.T) {
	t.Parallel()
	for name, text := range map[string]string{
		"name": "Anna Berg", "name in capitals": "ANNA BERG", "other letters": "Анна Берг", "accents": "Zoë Müller", "chinese": "王小明",
		"mail": "anna.berg@mail.example", "phone abroad": "+49 171 5550199", "phone": "0171 5550199", "phone in groups": "(030) 12 34 56 78", "card": "4539 1488 0343 6467",
		"account": "DE44 5001 0517 5407 3249 31", "amount": "1.284,50", "small amount": "8.40", "amount in words of a site": "€49,95", "order": "SW-7741902", "id": "6f1ed002-ab5b-4c1e-9f0c-0242ac120002",
		"token": "Zk3kd82mdkslq0", "year": "1987", "pin": "4711", "address of a computer": "10.0.13.77", "address of a site": "https://anna-berg.de/me?id=88123407", "escaped": "M%C3%BCller", "script": `M\u00fcller`,
		"iso": "1987-03-14", "iso with time": "1987-03-14T08:15:00.123Z", "tight": "19870314", "german": "14.03.1987", "british": "14/03/1987", "american": "03/14/1987",
		"words": "14 March 1987", "american words": "March 14, 1987", "german words": "14. März 1987", "russian words": "14 марта 1987", "short year": "14.03.87",
		"near": "2026-12-20", "seconds": "1766221200", "in mail": "Sat, 20 Dec 2025 10:00:00 GMT",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for range 20 {
				c := NewCleaner(map[string]string{"index.ts": `const a = "Total due"`}, nil)
				got := cleanText(t, c, "x "+text+" x")
				if strings.Contains(strings.ToLower(got), strings.ToLower(text)) {
					t.Fatalf("%q is still in %q", text, got)
				}
				again := cleanText(t, c, "x "+text+" x")
				if got != again {
					t.Fatalf("%q became %q and then %q", text, got, again)
				}
			}
		})
	}
}

func TestDatesKeepTheirForm(t *testing.T) {
	t.Parallel()
	for _, layout := range []string{
		"2006-01-02", "2006-01-02T15:04:05Z07:00", "20060102", "20060102T150405", "02.01.2006", "02/01/2006", "2 January 2006", "January 2, 2006", "Jan 2 2006", "2006/01/02",
	} {
		for _, at := range []time.Time{ran.AddDate(0, 0, 15), ran.AddDate(0, 0, -5), ran.AddDate(-39, 3, 9), ran.AddDate(2, 0, 20)} {
			c := NewCleaner(nil, nil)
			from := at.Format(layout)
			got := cleanText(t, c, "x: "+from)
			to, err := time.Parse(layout, got[3:])
			if err != nil {
				t.Fatalf("%q became %q", from, got)
			}
			moved := to.Sub(at).Round(24 * time.Hour)
			if near := at.Sub(ran).Abs() < nearDays*24*time.Hour; near && moved != time.Duration(c.moves.days)*24*time.Hour {
				t.Errorf("%q near the run moved by %s", from, moved)
			}
			if to.Format("0102") == at.Format("0102") {
				t.Errorf("%q kept its day in %q", from, got)
			}
			if at.Before(ran) != to.Before(ran.AddDate(0, 0, c.moves.days)) {
				t.Errorf("%q is on the other side of the run in %q", from, got)
			}
		}
	}
	c := NewCleaner(map[string]string{"index.ts": "x.createdAt"}, nil)
	got, _, err := c.Clean(answer(t, "traffic.json", map[string]any{"createdAt": ran.Add(-time.Hour).UnixMilli(), "when": "06/12/2026", "other": "12/25/2026"}))
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		CreatedAt int64
	}
	if err := json.Unmarshal(got.Calls[0].Result, &out); err != nil || out.CreatedAt != ran.Add(-time.Hour).AddDate(0, 0, c.moves.days).UnixMilli() || got.Now[0] != ran.AddDate(0, 0, c.moves.days).UnixNano() {
		t.Fatalf("%s %v", got.Calls[0].Result, err)
	}
	if !c.moves.monthFirst {
		t.Error("a date like 12/25 did not say that months come first")
	}
}

func TestOneWordHasOneStandIn(t *testing.T) {
	t.Parallel()
	c := NewCleaner(nil, nil)
	a := cleanText(t, c, "Saigon Kitchen")
	b := cleanText(t, c, "from SAIGON, card 4539 1488 0343 6467")
	d := cleanText(t, c, "saigon ending in 6467")
	word, _, _ := strings.Cut(a, " ")
	if !strings.Contains(b, strings.ToUpper(word)) || !strings.HasPrefix(d, strings.ToLower(word)) || b[len(b)-4:] != d[len(d)-4:] {
		t.Fatalf("%q %q %q", a, b, d)
	}
}

func TestWhatStandsInTheCodeStays(t *testing.T) {
	t.Parallel()
	code := map[string]string{
		"index.ts": "// Anna\n/* Berg */ const hosts = [\"api.shop.example\", '*.cdn.example']\n" +
			"const m = text.match(/^Order (?:no\\.|number) (\\d+)$/m); const n = text.match(/(?<=Total )sum/)\n" +
			"const states = { in_transit: `On ${x} way` }; if (a / 2 > b / 3) f(1299)\n",
		"parse.test.ts":        `expect(a).toBe("Weber")`,
		"fixtures/screen.json": `{"text":"Lehmann"}`,
	}
	c := NewCleaner(code, []string{"Bella Napoli"})
	for _, s := range []string{"api.shop.example", "in_transit", "On ", " way", "sum", "1299", "a.cdn.example"[1:], "GET "} {
		if got := cleanText(t, c, s); got != s {
			t.Errorf("%q became %q", s, got)
		}
	}
	for _, s := range []string{"Order no. 77123", "Dear all,\norder number 77123\nbye"} {
		if got := cleanText(t, c, s); !strings.Contains(got, s[strings.Index(strings.ToLower(s), "order"):strings.Index(s, "77123")]) || strings.Contains(got, "77123") {
			t.Errorf("%q became %q", s, got)
		}
	}
	for _, s := range []string{"Anna", "Berg", "Weber", "Lehmann", "Order no. 77123"} {
		if got := cleanText(t, c, s); got == s {
			t.Errorf("%q stayed", s)
		}
	}
	got, stayed, err := c.Clean(answer(t, "devices.tree", map[string]any{
		"text": "At Bella Napoli, 12 pieces", "class": "android.widget.TextView", "resource": "com.a:id/title", "bounds": []int{0, 120, 1080, 260}, "children": []any{map[string]any{"text": "Order no. 5"}},
	}))
	if err != nil {
		t.Fatal(err)
	}
	if want := `["12","5","Bella Napoli","android.widget.TextView","com.a:id/title"]`; func() string { b, _ := json.Marshal(stayed); return string(b) }() != want {
		t.Errorf("stayed %q", stayed)
	}
	if !strings.Contains(string(got.Calls[0].Result), "[0,120,1080,260]") {
		t.Errorf("%s", got.Calls[0].Result)
	}
}

func TestNumbersOfCardsAndAccountsAreNeverReal(t *testing.T) {
	t.Parallel()
	for range 300 {
		c := NewCleaner(nil, nil)
		got := cleanText(t, c, "4539 1488 0343 6467 and DE44 5001 0517 5407 3249 31, call +49 171 5550199, mail a@b.de")
		if finds := FindPrivate(map[string]string{"a.txt": got}, nil); len(finds) > 0 {
			t.Fatalf("%q: %+v", got, finds)
		}
	}
}

func TestPicturesAreCutOut(t *testing.T) {
	t.Parallel()
	c := NewCleaner(nil, nil)
	got, _, err := c.Clean(answer(t, "devices.screenshot", map[string]any{"mime": "image/png", "base64": strings.Repeat("iVBORw0KGgo", 100)}))
	if err != nil || string(got.Calls[0].Result) != `{"base64":"`+onePixel+`","mime":"image/png"}` {
		t.Fatalf("%s %v", got.Calls[0].Result, err)
	}
}

func TestATakeHoldsNoDatabaseAndNoArguments(t *testing.T) {
	t.Parallel()
	c := NewCleaner(nil, nil)
	got, _, err := c.Clean(Take{Ref: "a#b", On: "2026-12-05", Params: json.RawMessage(`{"q":"Anna"}`), Returns: json.RawMessage(`"Anna"`), Calls: []Call{
		{Kind: kindCall, Name: "db.query", Args: json.RawMessage(`["Anna"]`), Result: json.RawMessage(`{"rows":[["Anna"]]}`)},
		{Kind: kindCall, Name: "devices.text", Args: json.RawMessage(`[0,{"sha256":"a1b2c3"}]`), Result: json.RawMessage(`null`)},
		{Kind: kindCheck, Name: "Chat with Anna", Error: json.RawMessage(`{"text":"Anna is away"}`)},
	}})
	b, _ := json.Marshal(got)
	if err != nil || len(got.Calls) != 2 || strings.Contains(string(b), "Anna") || strings.Contains(string(b), "a1b2") || got.Returns != nil {
		t.Fatalf("%s %v", b, err)
	}
}

func TestFixturesAndTestsGetTheSameStandIns(t *testing.T) {
	t.Parallel()
	files := map[string]string{
		"fixtures/ui.json":   `{"class":"android.widget.TextView","text":"Little Saigon","children":[{"text":"€ 34,70"},{"text":"20 March 2024"}]}`,
		"fixtures/http.json": `{"GET https://api.shop.example/orders/77123":{"status":200,"body":"{\"name\":\"Anna Berg\"}"}}`,
		"fixture.json":       `{"sql":["insert into orders values ('Little Saigon', 3470)"]}`,
		"parse.test.ts":      "import { a } from \"./Saigon\"\ntest(\"reads Saigon\", () => { expect(shop).toBe('Little Saigon'); expect(n).toBe(77123); expect(x).toBe(\"Unseen 88999\"); expect(d).toBe(\"2024-03-20\"); expect(`${y} Berg`) })\n",
		"index.ts":           `const u = "https://api.shop.example/orders/"`,
	}
	c := NewCleaner(files, nil)
	out := c.Files(files)
	if len(out) != 4 {
		t.Fatalf("%d files", len(out))
	}
	all := fmt.Sprint(out)
	for _, s := range []string{"Little", "Anna", "Berg", "34,70", "77123", "20 March 2024", "2024-03-20"} {
		if strings.Contains(all, s) {
			t.Errorf("%q stayed", s)
		}
	}
	for file, keep := range map[string][]string{
		"fixtures/http.json": {"GET https://api.shop.example/orders/"},
		"fixture.json":       {"insert into orders values ('"},
		"parse.test.ts":      {`from "./Saigon"`, "Unseen 88999", "expect(shop).toBe('"},
	} {
		for _, s := range keep {
			if !strings.Contains(out[file], s) {
				t.Errorf("%s lost %q: %s", file, s, out[file])
			}
		}
	}
	var ui struct{ Text string }
	if err := json.Unmarshal([]byte(out["fixtures/ui.json"]), &ui); err != nil || !strings.Contains(out["parse.test.ts"], "'"+ui.Text+"'") || !strings.Contains(out["fixture.json"], "'"+ui.Text+"'") {
		t.Errorf("%q is not in the test: %s %s", ui.Text, out["parse.test.ts"], out["fixture.json"])
	}
}

func TestSameShape(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		a, b string
		same bool
	}{
		{`{"a":[{"n":1,"s":"x","ok":true,"z":null}]}`, `{"a":[{"n":7,"s":"y","ok":true,"z":null}]}`, true},
		{`[{"a":1}]`, `[]`, false},
		{`{"a":1}`, `{"b":1}`, false},
		{`{"a":1}`, `{"a":1,"b":2}`, false},
		{`{"a":"x"}`, `{"a":" "}`, false},
		{`{"a":"x"}`, `{"a":null}`, false},
		{`{"a":true}`, `{"a":false}`, false},
		{`{"a":3}`, `{"a":0}`, false},
		{`{"a":3}`, `{"a":"3"}`, false},
		{``, ``, true},
		{``, `null`, true},
		{`{`, `{`, false},
	} {
		if got := SameShape(json.RawMessage(c.a), json.RawMessage(c.b)); got != c.same {
			t.Errorf("%s and %s: %t", c.a, c.b, got)
		}
	}
	cl := NewCleaner(map[string]string{"index.ts": `return { from: "app", other: "screen" }`}, nil)
	if cl.SameShape(json.RawMessage(`{"from":"app"}`), json.RawMessage(`{"from":"screen"}`)) || !cl.SameShape(json.RawMessage(`{"from":"Anna"}`), json.RawMessage(`{"from":"Umek"}`)) {
		t.Error("an answer of the code itself may not change")
	}
}

func TestFindPrivate(t *testing.T) {
	t.Parallel()
	known := []Private{{"contact", "Anna Berg"}, {"contact", "+49 171 5550199"}, {"address", "Kastanienallee 12"}, {"contact", "Li"}}
	for text, want := range map[string]string{
		"write to me@shop.de": KindMail, "mail of app@popcan.internal": "", "a@example.com b@x.test icon@2x.png": "", "4539 1488 0343 6467": KindNumber, "4111 1111 1111 1111": "", "4539 1488 0343 6468": "",
		"DE44 5001 0517 5407 3249 31": KindNumber, "DE89 3704 0044 0532 0130 00": "", "+44 20 7946 0958": KindPattern, "+999 20 7946 0958": "",
		"for ANNA BERG": "contact", "Joanna Bergman": "", "0171/5550199": "contact", "in der Kastanienallee 12": "address", "Kastanienallee 123": "", "Li": "",
		`token = "ghp_0123456789abcdefghijklmnopqrstuvwxyzAB"`: KindSecret,
	} {
		finds := FindPrivate(map[string]string{"a.md": "\n" + text}, known)
		if want == "" && len(finds) > 0 || want != "" && (len(finds) == 0 || finds[0].Kind != want || finds[0].Line != 2 || finds[0].File != "a.md") {
			t.Errorf("%q: %+v", text, finds)
		}
		if want == KindSecret && (!finds[0].Secret || strings.Contains(finds[0].Text, "ghp_")) {
			t.Errorf("%+v", finds)
		}
	}
}

func FuzzClean(f *testing.F) {
	for _, s := range []string{"Anna, 14.03.1987, €1.284,50", `{"a":"x@y.de","b":[1234567890123]}`, "<a href='x'>&#65; %C3%A4</a>", "+49 (0) 171", "\xff\xfe 1/2/2026", "4539 1488 0343 6467"} {
		f.Add(s, "/a[bc]+(x) \\d/ `${a}`")
	}
	f.Fuzz(func(t *testing.T, s, code string) {
		if len(s) > 4<<10 || len(code) > 1<<10 {
			return
		}
		c := NewCleaner(map[string]string{"index.ts": code}, []string{s[:min(3, len(s))]})
		b, _ := json.Marshal(s)
		got, _, err := c.Clean(Take{On: "2026-12-05", Params: b, Calls: []Call{{Kind: kindCall, Name: "devices.tree", Result: b}}})
		if err != nil || !json.Valid(got.Params) || !json.Valid(got.Calls[0].Result) {
			t.Fatalf("%q %v", got.Params, err)
		}
		c.Files(map[string]string{"a.test.ts": code, "fixtures/a.json": s})
		FindPrivate(map[string]string{"a": s}, []Private{{"contact", code}})
	})
}

func TestNumbersInIdsOfViewsAreReplaced(t *testing.T) {
	t.Parallel()
	c := NewCleaner(map[string]string{"index.ts": `/:id\/chat_\d+$/.test(n.resource); by("com.a:id/slot_2024")`}, nil)
	for id, keep := range map[string]string{"com.a:id/chat_79161234567": "com.a:id/chat_999", "com.a:id/user_anna_berg_1987": "com.a:id/", "com.a:id/title_2": "com.a:id/title_2", "com.a:id/slot_2024": "com.a:id/slot_2024"} {
		got := c.view(id)
		if !strings.HasPrefix(got, keep) || len(got) != len(id) || keep != id && (got == id || strings.Contains(got, "anna") || strings.Contains(got, "1987")) {
			t.Errorf("%s became %s", id, got)
		}
		if again := c.view(id); again != got {
			t.Errorf("%s became %s and then %s", id, got, again)
		}
		if finds := FindPrivate(map[string]string{"a": `"` + got + `"`}, nil); len(finds) > 0 {
			t.Errorf("%s: %+v", got, finds)
		}
	}
	for text, want := range map[string]bool{`"com.a:id/chat_79161234567"`: true, "call 0171 23456789": true, "0171 55501234": false, "0999 23456789": false, "2026-0101 12345": false} {
		if finds := FindPrivate(map[string]string{"a": text}, nil); (len(finds) == 1) != want {
			t.Errorf("%s: %+v", text, finds)
		}
	}
}

func TestJSONInsideOfOtherTexts(t *testing.T) {
	t.Parallel()
	c := NewCleaner(map[string]string{"index.ts": `x.owner.name`}, nil)
	inner := `{"owner":{"name":"Anna Berg"},"since":"1987-03-14"}`
	page := cleanText(t, c, `<p>Anna</p><script>var a = `+inner+`;</script>`)
	token := cleanText(t, c, "Bearer "+base64.RawURLEncoding.EncodeToString([]byte(inner))+".c2lnbmF0dXJl")
	head, _, _ := strings.Cut(strings.TrimPrefix(token[strings.IndexByte(token, ' '):], " "), ".")
	b, err := base64.RawURLEncoding.DecodeString(head)
	if err != nil {
		t.Fatalf("%s: %v", token, err)
	}
	for _, s := range []string{page, string(b)} {
		if !strings.Contains(s, `"owner":{"name":"`) || strings.Contains(s, "Anna") || strings.Contains(s, "1987-03-14") {
			t.Errorf("%s", s)
		}
	}
	name := func(s string) string { _, s, _ = strings.Cut(s, `"name":"`); s, _, _ = strings.Cut(s, `"`); return s }
	if name(page) != name(string(b)) || strings.HasPrefix(head, "eyJ") {
		t.Errorf("%s\n%s", page, b)
	}
	got := Leaves(json.RawMessage(`{"class":"x.Y","body":"{\"a\":[{\"who\":\"Anna\",\"sum\":118,\"n\":4}]}","html":"<b title=\"Berg\">Weber</b>"}`))
	if want := []string{"118", "Anna", "Berg", "Weber"}; !slices.Equal(slices.Sorted(slices.Values(got)), want) {
		t.Errorf("%q", got)
	}
}

func TestStandInsOfTokensAreNoSecrets(t *testing.T) {
	t.Parallel()
	payload := base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"pat-77120","exp":1796500000}`))
	for _, token := range []string{"Zk9sd8fj3kdLs02mQxV7", "eyJhbGciOiJIUzI1NiJ9." + payload + ".sig9fQkk28sLwPq77xYz"} {
		c := NewCleaner(nil, nil)
		b, _ := json.Marshal(map[string]string{"access_token": cleanText(t, c, token), "authorization": cleanText(t, c, "Bearer "+token)})
		if finds := FindPrivate(map[string]string{"a": string(b)}, nil); len(finds) > 0 {
			t.Errorf("%s: %+v", b, finds)
		}
		if finds := FindPrivate(map[string]string{"a": `"access_token": "` + token + `"`}, nil); len(finds) == 0 {
			t.Errorf("%s is a secret", token)
		}
	}
}

func TestWhatIsKeptInsideOfAnAnswerStays(t *testing.T) {
	t.Parallel()
	c := NewCleaner(nil, []string{"118.5", "Anna Berg"})
	if got := cleanText(t, c, `{"id":118.5,"name":"Anna Berg","title":"Weber"}`); !strings.Contains(got, "118.5") || !strings.Contains(got, "Anna Berg") || strings.Contains(got, "Weber") {
		t.Error(got)
	}
}

func TestNumbersKeepWhatTheyHaveToDoWithEachOther(t *testing.T) {
	t.Parallel()
	code := map[string]string{"index.ts": `d.total - d.lines[0].amount`}
	for range 50 {
		c := NewCleaner(code, nil)
		got, stayed, err := c.Clean(answer(t, "appdata.query", map[string]any{
			"total": 124.75, "lines": []any{map[string]any{"amount": 41.25}, map[string]any{"amount": 83.50}}, "count": 103, "rows": make([]int, 103), "code": "4006381333931",
		}))
		if err != nil {
			t.Fatal(err)
		}
		var out struct {
			Total float64
			Lines []struct{ Amount float64 }
			Count int
			Code  string
		}
		if err := json.Unmarshal(got.Calls[0].Result, &out); err != nil {
			t.Fatal(err)
		}
		if out.Count != 103 || !slices.Contains(stayed, "103") || !gtin(out.Code) || out.Code == "4006381333931" {
			t.Fatalf("%+v %q", out, stayed)
		}
	}
	c := NewCleaner(code, nil)
	got, _, _ := c.Clean(answer(t, "appdata.query", map[string]any{"total": "124.75", "lines": []any{map[string]any{"amount": "41.25"}, map[string]any{"amount": "83.50"}}}))
	var out struct {
		Total string
		Lines []struct{ Amount string }
	}
	_ = json.Unmarshal(got.Calls[0].Result, &out)
	n := func(s string) int { v, _ := strconv.Atoi(digitsOf(s)); return v }
	if out.Total == "124.75" || n(out.Total) != n(out.Lines[0].Amount)+n(out.Lines[1].Amount) {
		t.Fatalf("%+v", out)
	}
}

func TestDaysStayInTheirMonthAndSeason(t *testing.T) {
	t.Parallel()
	for range 50 {
		c := NewCleaner(nil, nil)
		got := cleanText(t, c, "2026-12-01 2026-12-04 2026-11-28 1991-12-14 1979-06-17")
		now := ran.AddDate(0, 0, c.moves.days)
		var days []time.Time
		for f := range strings.FieldsSeq(got) {
			d, err := time.Parse(time.DateOnly, f)
			if err != nil {
				t.Fatal(got)
			}
			days = append(days, d)
		}
		if days[0].Month() != now.Month() || days[1].Month() != now.Month() || days[2].Month() == now.Month() {
			t.Fatalf("%s %s", now, got)
		}
		soon := func(d time.Time) bool {
			next := time.Date(now.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC)
			if next.Before(now.Truncate(24 * time.Hour)) {
				next = next.AddDate(1, 0, 0)
			}
			return next.Sub(now) < 31*24*time.Hour
		}
		if !soon(days[3]) || soon(days[4]) {
			t.Fatalf("%s %s", now, got)
		}
	}
}

func TestStandInsCanBeForgotten(t *testing.T) {
	t.Parallel()
	c := NewCleaner(nil, nil)
	first := cleanText(t, c, "Anna 14.03.1987 at berg.de")
	back := c.Save()
	second := cleanText(t, c, "Wolfgang")
	back()
	if cleanText(t, c, "Anna 14.03.1987 at berg.de") != first || cleanText(t, c, "Wolfgang") == second {
		t.Fatal("forgot too much or too little")
	}
}

func TestAFirstNameIsFoundHoweverTheContactWritesIt(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"marta", "Marta", "MARTA"} {
		for text, want := range map[string]int{"Ask Marta now": 1, "Ask MARTA now": 1, "const marta = 1": 0} {
			if got := NamePlaces(text, name); len(got) != want {
				t.Errorf("%s in %q: %v", name, text, got)
			}
		}
	}
}
