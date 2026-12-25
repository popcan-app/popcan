package signin

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"image"
	"image/color"
	"net/url"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/agenttools/images"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/traffic"
)

func maskOf(values ...string) (*Mask, *clock) {
	c := &clock{t: time.Unix(1_800_000_000, 0)}
	m := NewMask(c.now)
	for _, v := range values {
		m.Add(v, c.now().Add(time.Hour))
	}
	return m, c
}

func TestMaskFindsEveryForm(t *testing.T) {
	secret := `p&ss "wörd"<71>\x`
	m, c := maskOf(secret)
	one, _ := json.Marshal(secret)
	two, _ := json.Marshal(string(one))
	b64 := func(pad string) string { return base64.StdEncoding.EncodeToString([]byte(pad + secret + "tail")) }
	for name, in := range map[string]string{
		"raw": "a " + secret + " b", "json": string(one), "json in json": string(two), "query": "u=1&p=" + url.QueryEscape(secret), "path": "/x/" + url.PathEscape(secret),
		"html": html.EscapeString(secret), "base64 0": b64(""), "base64 1": b64("a"), "base64 2": b64("ab"), "cut": "typed " + secret[:9] + "…", "cut at the end": secret[:8],
	} {
		out := m.Text(in)
		if !strings.Contains(out, Hidden) || strings.Contains(out, secret) {
			t.Errorf("%s: %q", name, out)
		}
	}
	c.add(2 * time.Hour)
	if m.Active() || m.Text(secret) != secret {
		t.Fatal("hides after its time")
	}
}

func TestMaskKeepsJSON(t *testing.T) {
	m, _ := maskOf("482913", "abc")
	in := `{"code":482913,"text":"code 482913","key482913":[1482913],"short":"abc","n":12345678901234567}`
	out := m.Bytes([]byte(in))
	var v map[string]any
	if err := json.Unmarshal(out, &v); err != nil || bytes.Contains(out, []byte("482913")) {
		t.Fatalf("%s %v", out, err)
	}
	if !bytes.Contains(out, []byte("12345678901234567")) {
		t.Fatalf("a number lost digits: %s", out)
	}
	if !m.Exactly("abc") || m.Text("abc alphabet") != "abc alphabet" {
		t.Fatal("a short secret is only a whole value")
	}
	pic := []byte{0x89, 'P', 'N', 'G', 0xff, '4', '8', '2', '9', '1', '3'}
	if !bytes.Equal(m.Bytes(pic), pic) {
		t.Fatal("changed a picture")
	}
	type deep struct {
		A []struct{ B string }
		N int
	}
	d := deep{N: 482913}
	d.A = append(d.A, struct{ B string }{"x 482913"})
	if got := Value(m, d); got.A[0].B != "x "+Hidden || got.N != 482913 {
		t.Fatalf("%+v", got)
	}
}

func TestNilMask(t *testing.T) {
	var m *Mask
	if m.Active() || m.Text("x") != "x" || string(m.Bytes([]byte("x"))) != "x" || m.Exactly("x") || Value(m, "x") != "x" || m.Flow(traffic.Flow{URL: "x"}).URL != "x" {
		t.Fatal("a nil mask hides nothing")
	}
}

func TestMaskTreeAndPicture(t *testing.T) {
	m, _ := maskOf(marked)
	tree := deviceapi.Tree{Windows: []deviceapi.Window{{Bounds: []int{0, 0, 100, 200}, Nodes: []deviceapi.Node{
		{Password: true, Text: "••••", Bounds: []int{10, 20, 90, 40}},
		{Children: []deviceapi.Node{{Text: "You typed " + marked, Bounds: []int{10, 100, 90, 120}}, {Text: "Hello", Bounds: []int{10, 150, 90, 170}}}},
	}}}}
	if b, _ := json.Marshal(m.Tree(tree)); bytes.Contains(b, []byte(marked)) {
		t.Fatalf("%s", b)
	}
	img := image.NewRGBA(image.Rect(0, 0, 50, 100))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	png, err := images.Encode(img, "png", 0)
	if err != nil {
		t.Fatal(err)
	}
	out, ok := m.Picture(png, 100, 200, tree)
	if !ok {
		t.Fatal("not safe")
	}
	pic, _, err := images.Decode(out)
	if err != nil {
		t.Fatal(err)
	}
	black := func(x, y int) bool { return color.GrayModel.Convert(pic.At(x, y)).(color.Gray).Y == 0 }
	if !black(25, 15) || !black(25, 55) || black(25, 80) || black(2, 2) {
		t.Fatal("wrong places are black")
	}
	if _, ok := m.Picture([]byte("not a picture"), 100, 200, tree); ok {
		t.Fatal("passed a picture it cannot read")
	}
	if _, ok := m.Picture(png, 100, 200, deviceapi.Tree{Truncated: true}); ok {
		t.Fatal("trusted half a tree")
	}
	if _, ok := m.Picture(png, 100, 200, deviceapi.Tree{Windows: []deviceapi.Window{{Nodes: []deviceapi.Node{{Password: true}}}}}); ok {
		t.Fatal("a password field without a place")
	}
}

func TestMaskFlow(t *testing.T) {
	m, _ := maskOf(marked)
	var z bytes.Buffer
	w := gzip.NewWriter(&z)
	fmt.Fprintf(w, `{"login":"kim","password":%q}`, marked)
	_ = w.Close()
	f := m.Flow(traffic.Flow{
		URL: "https://shop.example/login?p=" + marked, ReqBody: z.Bytes(), ReqHead: map[string]string{"Content-Encoding": "gzip", "Content-Type": "application/json", "X-Echo": marked},
		RespBody: []byte("token for " + marked),
	})
	if strings.Contains(fmt.Sprint(f.URL, f.ReqHead, string(f.ReqBody), string(f.RespBody)), marked) {
		t.Fatalf("%+v", f)
	}
	if string(f.ReqBody) != `{"login":"kim","password":"[secret]"}` || f.ReqHead["Content-Encoding"] != "" {
		t.Fatalf("%q %v", f.ReqBody, f.ReqHead)
	}
}

func FuzzMask(f *testing.F) {
	f.Add("Passw0rd!", "x ", " y")
	f.Add(`"\`+" ", "{", "}")
	f.Fuzz(func(t *testing.T, secret, before, after string) {
		if len([]rune(secret)) < MinMasked || strings.Contains(Hidden, secret) {
			return
		}
		m, _ := maskOf(secret)
		in, err := json.Marshal(map[string]string{"v": before + secret + after})
		if err != nil {
			return
		}
		out := m.Bytes(in)
		var v map[string]string
		if err := json.Unmarshal(out, &v); err != nil {
			t.Fatalf("%q is not JSON: %v", out, err)
		}
		if utf8.ValidString(secret+before+after) && !strings.ContainsAny(secret, Hidden) && strings.Contains(v["v"], secret) {
			t.Fatalf("%q is still in %q", secret, v["v"])
		}
	})
}

func TestMaskKeepsNamesOfFields(t *testing.T) {
	m, _ := maskOf("password1", "content2!")
	if got := string(m.Bytes([]byte(`{"password":"password1","n":"{\"password\":1}"}`))); got != `{"password":"[secret]","n":"{\"password\":1}"}` {
		t.Fatalf("%s", got)
	}
	type page struct {
		Content string         `json:"content"`
		Rows    map[string]any `json:"rows"`
		Body    []byte         `json:"body"`
		Next    *page          `json:"next"`
	}
	p := page{Content: "Hello", Rows: map[string]any{"pw": "password1", "pin": int64(482913), "n": int64(1234567890123456789)}, Body: []byte("x password1"), Next: &page{Content: "password1"}}
	m.Add("482913", m.now().Add(time.Hour))
	got := Value(m, p)
	if got.Content != "Hello" || got.Rows["pw"] != Hidden || got.Rows["pin"] != Hidden || got.Rows["n"] != int64(1234567890123456789) || string(got.Body) != "x "+Hidden || got.Next.Content != Hidden {
		t.Fatalf("%+v %+v", got, got.Next)
	}
	if p.Rows["pw"] != "password1" || p.Next.Content != "password1" {
		t.Fatal("changed the value it was given")
	}
}

func TestMaskFindsACutInsideARepeat(t *testing.T) {
	m, _ := maskOf("abcabcabX99zz")
	if got := m.Text("abcabcabcabX9…"); got != "abc"+Hidden+"…" {
		t.Fatal(got)
	}
}

func TestMaskLongSecretIsQuick(t *testing.T) {
	long := strings.Repeat("Abcdef0123", 400)
	m, _ := maskOf(long)
	text := strings.Repeat(long[:60]+" ", 4000)
	start := time.Now()
	if m.Text(text) != text || m.Text("x "+long[:200]+"…") != "x "+Hidden+"…" {
		t.Fatal("wrong text")
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("took %s", d)
	}
}

func TestMaskKeepsAWordThatOnlyBeginsLikeASecret(t *testing.T) {
	t.Parallel()
	m, _ := maskOf("garden-lamp-42", "kd72jfQx01mz", "correcthorse1")
	for in, want := range map[string]string{
		`{"modules":["trial-garden"]}`:         `{"modules":["trial-garden"]}`,
		"trial-garden":                         "trial-garden",
		`{"text":"{\"name\":\"garden\"}"}`:     `{"text":"{\"name\":\"garden\"}"}`,
		"garden…":                              Hidden + "…",
		"the garden...":                        "the " + Hidden + "...",
		"garden\n[truncated]":                  Hidden + "\n[truncated]",
		`{"text":"garden\n[truncated]"}`:       `{"text":"` + Hidden + `\n[truncated]"}`,
		`{"text":"garden\u2026"}`:              `{"text":"` + Hidden + `\u2026"}`,
		"garden-":                              Hidden,
		`["garden-la"]`:                        `["` + Hidden + `"]`,
		`["kd72jf"]`:                           `["` + Hidden + `"]`,
		`["correcthorse"]`:                     `["` + Hidden + `"]`,
		"garden-lamp-42":                       Hidden,
		"the garden is green, garden-lamp-42.": "the garden is green, " + Hidden + ".",
	} {
		if got := m.Text(in); got != want {
			t.Errorf("%s: %s", in, got)
		}
	}
}
