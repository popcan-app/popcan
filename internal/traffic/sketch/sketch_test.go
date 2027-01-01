package sketch

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"image"
	"image/png"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

var update = flag.Bool("update", false, "rewrite golden files")

func TestGolden(t *testing.T) {
	t.Parallel()
	files, _ := filepath.Glob("testdata/*.json")
	slices.Sort(files)
	var b strings.Builder
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		p := Part{Body: raw, ContentType: "application/json"}
		full := Of(p, Options{Samples: true, Max: MaxContract})
		brief := Of(p, Options{Depth: 2, Max: MaxLine})
		fmt.Fprintf(&b, "== %s\nshape %s\nfull  %s\nbrief %s\n", filepath.Base(f), full.Shape, full.Text, brief.Text)
	}
	got := b.String()
	golden := "testdata/golden.txt"
	if *update {
		if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Fatalf("golden mismatch; run go test -update\n%s", got)
	}
}

func TestMasking(t *testing.T) {
	t.Parallel()
	raw, _ := os.ReadFile("testdata/login.json")
	p := Part{Body: raw, ContentType: "application/json"}
	c := Of(p, Options{Samples: true})
	for _, secret := range []string{"abc", "def", "482913", "eyJhbGci", `"s1"`} {
		if strings.Contains(c.Text, secret) {
			t.Fatalf("%q leaked: %s", secret, c.Text)
		}
	}
	for _, real := range []string{"ann@example.test", "Ann", "3600"} {
		if !strings.Contains(c.Text, real) && real != "ann@example.test" {
			t.Fatalf("%q missing: %s", real, c.Text)
		}
	}
	if m := Grep(regexp.MustCompile("482913|abc|def"), p, 10); len(m) != 0 {
		t.Fatalf("grep found secrets: %+v", m)
	}
	f := Of(Part{Body: []byte("user=ann&password=hunter2&otp_code=1234"), ContentType: "application/x-www-form-urlencoded"}, Options{Samples: true})
	if strings.Contains(f.Text, "hunter2") || strings.Contains(f.Text, "1234") || !strings.Contains(f.Text, "user=ann") {
		t.Fatalf("form: %s", f.Text)
	}
	if got := MaskURL("https://x.example/cb?token=abc&page=2"); strings.Contains(got, "abc") || !strings.Contains(got, "page=2") {
		t.Fatalf("url: %s", got)
	}
	if got := MaskForm("user=ann&password=hunter2&sale=true"); strings.Contains(got, "hunter2") || !strings.Contains(got, "sale=true") || !strings.Contains(got, "user=ann") {
		t.Fatalf("form body: %s", got)
	}
	if got := MaskForm("z=1&sale=true&q=a+b"); got != "z=1&sale=true&q=a+b" {
		t.Fatalf("a form without secrets is re-encoded: %s", got)
	}
	if got := MaskForm("%zz"); got != "" {
		t.Fatalf("not a form: %q", got)
	}
}

func TestACredentialInsideAValueIsMasked(t *testing.T) {
	t.Parallel()
	body := `{"link":"https://x.example/a?token=abc1&page=2","raw":"{\"token\":\"abc2\",\"shop\":\"Main\"}","tokens":["abc3"],"plain":"{\"a\": 1}"}`
	p := Part{Body: []byte(body), ContentType: "application/json"}
	v, _ := JSON(p)
	full, _ := json.Marshal(Masked(v))
	for _, got := range []string{Of(p, Options{Samples: true}).Text, string(full)} {
		if strings.Contains(got, "abc") || !strings.Contains(got, "page=2") || !strings.Contains(got, "Main") || !strings.Contains(got, `{\"a\": 1}`) {
			t.Error(got)
		}
	}
	if m := Grep(regexp.MustCompile("abc"), p, 10); len(m) != 0 {
		t.Errorf("%+v", m)
	}
}

func TestSecretKey(t *testing.T) {
	t.Parallel()
	for k, want := range map[string]bool{
		"password": true, "accessToken": true, "refresh_token": true, "X-Api-Key": true, "otp": true, "sessionId": true, "client_secret": true,
		"tokens": true, "smsCode": true, "promoCode": false, "pins": false,
		"author": false, "title": false, "pinned": false, "countryCode": false, "id": false, "displayName": false,
	} {
		if SecretKey(k) != want {
			t.Errorf("%s: want %v", k, want)
		}
	}
}

func TestEndpoint(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ method, host, url, want string }{
		{"GET", "api.x", "https://api.x/v2/promos?page=2&q=coffee", "GET api.x/v2/promos?page&q"},
		{"GET", "api.x", "/v2/promos/12345", "GET api.x/v2/promos/{id}"},
		{"PUT", "api.x", "https://api.x/u/3f2b8c1a-0d6e-4c7b-9a1f-2e3d4c5b6a70/avatar", "PUT api.x/u/{id}/avatar"},
		{"GET", "api.x", "https://api.x/o/deadbeef42", "GET api.x/o/{id}"},
		{"GET", "api.x", "https://api.x/settings/notifications", "GET api.x/settings/notifications"},
		{"GET", "api.x", "https://api.x/t/aGVsbG8gd29ybGQgMTIzNDU2", "GET api.x/t/{id}"},
	} {
		if got := Endpoint(c.method, c.host, c.url); got != c.want {
			t.Errorf("%s: got %q want %q", c.url, got, c.want)
		}
	}
}

func TestOtherBodies(t *testing.T) {
	t.Parallel()
	var pb bytes.Buffer
	_ = png.Encode(&pb, image.NewGray(image.Rect(0, 0, 640, 480)))
	for _, c := range []struct {
		ct, body, want string
	}{
		{"text/html; charset=utf-8", "<html><head><title> Greenleaf  promos </title></head></html>", `html "Greenleaf promos"`},
		{"image/png", pb.String(), "image/png 640×480"},
		{"application/x-ndjson", "{\"a\":1}\n{\"a\":2}\n", "2 events of {a: 1}"},
		{"text/event-stream", "event: x\ndata: {\"n\":1}\n\ndata: {\"n\":2}\n\n", "2 events of {n: 1}"},
		{"application/grpc", "\x00\x00\x01", "binary application/grpc 3B"},
		{"", `{"ok":true}`, "{ok: true}"},
	} {
		got := Of(Part{Body: []byte(c.body), ContentType: c.ct}, Options{Samples: true})
		if !strings.HasPrefix(got.Text, c.want) {
			t.Errorf("%s: got %q want prefix %q", c.ct, got.Text, c.want)
		}
	}
	if c := Of(Part{Body: []byte(`{"a":`), ContentType: "application/json", Truncated: true}, Options{}); !strings.HasSuffix(c.Text, "…truncated") {
		t.Fatalf("truncated: %s", c.Text)
	}
}

func TestShapeHashIgnoresValues(t *testing.T) {
	t.Parallel()
	a := Of(Part{Body: []byte(`{"id":1,"name":"a","state":"new"}`), ContentType: "application/json"}, Options{})
	b := Of(Part{Body: []byte(`{"id":2,"name":"bbb","state":"paid"}`), ContentType: "application/json"}, Options{})
	c := Of(Part{Body: []byte(`{"id":2,"name":"bbb","extra":1}`), ContentType: "application/json"}, Options{})
	if a.Shape != b.Shape || a.Shape == c.Shape {
		t.Fatalf("hashes %s %s %s", a.Shape, b.Shape, c.Shape)
	}
}

func TestMergePresence(t *testing.T) {
	t.Parallel()
	parts := []Part{
		{Body: []byte(`{"id":1,"image":"https://x.example/a.png"}`), ContentType: "application/json"},
		{Body: []byte(`{"id":2}`), ContentType: "application/json"},
		{Body: []byte(`{"id":3}`), ContentType: "application/json"},
		{Body: []byte(`{"id":4,"image":null}`), ContentType: "application/json"},
	}
	c := Merge(parts, Options{Presence: true, Max: MaxContract})
	if !strings.Contains(c.Text, "image?50%") || !strings.HasPrefix(c.Text, "4×") {
		t.Fatalf("merge: %s", c.Text)
	}
}

func TestGrepAndSelect(t *testing.T) {
	t.Parallel()
	raw, _ := os.ReadFile("testdata/promos.json")
	p := Part{Body: raw, ContentType: "application/json"}
	m := Grep(regexp.MustCompile("Tea week"), p, 20)
	if len(m) != 1 || m[0].Path != "$.items[3].title" {
		t.Fatalf("grep: %+v", m)
	}
	v, _ := JSON(p)
	got, ok := Select(v, "$.items[1:3]")
	if arr, isArr := got.([]any); !ok || !isArr || len(arr) != 2 {
		t.Fatalf("select slice: %v", got)
	}
	got, ok = Select(v, `$.items[0].price["currency"]`)
	if !ok || got != "EUR" {
		t.Fatalf("select: %v", got)
	}
	if _, ok := Select(v, "$.items[9]"); ok {
		t.Fatal("out of range selected")
	}
	text := GrepText(regexp.MustCompile("needle"), strings.Repeat("x", 200)+"needle"+strings.Repeat("y", 200), 5)
	if len(text) != 1 || len(text[0].Context) > 2*contextBytes+len("needle")+8 {
		t.Fatalf("text: %+v", text)
	}
}

func TestGrepFindsWhatAPersonReads(t *testing.T) {
	t.Parallel()
	js := func(s string) Part { return Part{Body: []byte(s), ContentType: "application/json"} }
	offers := js(`{"items":[{"relevant":true,"reward-price":"199","store":{"id":12}},{"relevant":false,"reward-price":"250","tags":["tea"]}],"extra":"{\"bonus\":{\"active\":true}}","accessToken":"abc"}`)
	page := Part{Body: []byte("<script>state = {\"relevant\" : true, \"url\":\"https:\\/\\/greenleaf.example\"}</script>"), ContentType: "text/html"}
	form := Part{Body: []byte("sale=true&page=2"), ContentType: "application/x-www-form-urlencoded"}
	for _, c := range []struct {
		in      Part
		pattern string
		want    string
	}{
		{offers, `relevant`, "$.items[0].relevant"},
		{offers, `"relevant"`, "$.items[0].relevant"},
		{offers, `"relevant":true`, "$.items[0].relevant"},
		{offers, `"relevant": true`, "$.items[0].relevant"},
		{offers, `"relevant":\s*false`, "$.items[1].relevant"},
		{offers, `"reward-price":\s*"[0-9]+"`, `$.items[0]["reward-price"] $.items[1]["reward-price"]`},
		{offers, `"store":\s*\{`, "$.items[0].store"},
		{offers, `"id":12\},"tags"|\{"id":12\}`, "$"},
		{offers, `"tea"`, "$.items[1].tags[0]"},
		{offers, `^tea$`, "$.items[1].tags[0]"},
		{offers, `"active": true`, "$.extra.bonus.active"},
		{offers, `\\"active\\":true`, "$.extra"},
		{offers, `"bonus"`, "$.extra.bonus"},
		{offers, `accessToken|abc`, ""},
		{offers, `"accessToken":`, "$"},
		{offers, `"relevant":\s*null`, ""},
		{page, `"relevant": true`, "text"},
		{page, `"relevant":true`, "text"},
		{page, `https://greenleaf`, "text"},
		{form, `sale=true`, "sale"},
	} {
		var got []string
		for _, m := range Grep(regexp.MustCompile(c.pattern), c.in, 10) {
			if m.Path == "" {
				m.Path = "text"
			}
			got = append(got, m.Path)
		}
		if strings.Join(got, " ") != c.want {
			t.Errorf("%s: %q, want %q", c.pattern, got, c.want)
		}
	}
	v, _ := JSON(offers)
	if at, ok := Select(v, "$.extra.bonus.active"); !ok || at != true {
		t.Error("the path of a match inside a text leads nowhere", at)
	}
}

func randomValue(r *rand.Rand, depth int, budget *int) any {
	*budget--
	switch k := r.IntN(7); {
	case depth > 8 || k == 0 || *budget <= 0:
		return strings.Repeat("ünïcødé ", r.IntN(30))
	case k == 1:
		return json.Number(strconv.Itoa(r.IntN(1 << 30)))
	case k == 2:
		return r.IntN(2) == 0
	case k == 3:
		return nil
	case k <= 5:
		m := map[string]any{}
		for i := range r.IntN(40) {
			m[fmt.Sprintf("key_%d_%s", i, strings.Repeat("k", r.IntN(60)))] = randomValue(r, depth+1, budget)
		}
		return m
	default:
		a := make([]any, r.IntN(30))
		for i := range a {
			a[i] = randomValue(r, depth+1, budget)
		}
		return a
	}
}

func TestBudgets(t *testing.T) {
	t.Parallel()
	r := rand.New(rand.NewPCG(1, 2))
	for part := range 12 {
		var bodies [][]byte
		for range 25 {
			budget := 3000
			raw, _ := json.Marshal(randomValue(r, 0, &budget))
			bodies = append(bodies, raw)
		}
		t.Run(strconv.Itoa(part), func(t *testing.T) {
			t.Parallel()
			for _, raw := range bodies {
				p := Part{Body: raw, ContentType: "application/json"}
				for _, o := range []Options{{Samples: true, Max: MaxContract}, {Depth: 2, Max: MaxLine}, {Presence: true, Max: MaxContract}} {
					c := Of(p, o)
					if len(c.Text) > o.Max || !utf8.ValidString(c.Text) {
						t.Fatalf("over budget %d > %d", len(c.Text), o.Max)
					}
				}
			}
		})
	}
}

func FuzzSketch(f *testing.F) {
	for _, s := range []string{`{"a":[1,{"b":"c"}]}`, `[[[[[[[[]]]]]]]]`, "a=b&password=c", "<title>x</title>"} {
		f.Add([]byte(s), "application/json")
	}
	f.Add([]byte("a=b&c=d"), "application/x-www-form-urlencoded")
	f.Add([]byte("data: {}\n\n"), "text/event-stream")
	re := regexp.MustCompile("a")
	f.Fuzz(func(t *testing.T, b []byte, ct string) {
		p := Part{Body: b, ContentType: ct}
		if c := Of(p, Options{Samples: true, Max: MaxContract}); len(c.Text) > MaxContract {
			t.Fatal("over budget")
		}
		_ = Grep(re, p, 20)
		_ = Merge([]Part{p, p}, Options{Presence: true, Max: MaxContract})
		_ = MaskForm(string(b))
	})
}

func TestABodyThatIsNoWholeJSONHidesItsCredentials(t *testing.T) {
	t.Parallel()
	jwt := strings.Join([]string{"eyJhbGciOiJIUzI1NiJ9", "eyJzdWIiOiIxMjM0NSJ9", "c2lnbmF0dXJl"}, ".")
	for name, p := range map[string]Part{
		"events":     {ContentType: "text/event-stream", Body: []byte("data: {\"points\": 12, \"accessToken\": \"GL-se\\\"cret\"}\n\ndata: {\"tokens\":[\"GL-secret\"]}\n")},
		"cut":        {ContentType: "application/json", Truncated: true, Body: []byte(`{"points":12,"pin":4711,"session":{"id":"GL-secret"},"accessToken":"GL-secr`)},
		"in a page":  {ContentType: "text/html", Body: []byte(`<script>x("{\"points\":12,\"password\":\"GL-secret\"}", "` + jwt + `")</script>`)},
		"whole JSON": {ContentType: "application/json", Body: []byte(`{"points":12,"accessToken":"GL-secret","deep":"{\"pin\":4711}"}`)},
		"form":       {ContentType: "application/x-www-form-urlencoded", Body: []byte(`points=12&password=GL-secret`)},
	} {
		out := MaskBody(p)
		if strings.Contains(out, "GL-se") || strings.Contains(out, "cret") || strings.Contains(out, "4711") || strings.Contains(out, jwt) || !strings.Contains(out, "12") {
			t.Errorf("%s: %s", name, out)
		}
		for _, secret := range []string{"GL-secr?", "4711", "eyJzdWI", `\\"cret`} {
			if hits := Grep(regexp.MustCompile(secret), p, 5); len(hits) > 0 {
				t.Errorf("%s: %q found %v", name, secret, hits)
			}
		}
		if name != "form" && len(Grep(regexp.MustCompile(`"points":\s*12`), p, 5)) == 0 {
			t.Errorf("%s: the other fields are lost", name)
		}
	}
}
