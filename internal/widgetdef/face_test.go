package widgetdef_test

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/widgetdef"
)

func faces(t testing.TB) map[string]json.RawMessage {
	t.Helper()
	raw, err := os.ReadFile("testdata/faces.json")
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]json.RawMessage
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

var tones = widgetdef.PhotoTones{Light: "#f0e0d0", Dark: "#201810", Average: "#807060"}

func look(id string) (widgetdef.PhotoTones, bool) { return tones, id == sha }

func TestCatalogueFaces(t *testing.T) {
	own, kit := resolved(t, widgetdef.Schema()), resolved(t, kitRaw(t))
	all := faces(t)
	if len(all) < 25 {
		t.Fatalf("only %d faces", len(all))
	}
	seen := map[string]bool{}
	for name, js := range all {
		if err := own.Validate(load(t, js)); err != nil {
			t.Errorf("%s: schema.json refused it: %v", name, err)
		}
		w, err := widgetdef.Parse(stored(t, string(js)))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		v, err := widgetdef.RenderWith(w, look)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		raw, _ := json.Marshal(v)
		if err := kit.Validate(load(t, raw)); err != nil {
			t.Errorf("%s: the kit refused %s: %v", name, raw, err)
		}
		for _, leak := range []string{"asset:", `"format"`, `"secret"`, "471 902", "PICKUP"} {
			if strings.Contains(string(raw), leak) {
				t.Errorf("%s: the view has %s", name, leak)
			}
		}
		for _, b := range w.Blocks {
			seen[b.Type()] = true
		}
		for _, a := range widgetdef.Actions(w.Face, w.Blocks) {
			if !widgetdef.ValidRef(a) {
				t.Errorf("%s: action %s", name, a)
			}
		}
	}
	for _, typ := range widgetdef.FaceBlockTypes {
		if !seen[typ] {
			t.Errorf("no sample shows %s", typ)
		}
	}
}

func TestGuideExamples(t *testing.T) {
	own := resolved(t, widgetdef.Schema())
	found := regexp.MustCompile("(?s)```json\n(.*?)\n```").FindAllStringSubmatch(widgetdef.Guide, -1)
	if len(found) < 6 || len(found) > 10 {
		t.Fatalf("%d examples", len(found))
	}
	for _, m := range found {
		if err := own.Validate(load(t, []byte(m[1]))); err != nil {
			t.Errorf("%s: %v", m[1], err)
		}
		w, err := widgetdef.Parse(stored(t, m[1]))
		if err != nil {
			t.Errorf("%s: %v", m[1], err)
			continue
		}
		if _, err := widgetdef.Render(w); err != nil {
			t.Errorf("%s: %v", m[1], err)
		}
	}
	for _, p := range widgetdef.FacePalettes {
		if !strings.Contains(widgetdef.Guide, p) {
			t.Errorf("the guide does not name the palette %s", p)
		}
	}
	if len(widgetdef.Guide) > 8<<10 {
		t.Errorf("the guide is %d bytes", len(widgetdef.Guide))
	}
}

func TestFaceSchemaMatchesKit(t *testing.T) {
	kit, ours := load(t, kitRaw(t)), load(t, widgetdef.Schema())
	for name, want := range map[string][]string{
		"facePalette": widgetdef.FacePalettes, "faceLayout": widgetdef.FaceLayouts, "faceFigure": widgetdef.FaceFigures, "faceScene": widgetdef.FaceScenes,
		"faceTone": widgetdef.FaceTones, "faceShow": widgetdef.FaceShows, "faceIcon": widgetdef.FaceIcons(), "faceArt": widgetdef.FaceArts(),
	} {
		if len(want) == 0 || !slices.Equal(enum(kit, name), want) || !slices.Equal(enum(ours, name), want) {
			t.Errorf("%s differs", name)
		}
	}
	for _, name := range []string{"face", "faceSize", "faceGrid", "faceLine", "faceRows", "faceButtons", "faceFocus", "faceDrawShape"} {
		a, b := kit["$defs"].(node)[name].(node), ours["$defs"].(node)[name].(node)
		delete(a, "description")
		delete(b, "description")
		if !reflect.DeepEqual(a, b) {
			t.Errorf("%s differs from the kit", name)
		}
	}
	kinds := func(n node) map[string][]string {
		out := map[string][]string{}
		for _, p := range n["$defs"].(node)["facePicture"].(node)["oneOf"].([]any) {
			props := p.(node)["properties"].(node)
			out[props["kind"].(node)["const"].(string)] = slices.Sorted(maps.Keys(props))
		}
		return out
	}
	a, b := kinds(kit), kinds(ours)
	a["photo"] = slices.DeleteFunc(a["photo"], func(k string) bool { return slices.Contains([]string{"average", "blur", "dark", "light"}, k) })
	if !reflect.DeepEqual(a, b) || !slices.Equal(slices.Sorted(maps.Keys(b)), slices.Sorted(slices.Values(widgetdef.FacePictureKinds))) {
		t.Errorf("pictures: kit %v, schema.json %v", a, b)
	}
	if !slices.Equal(slices.Sorted(maps.Keys(widgetdef.FigureNeeds)), slices.Sorted(slices.Values(widgetdef.FaceFigures))) {
		t.Error("FigureNeeds does not cover the figures")
	}
}

func face(body, blocks string) string {
	return `{"title":"T","face":` + body + `,"blocks":[` + blocks + `]}`
}

func TestFaceErrorsTeach(t *testing.T) {
	picture := func(p string) string { return face(`{"picture":`+p+`}`, "") }
	cases := []struct{ js, path, code, hint string }{
		{face(`{"palette":"crimson"}`, ""), "face.palette", "enum", `expected rust, blue,`},
		{face(`{"palette":"crimson"}`, ""), "face.palette", "enum", `got "crimson"`},
		{face(`{"headline":"x"}`, ""), "face.headline", "unknown_field", "expected label, big, title"},
		{face(`{"big":"`+strings.Repeat("9", 25)+`"}`, ""), "face.big", "too_long", "at most 24 characters; got 25"},
		{face(`{"big":12}`, ""), "face.big", "type", "expected a string; got a number"},
		{face(`{"rows":[{"title":"a","progress":"half"}]}`, ""), "face.rows.0.progress", "type", "expected a number; got a string"},
		{face(`{"rows":[{"title":"a","progress":40}]}`, ""), "face.rows.0.progress", "range", "expected 0 to 1; got 40"},
		{face(`{"rows":{}}`, ""), "face.rows", "type", "expected a list; got an object"},
		{face(`{"s":{"buttons":[{"label":"Go","action":"https://example.com"}]}}`, ""), "face.s.buttons.0.action", "invalid", "slug#function"},
		{face(`{"layout":"code"}`, ""), "face.code", "required", "format"},
		{face(`{"color":"red"}`, ""), "face.color", "invalid", "#rrggbb"},
		{picture(`{"kind":"figure","figure":"bars","label":"Use"}`), "face.picture.values", "required", "the bars figure is drawn from values"},
		{picture(`{"kind":"figure","figure":"pills","label":"Use","value":3}`), "face.picture.max", "required", "value and max"},
		{picture(`{"kind":"scene","scene":"rain","icon":"umbrella"}`), "face.picture.icon", "unknown_field", "scene, stamp"},
		{picture(`{"kind":"icon","icon":"truck-fast"}`), "face.picture.icon", "enum", "close to it: truck"},
		{picture(`{"kind":"icon","icon":"document_scanner"}`), "face.picture.icon", "enum", "ms:document_scanner"},
		{picture(`{"kind":"icon","icon":"home"}`), "face.picture.icon", "enum", "ms:home"},
		{picture(`{"kind":"icon","icon":"ms:truck"}`), "face.picture.icon", "enum", "close to it: truck"},
		{picture(`{"kind":"photo","src":"https://example.com/a.jpg","alt":"x"}`), "face.picture.src", "url", "assets_save"},
		{picture(`{"kind":"photo","src":"asset:` + sha + `","alt":"x","blur":"asset:` + sha + `"}`), "face.picture.blur", "unknown_field", "the server makes the glass"},
		{picture(`{"kind":"figure","figure":"grid","label":"x","grid":[[1,2],[1]]}`), "face.picture.grid.1", "invalid", "as long as the first, 2; got 1"},
		{picture(`{"kind":"figure","figure":"day","label":"x","spans":[{"from":22,"to":6}]}`), "face.picture.spans.0.to", "range", "crosses midnight"},
		{picture(`{"kind":"map","source":"google","label":"x","streets":[]}`), "face.picture.source", "enum", "openstreetmap"},
		{picture(`{"kind":"map","source":"openstreetmap","label":"x","streets":[{"line":[52.1,4.1,52.2]}]}`), "face.picture.streets.0.line", "invalid", "got 3 numbers"},
		{picture(`{"kind":"map","source":"openstreetmap","label":"x","streets":[{"line":[152.1,4.1,52.2,4.2]}]}`), "face.picture.streets.0.line.0", "range", "-85 to 85"},
		{picture(`{"kind":"draw","shapes":[]}`), "face.picture.shapes", "required", "1 to 16 shapes"},
		{picture(`{"kind":"draw","shapes":[` + strings.TrimSuffix(strings.Repeat(`{"d":"M0 0L1 1"},`, 17), ",") + `]}`), "face.picture.shapes", "too_many", "at most 16; got 17"},
		{picture(`{"kind":"draw","shapes":[{"d":"L0 0"}]}`), "face.picture.shapes.0.d", "invalid", "starts with M"},
		{picture(`{"kind":"draw","shapes":[{"d":"M0 0","fill":"#ff0000"}]}`), "face.picture.shapes.0.fill", "enum", "accent"},
		{picture(`{"kind":"draw","shapes":[{"d":"M0 0","stroke":"ink","width":40}]}`), "face.picture.shapes.0.width", "range", "0.5 to 32"},
		{picture(`{"kind":"draw","shapes":[{"d":"M0 0"}],"icon":"ms:home"}`), "face.picture.icon", "unknown_field", "shapes, label"},
		{picture(`{"kind":"draw","shapes":[{"d":"M0 0` + strings.Repeat(" ", 4096) + `"}]}`), "face.picture.shapes.0.d", "too_long", "at most 4096"},
		{picture(`{"kind":"draw","shapes":[` + strings.TrimSuffix(strings.Repeat(`{"d":"M0 0`+strings.Repeat("L100 100", 60)+`"},`, 9), ",") + `]}`), "face.picture.shapes", "too_long", "in all"},
		{face(`{}`, `{"type":"stat","value":"1"}`), "blocks.0.type", "enum", "go into the face"},
		{face(`{}`, `{"type":"counter","label":"x","value":1,"step":0,"action":"a#b"}`), "blocks.0.step", "range", "above 0"},
		{face(`{}`, `{"type":"counter","label":"x","value":"1","action":"a#b"}`), "blocks.0.value", "type", "expected a number; got a string"},
		{face(`{}`, `{"type":"timer","label":"x"}`), "blocks.0.ends", "required", "exactly one"},
		{face(`{}`, `{"type":"timer","label":"x","ends":1797441600}`), "blocks.0.ends", "range", "milliseconds"},
		{face(`{}`, `{"type":"choice","label":"x","options":[{"id":"a","label":"A"},{"id":"b","label":"B"}],"chosen":"c","action":"a#b"}`), "blocks.0.chosen", "enum", "one of the options"},
		{face(`{}`, `{"type":"reveal","label":"Code","button":"Show"}`), "blocks.0.secret", "required", "exactly one"},
		{face(`{}`, `{"type":"reveal","label":"Code","button":"Show","shape":"text"}`), "blocks.0.secret", "required", "give it again"},
		{face(`{}`, `{"type":"prompt","label":"Ask","button":"Send","action":"a#b"}`), "blocks.0.to", "required", ""},
		{face(`{}`, `{"type":"prompt","label":"Ask","button":"Send","to":"You","via":"bank","action":"a#b"}`), "blocks.0.via", "unknown_field", "names the skill"},
		{face(`{}`, `{"type":"slider","label":"x"}`), "blocks.0.type", "unknown_type", `fallback text`},
		{`{"title":"T","blocks":[{"type":"counter","label":"x","value":1,"action":"a#b"}]}`, "blocks.0.type", "enum", "give the widget a face"},
	}
	for _, c := range cases {
		_, err := widgetdef.Parse(stored(t, c.js))
		var e *widgetdef.Error
		if !errors.As(err, &e) || e.Path != c.path || e.Code != c.code || !strings.Contains(e.Hint, c.hint) {
			t.Errorf("%s\n want %s: %s (%s)\n got %v", c.js, c.path, c.code, c.hint, err)
		}
	}
}

func TestDrawCountsCleanedPathData(t *testing.T) {
	padded := `{"d":"M0 0` + strings.Repeat("L100.0000 100.0000 ", 150) + `"}`
	if raw := 2 * (4 + 19*150); raw <= widgetdef.MaxDrawChars || raw > 2*widgetdef.MaxDrawChars {
		t.Fatalf("raw %d", raw)
	}
	if _, err := widgetdef.Parse(stored(t, face(`{"picture":{"kind":"draw","shapes":[`+padded+`,`+padded+`]}}`, ""))); err != nil {
		t.Fatalf("2 shapes that clean to 1204 characters each: %v", err)
	}
}

func TestDrawAndMaterialIcons(t *testing.T) {
	for _, p := range []string{
		`{"kind":"draw","shapes":[{"d":"M128 24a104 104 0 1 0 0 208a104 104 0 1 0 0-208z","fill":"soft"},{"d":"M80 128h96","stroke":"ink","width":12}],"label":"A dial"}`,
		`{"kind":"icon","icon":"ms:document_scanner","tone":"accent"}`,
	} {
		w, err := widgetdef.Parse(stored(t, face(`{"picture":`+p+`}`, "")))
		if err != nil {
			t.Fatalf("%s: %v", p, err)
		}
		again, err := json.Marshal(w.Face.Picture)
		if err != nil {
			t.Fatal(err)
		}
		var want, got any
		_ = json.Unmarshal([]byte(p), &want)
		_ = json.Unmarshal(again, &got)
		if !reflect.DeepEqual(want, got) {
			t.Errorf("round trip: %s, got %s", p, again)
		}
	}
	if !slices.Contains(widgetdef.FaceIcons(), "ms:document_scanner") || !slices.Contains(widgetdef.FaceIcons(), "truck") {
		t.Error("the face icons miss a family")
	}
}

func TestErrorsNeverRepeatASecret(t *testing.T) {
	for _, secret := range []string{`"secret":{"text":4711902}`, `"secret":{"text":["4711902"]}`, `"secret":"4711902"`, `"secret":{"code":{"format":"ean13","value":"4711902","label":"x"}}`, `"secret":{"text":"` + strings.Repeat("4711902", 40) + `"}`, `"secret":{"words":"4711902"}`} {
		_, err := widgetdef.Parse(stored(t, face(`{}`, `{"type":"reveal","label":"Code","button":"Show",`+secret+`}`)))
		if err == nil {
			w, _ := widgetdef.Parse(stored(t, face(`{}`, `{"type":"reveal","label":"Code","button":"Show",`+secret+`}`)))
			err = widgetdef.CheckCodes(w.Face, w.Blocks)
		}
		if err == nil || strings.Contains(err.Error(), "4711902") {
			t.Errorf("%s: %v", secret, err)
		}
	}
}

func TestRevealSecretStaysOut(t *testing.T) {
	js := face(`{}`, `{"type":"reveal","label":"Card","button":"Show","secret":{"text":"4400 1234 5678"}},{"type":"reveal","label":"Ticket","button":"Show","secret":{"code":{"format":"qr","value":"TICKET-99","label":"Ticket"}}}`)
	w, err := widgetdef.Parse(stored(t, js))
	if err != nil {
		t.Fatal(err)
	}
	v, err := widgetdef.Render(w)
	if err != nil {
		t.Fatal(err)
	}
	for name, x := range map[string]any{"view": v, "list": widgetdef.WithoutSecrets(w.Blocks)} {
		raw, _ := json.Marshal(x)
		for _, leak := range []string{"4400", "TICKET-99", "secret", "modules"} {
			if strings.Contains(string(raw), leak) {
				t.Errorf("the %s has %q: %s", name, leak, raw)
			}
		}
		if !strings.Contains(string(raw), `"shape":"text"`) || !strings.Contains(string(raw), `"shape":"code"`) {
			t.Errorf("the %s does not say what is hidden: %s", name, raw)
		}
	}
	if w.Blocks[0].(*widgetdef.Reveal).Secret.Text != "4400 1234 5678" {
		t.Fatal("the stored widget lost its secret")
	}
	v.Blocks[0].(*widgetdef.Reveal).Secret = &widgetdef.Secret{Text: "4400"}
	if widgetdef.Check(&v, widgetdef.View) == nil {
		t.Fatal("a view with a secret passed")
	}
	s, err := widgetdef.RenderSecret(*w.Blocks[1].(*widgetdef.Reveal).Secret)
	if err != nil || len(s.Code.Modules) == 0 || s.Code.Value != "" {
		t.Fatalf("%+v %v", s, err)
	}
	for _, shown := range []string{`"label":"Card 4400"`, `"label":"Card","fallback":"It is 4400"`} {
		_, err := widgetdef.Parse(stored(t, face(`{}`, `{"type":"reveal",`+shown+`,"button":"Show","secret":{"text":"4400"}}`)))
		if err == nil {
			t.Errorf("%s shows the secret", shown)
		}
	}
}

func TestPromptNeverAsksForSecrets(t *testing.T) {
	prompt := func(label, placeholder string) string {
		b, _ := json.Marshal(map[string]string{"type": "prompt", "label": label, "placeholder": placeholder, "button": "Send", "to": "Your bank", "action": "bank#send"})
		return face(`{}`, string(b))
	}
	for _, words := range []string{
		"Password", "Your PASSWORD", "P a s s w o r d", "p.a.s.s.w.o.r.d", "pass\u200bword", "Pa\u00adssword", "p4ssw0rd", "Рassword", "раsswоrd", "ｐａｓｓｗｏｒｄ", "pässword",
		"PIN", "Card PIN?", "CVV", "cvc2", "One-time code", "one time code from the SMS", "SMS code", "OTP", "2FA", "Card number", "Recovery phrase", "Seed phrase",
		"Пароль", "ваш пароль", "ПИН", "Код из СМС", "Contraseña", "Mot de passe", "Passwort", "Hasło", "Heslo", "Şifre", "Senha", "密码", "パスワード", "비밀번호",
	} {
		for _, js := range []string{prompt(words, "Type here"), prompt("Sign in", words)} {
			var e *widgetdef.Error
			if _, err := widgetdef.Parse(stored(t, js)); !errors.As(err, &e) || e.Code != "secret" {
				t.Errorf("%q was taken: %v", words, err)
			}
		}
		b, _ := json.Marshal(map[string]any{"label": "Go", "action": "bank#send", "fields": []map[string]string{{"kind": "text", "name": "x", "label": words}}})
		if _, err := widgetdef.Parse(stored(t, face(`{"buttons":[`+string(b)+`]}`, ""))); err == nil {
			t.Errorf("a button field asks for %q", words)
		}
	}
	if _, err := widgetdef.Parse(stored(t, prompt("Pass", "word"))); err == nil {
		t.Error("a password split over two lines was taken")
	}
	for _, words := range []string{"New note", "Promo code", "What to buy", "Message to Ann", "Ask about spinning classes", "Opinion", "Заметка", "Pinecone count"} {
		if _, err := widgetdef.Parse(stored(t, prompt(words, "Type here"))); err != nil {
			t.Errorf("%q was refused: %v", words, err)
		}
	}
	w, err := widgetdef.Parse(stored(t, prompt("New note", "")))
	if err != nil {
		t.Fatal(err)
	}
	v, err := widgetdef.Render(w)
	if err != nil {
		t.Fatal(err)
	}
	p := v.Blocks[0].(*widgetdef.Prompt)
	if p.To != "Your bank" || p.Via != "bank" {
		t.Fatalf("who gets the text: %+v", p)
	}
	p.Via = "notes"
	if widgetdef.Check(&v, widgetdef.View) == nil {
		t.Fatal("a view names another skill than the one that runs")
	}
}

func TestUnknownBlocks(t *testing.T) {
	for _, body := range []string{`"face":{},`, ""} {
		w, err := widgetdef.Parse([]byte(`{"version":1,"id":"w","title":"T",` + body + `"blocks":[{"type":"hologram","depth":3,"fallback":"Three parcels"}]}`))
		if err != nil {
			t.Fatal(err)
		}
		if got, ok := w.Blocks[0].(*widgetdef.Text); !ok || got.Text != "Three parcels" {
			t.Fatalf("%+v", w.Blocks)
		}
	}
	bs, err := widgetdef.DropUnknown([]byte(`[{"type":"hologram"},{"type":"counter","label":"x","value":1,"later":true,"action":"a#b"},{"type":"text","text":"Hi"},{"type":"hologram","fallback":"Words"}]`))
	if err != nil || len(bs) != 2 {
		t.Fatalf("%v %v", bs, err)
	}
}

func TestEnsureFace(t *testing.T) {
	parse := func(js string) widgetdef.Blocks {
		var bs widgetdef.Blocks
		if err := json.Unmarshal([]byte(js), &bs); err != nil {
			t.Fatal(err)
		}
		return bs
	}
	counter := `{"type":"counter","label":"x","value":1,"action":"a#b"}`
	for js, want := range map[string]bool{`[` + counter + `]`: true, `[` + counter + `,{"type":"text","text":"x"}]`: true, `[` + counter + `,{"type":"divider"}]`: false, `[{"type":"text","text":"x"}]`: false, `[]`: false} {
		if got := widgetdef.EnsureFace(nil, parse(js)) != nil; got != want {
			t.Errorf("%s: %v", js, got)
		}
	}
}

func TestPhotoGlass(t *testing.T) {
	js := face(`{"picture":{"kind":"photo","src":"asset:`+sha+`","alt":"Beach"}}`, "")
	w, err := widgetdef.Parse(stored(t, js))
	if err != nil {
		t.Fatal(err)
	}
	if id, ok := widgetdef.Photo(w.Face); !ok || id != sha || !slices.Equal(widgetdef.Assets(w.Face, w.Blocks), []string{sha}) {
		t.Fatal("the photo is not among the images")
	}
	v, err := widgetdef.RenderWith(w, look)
	if err != nil {
		t.Fatal(err)
	}
	p := v.Face.Picture
	if p.Src != "/media/"+sha || p.Blur != p.Src+"/blur" || p.Light != tones.Light || p.Dark != tones.Dark || p.Average != tones.Average {
		t.Fatalf("%+v", p)
	}
	if w.Face.Picture.Blur != "" || w.Face.Picture.Src != "asset:"+sha {
		t.Fatal("Render changed its input")
	}
	p.Blur = "/media/" + strings.Repeat("f", 64) + "/blur"
	if widgetdef.Check(&v, widgetdef.View) == nil {
		t.Fatal("the glass shows another picture")
	}
}

func TestMapBudget(t *testing.T) {
	line := strings.TrimSuffix(strings.Repeat("1,2,", 3001), ",")
	js := face(`{"picture":{"kind":"map","source":"openstreetmap","label":"x","streets":[{"line":[`+line+`]},{"line":[`+line+`]}]}}`, "")
	var e *widgetdef.Error
	if _, err := widgetdef.Parse(stored(t, js)); !errors.As(err, &e) || e.Code != "too_many" {
		t.Fatal(err)
	}
}

func FuzzFace(f *testing.F) {
	for _, js := range faces(f) {
		f.Add(string(js))
	}
	f.Add(face(`{"s":null,"picture":{"kind":"map","source":"openstreetmap","label":"x","streets":[null]}}`, `null`))
	f.Fuzz(func(t *testing.T, js string) {
		var def struct {
			Title  string           `json:"title"`
			Face   *widgetdef.Face  `json:"face"`
			Blocks widgetdef.Blocks `json:"blocks"`
		}
		if err := widgetdef.Decode([]byte(js), &def); err != nil {
			if !errors.Is(err, widgetdef.ErrInvalid) {
				t.Fatalf("untyped error %v", err)
			}
			return
		}
		w := widgetdef.WidgetDefinition{Version: 1, ID: "w", Title: def.Title, Face: def.Face, Blocks: def.Blocks}
		if widgetdef.Check(&w, widgetdef.Stored) != nil {
			return
		}
		v, err := widgetdef.RenderWith(w, look)
		if err != nil {
			if !errors.Is(err, widgetdef.ErrInvalid) {
				t.Fatalf("untyped render error %v", err)
			}
			return
		}
		for _, b := range v.Blocks {
			if r, ok := b.(*widgetdef.Reveal); ok && r.Secret != nil {
				t.Fatal("a view holds a secret")
			}
		}
		checkTaps(t, v)
		raw, err := json.Marshal(w)
		if err != nil {
			t.Fatal(err)
		}
		if len(raw) < widgetdef.MaxBytes {
			if _, err := widgetdef.Parse(raw); err != nil {
				t.Fatalf("round trip: %v", err)
			}
		}
	})
}

func FuzzAsksForSecret(f *testing.F) {
	f.Add("New ", "password")
	f.Add("\u200b", "пароль")
	f.Fuzz(func(t *testing.T, before, after string) {
		widgetdef.AsksForSecret(after)
		if !widgetdef.AsksForSecret(before + " password " + after) {
			t.Fatalf("%q hides a password", before)
		}
	})
}

func TestInvisibleWordsAreNoWords(t *testing.T) {
	for _, r := range []rune{0x202e, 0x200e, 0x200f, 0x061c, 0x2066, 0x2028, 0xfeff} {
		words := strings.Repeat(string(r), 3)
		for _, js := range []string{
			face(`{}`, `{"type":"reveal","label":"`+words+`","button":"Show","secret":{"text":"4711"}}`),
			face(`{}`, `{"type":"prompt","label":"Note","button":"Save","to":"`+words+`","action":"a#b"}`),
			face(`{"rows":[{"title":"`+words+`"}]}`, ""),
			`{"title":"` + words + `","face":{}}`,
		} {
			var e *widgetdef.Error
			if _, err := widgetdef.Parse(stored(t, js)); !errors.As(err, &e) || e.Code != "required" {
				t.Errorf("%U: the kit drops this and the next block takes its place: %v", r, err)
			}
		}
	}
}

func TestCodeBehindATapIsNotInTheView(t *testing.T) {
	code := `{"format":"qr","value":"TICKET-99","label":"Ticket"}`
	var e *widgetdef.Error
	if _, err := widgetdef.Parse(stored(t, face(`{"title":"Ticket","code":`+code+`}`, ""))); !errors.As(err, &e) || e.Path != "face.code" || !strings.Contains(e.Hint, "reveal") {
		t.Fatalf("a ticket would be sent before the tap: %v", err)
	}
	if _, err := widgetdef.Parse(stored(t, face(`{"layout":"code","code":`+code+`}`, ""))); err != nil {
		t.Fatal(err)
	}
	for _, shown := range []string{`"label":"Ticket TICKET-99","button":"Show"`, `"label":"Ticket","button":"Show","fallback":"TICKET-99"`} {
		if _, err := widgetdef.Parse(stored(t, face(`{}`, `{"type":"reveal",`+shown+`,"secret":{"code":`+code+`}}`))); err == nil {
			t.Errorf("%s shows the code before the tap", shown)
		}
	}
}

func TestNoWidgetAsksForSecrets(t *testing.T) {
	const prompt = `{"type":"prompt","label":"Answer","button":"Send","to":"Your bank","action":"bank#send"}`
	const fields = `"fields":[{"kind":"text","name":"x","label":"Your password"}]`
	for name, js := range map[string]string{
		"title of the widget":  `{"title":"Type your bank password","face":{},"blocks":[` + prompt + `]}`,
		"words of the face":    face(`{"detail":"Type your bank password"}`, prompt),
		"words of one size":    face(`{"m":{"title":"Card PIN?"}}`, prompt),
		"a row":                face(`{"rows":[{"title":"Your password"}]}`, prompt),
		"a text block":         face(`{}`, `{"type":"text","text":"Your password"},`+prompt),
		"a button's label":     face(`{"buttons":[{"label":"Enter password","action":"a#b","fields":[{"kind":"text","name":"x","label":"Answer"}]}]}`, ""),
		"a classic button":     `{"title":"T","blocks":[{"type":"button","label":"Go","action":"a#b",` + fields + `}]}`,
		"a classic cta in row": `{"title":"T","blocks":[{"type":"row","blocks":[{"type":"cta","icon":"zap","text":"Go","label":"Go","action":"a#b",` + fields + `}]}]}`,
	} {
		var e *widgetdef.Error
		if _, err := widgetdef.Parse(stored(t, js)); !errors.As(err, &e) || e.Code != "secret" {
			t.Errorf("%s asks for a password: %v", name, err)
		}
	}
	for _, js := range []string{face(`{"title":"Password changed"}`, ""), face(`{"title":"Change your password","buttons":[{"label":"Open","action":"a#b"}]}`, "")} {
		if _, err := widgetdef.Parse(stored(t, js)); err != nil {
			t.Errorf("a widget without a field may say the word: %v", err)
		}
	}
	for _, words := range []string{"Код из SMS", "Код подтверждения", "Authentication code"} {
		if !widgetdef.AsksForSecret(words) {
			t.Errorf("%q was taken", words)
		}
	}
}

func TestErrorsAreTheSameEveryTime(t *testing.T) {
	js := face(`{"s":{"show":"x"},"m":{"show":"x"},"l":{"show":"x"}}`, "")
	for range 50 {
		var e *widgetdef.Error
		if _, err := widgetdef.Parse(stored(t, js)); !errors.As(err, &e) || e.Path != "face.s.show" {
			t.Fatal(err)
		}
	}
}
