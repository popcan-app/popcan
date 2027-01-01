package packs

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/packs/sources"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/takes"
	"github.com/popcan-app/popcan/internal/workspace"
)

func TestSharedCodeMovesIntoTheSkill(t *testing.T) {
	t.Parallel()
	got := inline(map[string]string{
		"index.ts":       `import { a } from "../../shared/text/a"` + "\n" + `import { b } from "./b"`,
		"deep/more.ts":   `import { a } from '../../../shared/text/a.ts'`,
		"b.ts":           `export const b = "../../shared/nothing"`,
		"lib/text/of.ts": "export {}",
	}, map[string]string{
		"shared/text/a.ts": `import { c } from "../c"` + "\nexport const a = c", "shared/c/index.ts": "export const c = 1", "shared/other.ts": "export const secret = 1",
	})
	want := map[string]string{
		"index.ts":       `import { a } from "./lib/text/a"` + "\n" + `import { b } from "./b"`,
		"deep/more.ts":   `import { a } from '../lib/text/a.ts'`,
		"b.ts":           `export const b = "../../shared/nothing"`,
		"lib/text/of.ts": "export {}",
		"lib/text/a.ts":  `import { c } from "../c"` + "\nexport const a = c",
		"lib/c/index.ts": "export const c = 1",
	}
	if !maps.Equal(got, want) {
		t.Fatalf("%q", got)
	}
	taken := inline(map[string]string{"index.ts": `import "../../shared/a"`, "lib/a.ts": "mine"}, map[string]string{"shared/a.ts": "theirs"})
	if taken["lib/a.ts"] != "mine" || taken["lib/shared/a.ts"] != "theirs" || taken["index.ts"] != `import "./lib/shared/a"` {
		t.Fatalf("%q", taken)
	}
}

func TestATextBecomesASetting(t *testing.T) {
	t.Parallel()
	for src, want := range map[string]string{
		`const f = () => "Marta Vogel"`:                                                        `const f = () => settings.get("who")`,
		`const f = () => 'From Marta Vogel: ${x}'`:                                             "const f = () => `From ${settings.get(\"who\")}: \\${x}`",
		"const f = () => `${b} of Marta Vogel`":                                                "const f = () => `${b} of ${settings.get(\"who\")}`",
		"import { g } from \"./g\"\nconst from = \"Marta Vogel\"\nconst f = () => g(from)":     "import { g } from \"./g\"\nconst from = () => settings.get(\"who\")\nconst f = () => g(from())",
		"function f() { return `Marta Vogel` }":                                                `function f() { return settings.get("who") }`,
		`run(() => f("Marta Vogel", "marta vogel"))`:                                           `run(() => f(settings.get("who"), settings.get("who")))`,
		"const who: string = 'Marta Vogel'\nconst f = () => g(who, { who, a: x.who, who: 1 })": `const who: string = () => settings.get("who")` + "\nconst f = () => g(who(), { who: who(), a: x.who, who: 1 })",
	} {
		want = strings.Replace(want, "who: string = ()", "who = ()", 1)
		if got, ok := new(private).asSetting(src, "Marta Vogel", "settings", "who", false); !ok || got != want {
			t.Errorf("%s became %s", src, got)
		}
	}
	for _, src := range []string{
		`import a from "Marta Vogel"`, `const f = () => "Martas Vogel"`, "// Marta Vogel\n", `export const who = "Marta Vogel"`, `const all = ["Marta Vogel"]`,
		`fn({ why: "Marta Vogel" }, () => 1)`, "const who = \"Marta Vogel\"\nconst both = [who]",
	} {
		if got, ok := new(private).asSetting(src, "Marta Vogel", "settings", "who", false); ok || got != src {
			t.Errorf("%s became %s", src, got)
		}
	}
	if got, _ := new(private).asSetting(`hooks.onMail({ from: "Marta Vogel" })`, "Marta Vogel", "all", "who", true); got != `hooks.onMail({ from: all.ref("who") })` {
		t.Error(got)
	}
	p := private{answers: []FindAnswer{{Text: "Marta Vogel", Do: doSetting, Setting: "letterSender"}}}
	files, values := p.settings(codeOf{Module: mustModule(t, "workflows/tool"), files: map[string]string{
		"index.ts": `export const a = () => "Marta Vogel"`, "settings.ts": `import { defineSettings } from "popcan"` + "\n" + `export const mine = defineSettings({ city: { label: "City", default: "" } })`,
	}})
	if string(values["letterSender"]) != `"Marta Vogel"` || !strings.Contains(files["settings.ts"], `letterSender: { label: "Letter sender", default: "", needed: true },`) || !strings.HasPrefix(files["index.ts"], `import { mine } from "./settings"`) {
		t.Fatalf("%q %s", files, values)
	}
}

func mustModule(t *testing.T, dir string) (m workspace.Module) {
	t.Helper()
	for _, c := range modules(map[string]string{dir + "/index.ts": ""}) {
		return c.Module
	}
	t.Fatal(dir)
	return m
}

type outs struct {
	fork   *sources.Fork
	agree  string
	sent   []packfile.Pack
	signed []map[string][]byte
	fails  error
}

func (o *outs) Fork(context.Context, string) (sources.Fork, error) {
	if o.fork == nil {
		return sources.Fork{}, sources.ErrNotFound
	}
	return *o.fork, nil
}

func (o *outs) Agreement(_ context.Context, _, login string) (string, map[string][]byte, error) {
	if o.agree == "" {
		return "", nil, nil
	}
	return o.agree, map[string][]byte{"cla/" + login + ".md": []byte("yes")}, nil
}

func (o *outs) Send(_ context.Context, _ sources.Fork, p packfile.Pack, extra map[string][]byte) (string, error) {
	if o.fails != nil {
		return "", o.fails
	}
	o.sent, o.signed = append(o.sent, p), append(o.signed, extra)
	return "https://example.com/compare", nil
}

type noTries struct{ asked []skills.Caller }

func (n *noTries) Try(_ context.Context, by skills.Caller, _, _ string, _ json.RawMessage) (string, string, error) {
	n.asked = append(n.asked, by)
	return "", "", errors.New("app: the phone is off")
}

func (*noTries) Take(context.Context, string, string) (takes.Take, error) {
	return takes.Take{}, skills.ErrNotFound
}

func (w *world) sharer(o *outs) *Sharer {
	x := NewSharer(w.Service, ShareOptions{
		Tries: &noTries{}, Out: o,
		Where: func(_ context.Context, slug string) ([]string, error) {
			if slug != thePack {
				return nil, nil
			}
			return []string{"workflows/tool"}, nil
		},
		Known: func(context.Context) ([]takes.Private, error) {
			return []takes.Private{{Kind: "contact", Text: "Marta Vogel"}, {Kind: takes.KindGiven, Text: "Marta"}, {Kind: takes.KindGiven, Text: "Mark"}}, nil
		},
	})
	w.t.Cleanup(func() { _ = x.Close() })
	return x
}

func settled(t *testing.T, x *Sharer, s Share, err error) Share {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(10 * time.Second); s.Working; {
		if time.Now().After(end) {
			t.Fatal("the share does not end")
		}
		if s, err = x.rests(t.Context(), s.ID); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

func problem(s Share, code string) bool {
	return slices.ContainsFunc(s.Problems, func(p packfile.Problem) bool { return p.Code == code })
}

const sharedCode = "export const v = 1\n"

// mended is a pack that was added and then changed by the owner.
func mended(t *testing.T, w *world) {
	t.Helper()
	w.added(map[string]string{theDir + "index.ts": sharedCode})
	w.edits(theDir+"index.ts", sharedCode+"// Ask Marta Vogel\n")
}

func TestAMendGoesBackToItsSource(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	mended(t, w)
	o := &outs{}
	x, ctx := w.sharer(o), ownerCtx(t)
	begin := func() Share {
		s, err := x.Begin(ctx, thePack)
		return settled(t, x, s, err)
	}
	set := func(id string, in ShareEdit) Share {
		s, err := x.Set(ctx, id, in)
		return settled(t, x, s, err)
	}
	s := begin()
	if s.Source != theSource || s.Header.Version != 2 || s.Header.Name != "Tool" || !problem(s, "missing") || len(s.Finds) != 1 || s.Ready {
		t.Fatalf("%+v", s)
	}
	h := s.Header
	h.News, h.Version = "It asks.", 9
	s = set(s.ID, ShareEdit{Header: &h, Answers: []FindAnswer{{File: s.Finds[0].File, Text: "Marta Vogel", Do: "fine"}}})
	if !s.Ready || s.Header.Version != 2 || len(s.Answers) != 1 {
		t.Fatalf("%+v", s)
	}
	if again := begin(); again.ID != s.ID || !again.Ready || again.Digest != s.Digest {
		t.Fatalf("%+v", again)
	}
	send := func(in ShareSend) error {
		_, err := x.Send(ctx, s.ID, in)
		return err
	}
	if err := send(ShareSend{Digest: "other"}); !errors.Is(err, ErrChanged) {
		t.Fatal(err)
	}
	if err := send(ShareSend{Digest: s.Digest}); !errors.Is(err, ErrNoFork) {
		t.Fatal(err)
	}
	o.fork, o.agree = &sources.Fork{Source: theSource, Login: "ada"}, "The agreement"
	if err := send(ShareSend{Digest: s.Digest}); !errors.Is(err, ErrAgree) || len(o.sent) != 0 {
		t.Fatal(err)
	}
	got, err := x.Send(ctx, s.ID, ShareSend{Digest: s.Digest, Agreed: true})
	if err != nil || got.Compare == "" || len(o.sent) != 1 || o.sent[0].Version != 2 || o.signed[0]["cla/ada.md"] == nil {
		t.Fatalf("%+v %v", got, err)
	}
	if s = set(s.ID, ShareEdit{Answers: []FindAnswer{{Text: "Marta Vogel", Do: "replace"}}}); !s.Ready || s.Compare != "" {
		t.Fatalf("%+v", s)
	}
	if _, files, err := x.finished(ctx, s.ID); err != nil || strings.Contains(string(files[theDir+"index.ts"]), "Vogel") {
		t.Fatalf("%q %v", files, err)
	}
	w.offers(2, map[string]string{theDir + "index.ts": "export const v = 2\n"})
	if err := send(ShareSend{Digest: s.Digest, Agreed: true}); !errors.Is(err, ErrChanged) || len(o.sent) != 1 {
		t.Fatal(err)
	}
	if s = begin(); s.Ready || !problem(s, "behind") {
		t.Fatalf("%+v", s)
	}
}

func TestAServerAppIsShared(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	secret := "ghp_" + "Zk3vT9qLw7XbR2mNc8YdJ4sHf6GpA1uE5oQi"
	w.edits(composeFile, "name: tool\nservices:\n  tool:\n    image: docker.io/greenleaf/tool:1.4.0@sha256:"+strings.Repeat("3f", 32)+"\n    environment:\n      OWNER: Marta Vogel\n      TOKEN: "+secret+"\n")
	x, ctx := w.sharer(&outs{}), ownerCtx(t)
	x.o.Where = func(context.Context, string) ([]string, error) { return []string{"server/tool"}, nil }
	s, err := x.Begin(ctx, thePack)
	s = settled(t, x, s, err)
	h := s.Header
	h.Name, h.Text, h.Authors = "Tool", "Does things.", []packfile.Author{{GitHub: "ada"}}
	h.Server = &packfile.ServerApp{Processors: []string{"amd64"}, Purpose: "notes", MadeBy: []packfile.MadeBy{{Name: "Tool", Site: "https://example.org", Code: "https://example.org/code", Maker: "Greenleaf", Licence: "MIT"}}, Reach: map[string]string{"own": "Its notes."}, Download: map[string]int64{"tool": 100}, Disk: 300}
	s, err = x.Set(ctx, s.ID, ShareEdit{Header: &h, Recipe: new(`{ "signIn": [{ "method": "GET", "path": "/", "status": 200, "has": ["Marta Vogel"] }], "write": [{ "method": "POST", "path": "/notes", "body": "a", "status": 200 }], "read": [{ "method": "GET", "path": "/notes", "status": 200, "has": ["a"] }] }`)})
	s = settled(t, x, s, err)
	if len(s.Finds) != 3 || s.Ready || !strings.HasPrefix(s.Readme, packfile.Made) {
		t.Fatalf("%+v", s)
	}
	own := h
	own.Text, own.GoesWith = "Notes of Marta Vogel.", map[string]string{"letters": "Reads letters."}
	own.Similar = map[string]string{"papers": "Tool is small; Papers does more."}
	w.edits("server/tool/old/notes.md", "of before")
	s, err = x.Set(ctx, s.ID, ShareEdit{Header: &own})
	if s = settled(t, x, s, err); len(s.Finds) != 4 || !problem(s, "place") || !problem(s, "unknown-pack") {
		t.Fatalf("%+v", s)
	}
	w.drops("server/tool/old/notes.md")
	s, err = x.Set(ctx, s.ID, ShareEdit{Header: &h})
	s = settled(t, x, s, err)
	var in ShareEdit
	for _, f := range s.Finds {
		in.Answers = append(in.Answers, FindAnswer{File: f.File, Kind: f.Kind, Text: f.Text, Do: doReplace})
	}
	s, err = x.Set(ctx, s.ID, in)
	if s = settled(t, x, s, err); !s.Ready {
		t.Fatalf("%+v", s)
	}
	b, err := x.Zip(ctx, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		text, err := io.ReadAll(r)
		if err != nil || strings.Contains(string(text), "Vogel") || strings.Contains(string(text), secret) {
			t.Errorf("%s %v %s", f.Name, err, text)
		}
	}
}

func TestNothingNewIsNotShared(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.added(map[string]string{theDir + "index.ts": sharedCode})
	x := w.sharer(&outs{})
	s, err := x.Begin(ownerCtx(t), thePack)
	if s = settled(t, x, s, err); s.Ready || !problem(s, "nothing-new") {
		t.Fatalf("%+v", s)
	}
}

func TestOnlyTheOwnerSeesAShare(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	mended(t, w)
	x := w.sharer(&outs{})
	news := "It asks."
	s, err := x.Prepare(t.Context(), thePack, skills.Caller{Kind: "agent"}, "An agent", &news, nil, true)
	if err != nil || s.Working || s.Header.News != news || len(s.Finds) != 1 {
		t.Fatalf("%+v %v", s, err)
	}
	for name, err := range map[string]error{
		"begin": second(x.Begin(t.Context(), thePack)), "get": second(x.Get(t.Context(), s.ID)), "set": second(x.Set(t.Context(), s.ID, ShareEdit{})),
		"send": second(x.Send(t.Context(), s.ID, ShareSend{Digest: s.Digest})), "zip": second(x.Zip(t.Context(), s.ID)),
	} {
		if !errors.Is(err, ErrOwner) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := x.Begin(ownerCtx(t), "nothing"); !errors.Is(err, ErrNotFound) {
		t.Error(err)
	}
}

func second[T any](_ T, err error) error { return err }

func TestARestartGoesOnWithAShare(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	mended(t, w)
	x := w.sharer(&outs{})
	id, err := x.open(t.Context(), thePack)
	if err != nil || x.Close() != nil {
		t.Fatal(err)
	}
	x = w.sharer(&outs{})
	s, err := x.Get(ownerCtx(t), id)
	if !s.Working {
		t.Fatalf("%+v", s)
	}
	if s = settled(t, x, s, err); s.Header.Version != 2 {
		t.Fatalf("%+v", s)
	}
}

func TestATryThatFailsSaysWhy(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	mended(t, w)
	x := w.sharer(&outs{})
	s, err := x.Begin(ownerCtx(t), thePack)
	s = settled(t, x, s, err)
	s, err = x.Set(ownerCtx(t), s.ID, ShareEdit{Try: []ShareTry{{Function: "tool#run"}, {Function: "other#run"}}})
	s = settled(t, x, s, err)
	if len(s.Tried) != 2 || !strings.Contains(s.Tried[0].Error, "no such function") || s.Tried[1].Error != "the phone is off" {
		t.Fatalf("%+v", s.Tried)
	}
}

func TestAFirstNameAloneIsFoundWhereItIsWrittenAsOne(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.added(map[string]string{theDir + "index.ts": sharedCode})
	w.edits(theDir+"index.ts", sharedCode+"const mark = () => mark(\"mark\")\n// Ask Marta, then Mark\n")
	x := w.sharer(&outs{})
	s, err := x.Begin(ownerCtx(t), thePack)
	s = settled(t, x, s, err)
	var in ShareEdit
	for _, f := range s.Finds {
		if f.Kind != "contact" || f.Line != 3 {
			t.Fatalf("%+v", f)
		}
		in.Answers = append(in.Answers, FindAnswer{File: f.File, Kind: f.Kind, Text: f.Text, Do: doReplace})
	}
	if len(s.Finds) != 2 {
		t.Fatalf("%+v", s.Finds)
	}
	s, err = x.Set(ownerCtx(t), s.ID, in)
	if s = settled(t, x, s, err); len(s.Finds) != 0 {
		t.Fatalf("%+v", s.Finds)
	}
	st, err := x.read(t.Context(), s.ID)
	if err != nil {
		t.Fatal(err)
	}
	files, _, err := unpacked(st.Files)
	if text := files[theDir+"index.ts"]; err != nil || !strings.Contains(text, "const mark = () => mark(\"mark\")") || strings.Contains(text, "Marta") || strings.Contains(text, "Mark") {
		t.Fatalf("%q %v", text, err)
	}
}

func TestAnAgentHearsNoNamesOfTestsThatWereLeftOut(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.added(map[string]string{theDir + "index.ts": sharedCode})
	w.edits(theDir+"index.ts", sharedCode+"// Of us\n")
	w.edits(theDir+"fixtures/letter.json", `{"from":"Marta Vogel"}`)
	w.edits(theDir+"marta-vogel.test.ts", "vogel \"Marta Vogel\"\n")
	x := w.sharer(&outs{})
	s, err := x.Begin(ownerCtx(t), thePack)
	if s = settled(t, x, s, err); !slices.Equal(s.LeftOut, []string{theDir + "marta-vogel.test.ts"}) {
		t.Fatalf("%+v", s)
	}
	s, err = x.Prepare(t.Context(), thePack, skills.Caller{Kind: "agent"}, "An agent", nil, nil, false)
	if err != nil || !slices.Equal(s.LeftOut, []string{"workflows/tool"}) {
		t.Fatalf("%v %v", s.LeftOut, err)
	}
}
