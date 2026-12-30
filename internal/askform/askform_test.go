package askform

import (
	"encoding/json"
	"strings"
	"testing"
)

var sample = []AskField{
	{Name: "size", Kind: KindSize, Options: OptionsOf("M", "L")},
	{Name: "day", Kind: KindDate},
	{Name: "to", Kind: KindAddress},
	{Name: "count", Kind: KindInteger, Min: new(float64(1)), Max: new(float64(5))},
	{Name: "price", Kind: KindNumber, Optional: true},
	{Name: "gift", Kind: KindBoolean, Optional: true},
	{Name: "note", Kind: KindText, Optional: true},
}

func TestClean(t *testing.T) {
	got, err := Clean(sample)
	if err != nil || len(got) != len(sample) || got[0].Label != "size" {
		t.Fatal(got, err)
	}
	many := make([]AskField, MaxFields+1)
	for i := range many {
		many[i] = AskField{Name: "f" + strings.Repeat("x", i), Kind: KindText}
	}
	for name, in := range map[string][]AskField{
		"none": nil, "too many": many,
		"repeat":             {{Name: "a", Kind: KindText}, {Name: "a", Kind: KindText}},
		"bad name":           {{Name: "a b", Kind: KindText}},
		"bad kind":           {{Name: "a", Kind: "html"}},
		"no options":         {{Name: "a", Kind: KindChoice}},
		"options on text":    {{Name: "a", Kind: KindText, Options: OptionsOf("x")}},
		"same options":       {{Name: "a", Kind: KindChoice, Options: OptionsOf("x", " x")}},
		"empty option":       {{Name: "a", Kind: KindChoice, Options: OptionsOf("x", " ")}},
		"min over max":       {{Name: "a", Kind: KindNumber, Min: new(float64(2)), Max: new(float64(1))}},
		"min on text":        {{Name: "a", Kind: KindText, Min: new(float64(2))}},
		"password by name":   {{Name: "userPassword", Kind: KindText}},
		"code by label":      {{Name: "a", Kind: KindText, Label: "The SMS code"}},
		"card by hint":       {{Name: "a", Kind: KindText, Hint: "Your card number"}},
		"cvv":                {{Name: "cvv", Kind: KindInteger}},
		"code in an option":  {{Name: "a", Kind: KindChoice, Options: OptionsOf("The SMS code", "Nothing")}},
		"password in a note": {{Name: "a", Kind: KindChoice, Options: []AskOption{{Label: "x", Note: "Type your password"}}}},
		"two best":           {{Name: "a", Kind: KindChoice, Options: []AskOption{{Label: "x", Best: true}, {Label: "y", Best: true}}}},
		"several of nothing": {{Name: "a", Kind: KindText, Several: true}},
		"the reserved name":  {{Name: Said, Kind: KindText}},
	} {
		if _, err := Clean(in); err == nil {
			t.Error(name)
		}
	}
}

func TestSecretLeavesPlainQuestions(t *testing.T) {
	for _, s := range []string{"Postal code", "Promo code", "Order number", "Shoe size", "Pickup point", "Passenger name", "Private address", "shippingAddress", "Signed by"} {
		if Secret(s) {
			t.Error(s)
		}
	}
	for _, s := range []string{"password", "pass_code", "apiKey", "PIN", "one-time code", "security code", "seed phrase", "Card number", "access token"} {
		if !Secret(s) {
			t.Error(s)
		}
	}
}

func TestDecode(t *testing.T) {
	got, err := Decode(sample, []byte(`{"size":"M","day":"2026-12-24","to":"1 Main St\nTown","count":2,"price":9.5,"gift":true,"note":""}`))
	if err != nil || string(got) != `{"count":2,"day":"2026-12-24","gift":true,"price":9.5,"size":"M","to":"1 Main St\nTown"}` {
		t.Fatal(string(got), err)
	}
	ok := func(change string, v any) []byte {
		m := map[string]any{"size": "M", "day": "2026-12-24", "to": "x", "count": 2}
		if v == nil {
			delete(m, change)
		} else {
			m[change] = v
		}
		b, _ := json.Marshal(m)
		return b
	}
	for name, raw := range map[string][]byte{
		"missing": ok("to", nil), "blank": ok("to", "  "), "unknown field": ok("admin", true), "not an option": ok("size", "XXL"),
		"bad date": ok("day", "2026-13-01"), "over max": ok("count", 6), "fraction": ok("count", 1.5), "text for a number": ok("count", "2"),
		"array": []byte(`[]`), "null": []byte(`null`), "two": append(ok("to", "x"), ok("to", "y")...), "empty": nil,
		"huge": []byte(`{"to":"` + strings.Repeat("x", MaxAnswer) + `"}`),
	} {
		if v, err := Decode(sample, raw); err == nil {
			t.Error(name, string(v))
		}
	}
}

func TestMissing(t *testing.T) {
	schema := `{"type":"object","required":["query","size","day","count","gift","address","password","deep","level","color"],"properties":{
		"query":{"type":"string","description":"What to look for"},"size":{"type":"string","enum":["M","L"]},"day":{"type":"string","format":"date"},
		"count":{"type":"integer","minimum":1},"gift":{"type":"boolean"},"address":{"type":"string","format":"address"},"password":{"type":"string"},
		"deep":{"type":"object"},"level":{"enum":[1,2]},"color":{"type":"string"},"extra":{"type":"string"}}}`
	fields, names, err := Missing(json.RawMessage(schema), json.RawMessage(`{"color":"red"}`))
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]string{}
	for _, f := range fields {
		kinds[f.Name] = f.Kind
	}
	want := map[string]string{"query": KindText, "size": KindSize, "day": KindDate, "count": KindInteger, "gift": KindBoolean, "address": KindAddress}
	if len(kinds) != len(want) || strings.Join(names, " ") != "deep level password" {
		t.Fatal(kinds, names)
	}
	for k, v := range want {
		if kinds[k] != v {
			t.Error(k, kinds[k])
		}
	}
}

func TestAmount(t *testing.T) {
	for in, want := range map[string]int64{"0": 0, "12": 12000, "12.3": 12300, "12.34": 12340, "0.005": 5, "999999999.999": 999999999999} {
		if got, ok := Amount(in); !ok || got != want {
			t.Error(in, got, ok)
		}
	}
	for _, in := range []string{"", "-1", "+1", "1,5", "1e3", ".5", "1.", "1.2345", "1234567890", " 1", "0x10", "NaN", "١٢"} {
		if v, ok := Amount(in); ok {
			t.Error(in, v)
		}
	}
	if FormatAmount(12340) != "12.34" || FormatAmount(5) != "0.005" || FormatAmount(12000) != "12.00" {
		t.Error(FormatAmount(12340), FormatAmount(5), FormatAmount(12000))
	}
	if !Currency("EUR") || Currency("eur") || Currency("EURO") {
		t.Error("currency")
	}
}

func FuzzDecode(f *testing.F) {
	f.Add([]byte(`{"size":"M","day":"2026-12-24","to":"x","count":2}`))
	f.Add([]byte(`{"count":1e400}`))
	f.Add([]byte(`{"q1":["Black"," dark green "],"q2":"M","q3":"x"}`))
	f.Add([]byte(`{"_said":"Take any"}`))
	f.Fuzz(func(t *testing.T, raw []byte) {
		for _, fields := range [][]AskField{sample, open} {
			v, err := Decode(fields, raw)
			if err != nil {
				continue
			}
			again, err := Decode(fields, v)
			if err != nil || string(again) != string(v) {
				t.Fatalf("%q: %q %q %v", raw, v, again, err)
			}
			if given, said := Read(fields, string(v)); (len(given) == 0) != (said != "" || string(v) == "{}") {
				t.Fatalf("%q: %+v %q", v, given, said)
			}
			Words(fields, string(v))
		}
	})
}

var open = []AskField{
	{Name: "q1", Kind: KindChoice, Label: "Which colours?", Options: OptionsOf("Black", "White", "Red"), Several: true, Own: true},
	{Name: "q2", Kind: KindChoice, Label: "Which size?", Options: OptionsOf("M", "L"), Own: true},
	{Name: "q3", Kind: KindText, Label: "What for?", Own: true, Optional: true},
}

func TestOwnAnswers(t *testing.T) {
	for _, tc := range []struct{ in, out, words string }{
		{`{"q1":["Black"],"q2":"M"}`, `{"q1":["Black"],"q2":"M"}`, "Which colours?: Black\nWhich size?: M"},
		{`{"q1":["Black"," dark green ","Black"],"q2":" L ","q3":"a\nb"}`, `{"q1":["Black","dark green"],"q2":"L","q3":"a\nb"}`, "Which colours?: Black, dark green\nWhich size?: L\nWhat for?: a b"},
		{`{"q1":["nothing"],"q2":"XS"}`, `{"q1":["nothing"],"q2":"XS"}`, "Which colours?: nothing\nWhich size?: XS"},
		{`{"_said":" Take any\nof them "}`, `{"_said":"Take any\nof them"}`, "Take any\nof them"},
	} {
		got, err := Decode(open, []byte(tc.in))
		if err != nil || string(got) != tc.out || Words(open, string(got)) != tc.words {
			t.Errorf("%s: %s %v %q", tc.in, got, err, Words(open, string(got)))
		}
	}
	for _, bad := range []string{
		`{"q1":"Black","q2":"M"}`, `{"q1":[],"q2":"M"}`, `{"q1":["one","two"],"q2":"M"}`, `{"q1":["Black",7],"q2":"M"}`, `{"q1":["Black",""],"q2":"M"}`, `{"q1":["Black"],"q2":["M"]}`,
		`{"q1":["Black"]}`, `{"_said":""}`, `{"_said":7}`, `{"_said":"x","q2":"M"}`, `{"_said":"` + strings.Repeat("x", MaxSaid+1) + `"}`,
	} {
		if v, err := Decode(open, []byte(bad)); err == nil {
			t.Errorf("%.40s: %s", bad, v)
		}
	}
	strict := []AskField{{Name: "a", Kind: KindChoice, Options: OptionsOf("x", "y"), Several: true}}
	if v, err := Decode(strict, []byte(`{"a":["y","x"]}`)); err != nil || string(v) != `{"a":["y","x"]}` {
		t.Error(string(v), err)
	}
	for _, bad := range []string{`{"a":["z"]}`, `{"_said":"x"}`} {
		if v, err := Decode(strict, []byte(bad)); err == nil {
			t.Error(string(v))
		}
	}
	given, _ := Read(open, `{"q1":["Black","dark green"],"q3":"M"}`)
	if len(given) != 2 || given[0].Typed != "dark green" || len(given[0].Picked) != 1 || given[1].Typed != "M" {
		t.Errorf("%+v", given)
	}
	if got := Words(sample[4:6], `{"price":9.5,"gift":true}`); got != ": 9.5\n: Yes" {
		t.Errorf("%q", got)
	}
}

func TestOptionsKeepTheirNotes(t *testing.T) {
	got, err := Clean([]AskField{{Name: "a", Kind: KindChoice, Own: true, Several: true, Options: []AskOption{{Label: " x\n", Note: "one\nline", Best: true}, {Label: "y"}}}})
	if err != nil || !got[0].Own || !got[0].Several || got[0].Options[0] != (AskOption{Label: "x", Note: "one line", Best: true}) {
		t.Fatalf("%+v %v", got, err)
	}
}

func FuzzAmount(f *testing.F) {
	f.Add("12.34")
	f.Add("-1")
	f.Fuzz(func(t *testing.T, s string) {
		v, ok := Amount(s)
		if !ok {
			return
		}
		if again, ok := Amount(FormatAmount(v)); !ok || again != v || v < 0 {
			t.Fatal(s, v, FormatAmount(v))
		}
	})
}

func FuzzMissing(f *testing.F) {
	f.Add([]byte(`{"type":"object","required":["a"],"properties":{"a":{"type":"string"}}}`), []byte(`{}`))
	f.Fuzz(func(t *testing.T, schema, given []byte) {
		fields, _, err := Missing(schema, given)
		if err == nil && len(fields) > 0 {
			if _, err := Clean(fields); err != nil {
				t.Fatal(err)
			}
		}
	})
}

func TestLimitTexts(t *testing.T) {
	l := AskLimit{Channel: ChannelSMS, Period: PeriodDay, Used: 5, Limit: 5, Count: 1}
	if l.Text() != "5 of 5 SMS today" || !strings.Contains(l.Why(), "Agent settings, Approvals") {
		t.Fatal(l.Text(), l.Why())
	}
	for _, want := range []string{"5 of 5 SMS today", "waits for the owner", "not lost", "Do not send it again, split it up"} {
		if !strings.Contains(l.Note(), want) {
			t.Errorf("%q lacks %q", l.Note(), want)
		}
	}
	l = AskLimit{Channel: ChannelMail, Period: PeriodMonth, Used: 190, Limit: 200, Count: 50, Task: "task_1"}
	if l.Text() != "190 of 200 mail recipients in 30 days for this task, and this message has 50" || !strings.Contains(l.Why(), "in the task") {
		t.Fatal(l.Text(), l.Why())
	}
	for want, l := range map[string]AskLimit{
		"every SMS waits for a yes":               {Channel: ChannelSMS, Period: PeriodDay, Count: 1},
		"every SMS of this task waits for a yes":  {Channel: ChannelSMS, Period: PeriodWeek, Used: 3, Count: 1, Task: "task_1"},
		"every mail waits for a yes":              {Channel: ChannelMail, Period: PeriodMonth, Count: 50},
		"every mail of this task waits for a yes": {Channel: ChannelMail, Period: PeriodDay, Count: 2, Task: "task_1"},
	} {
		if l.Text() != want || !strings.Contains(l.Why(), "sending limit: "+want+". ") || !strings.Contains(l.Note(), "sending limit: "+want+". ") {
			t.Errorf("%q %q", l.Text(), l.Why())
		}
		if strings.Contains(l.Why()+l.Note(), "0 of 0") {
			t.Error(l.Why())
		}
	}
}

func TestOptionsAreReadAsTextOrObject(t *testing.T) {
	var f AskField
	if err := json.Unmarshal([]byte(`{"name":"q1","kind":"choice","label":"Which?","options":["M",{"label":"L","note":"Large","best":true}],"several":true,"own":true}`), &f); err != nil {
		t.Fatal(err)
	}
	out, err := json.Marshal(f)
	if err != nil || string(out) != `{"name":"q1","kind":"choice","label":"Which?","options":[{"label":"M"},{"label":"L","note":"Large","best":true}],"several":true,"own":true}` {
		t.Fatal(string(out), err)
	}
	for _, raw := range []string{`7`, `[]`, `{"label":1}`} {
		if json.Unmarshal([]byte(raw), &AskOption{}) == nil {
			t.Error(raw)
		}
	}
}
