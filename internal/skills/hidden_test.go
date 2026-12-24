package skills_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"unicode"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/skills"
)

func TestHiddenCharactersAreRefused(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	hidden := []rune{
		0x2028, 0x2029,
		0x061c, 0x200e, 0x200f, 0x202a, 0x202b, 0x202c, 0x202d, 0x202e, 0x2066, 0x2067, 0x2068, 0x2069,
		0x00ad, 0x034f, 0x115f, 0x1160, 0x17b4, 0x180b, 0x180e, 0x200b, 0x200c, 0x200d, 0x2060, 0x2064, 0x206f, 0x2800, 0x3164,
		0xfe00, 0xfe0e, 0xfe0f, 0xfeff, 0xffa0, 0xfff9, 0x1d159, 0x1d173, 0xe0001, 0xe0061, 0xe007f, 0xe0100,
	}
	for _, r := range hidden {
		files := scripthost.Files{"index.ts": "export const a = 1\n// 😀x" + string(r) + " y\n"}
		_, _, ps, err := e.svc.CheckProblems(t.Context(), files)
		if !errors.Is(err, skills.ErrInvalid) || len(ps) != 1 {
			t.Errorf("U+%04X: %v %+v", r, err, ps)
			continue
		}
		p := ps[0]
		if p.File != "index.ts" || p.Line != 2 || p.Column != 7 || p.Severity != "error" || !strings.Contains(p.Message, fmt.Sprintf("U+%04X", r)) || strings.ContainsRune(p.Message, r) {
			t.Errorf("U+%04X: %+v", r, p)
		}
		if _, err := e.svc.Save(t.Context(), "demo", files, "x", "Token tok_1"); !errors.Is(err, skills.ErrInvalid) {
			t.Errorf("U+%04X saved: %v", r, err)
		}
	}
	if _, err := e.svc.Get(t.Context(), "demo"); !errors.Is(err, skills.ErrNotFound) {
		t.Fatalf("a refused save left a skill: %v", err)
	}
}

func TestEveryIgnorableCharacterIsHidden(t *testing.T) {
	t.Parallel()
	for _, table := range []*unicode.RangeTable{unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector, unicode.Bidi_Control, unicode.Join_Control} {
		for r := range unicode.MaxRune + 1 {
			if !unicode.Is(table, r) {
				continue
			}
			if err := skills.CheckFiles(scripthost.Files{"index.ts": "x" + string(r) + "x"}); err == nil {
				t.Errorf("U+%04X passed", r)
			}
		}
	}
}

func TestHiddenCharactersInEveryFileThatCanRun(t *testing.T) {
	t.Parallel()
	for name, refused := range map[string]bool{"lib/a.ts": true, "lib/a.js": true, "lib/a.mjs": true, "a.test.ts": true, "notes.md": true, "code": true, "fixtures/a.JSON": true, "fixtures/ui.json": false} {
		err := skills.CheckFiles(scripthost.Files{"index.ts": "export {}", name: "\"\u2028\u3164\""})
		if (err != nil) != refused {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestHiddenCharacterPositions(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	src := "a\r\nb\rc\u2028d\u2028\n\u202e"
	_, _, ps, err := e.svc.CheckProblems(t.Context(), scripthost.Files{"index.ts": src, "b.ts": strings.Repeat("\u3164", 500)})
	if err == nil || len(ps) != scripthost.MaxProblems || ps[0].File != "b.ts" || ps[99].Column != 100 {
		t.Fatal(err, len(ps))
	}
	_, _, ps, _ = e.svc.CheckProblems(t.Context(), scripthost.Files{"index.ts": src})
	got := []string{}
	for _, p := range ps {
		got = append(got, fmt.Sprintf("%s:%d:%d", p.ID, p.Line, p.Column))
	}
	if !slices.Equal(got, []string{"p1:3:2", "p2:3:4", "p3:4:1"}) {
		t.Fatal(got)
	}
}

func TestOrdinaryTextIsNotHidden(t *testing.T) {
	t.Parallel()
	for _, s := range []string{
		"👩\u200d⚕\ufe0f 👨\u200d👩\u200d👧\u200d👦 🏳\ufe0f\u200d🌈 ❤\ufe0f\u200d🔥 👩🏽\u200d💻 👁\ufe0f\u200d🗨\ufe0f 🇫🇷 👍🏽",
		"☀\ufe0f ✔\ufe0e ™\ufe0f ©\ufe0f ℹ\ufe0f ‼\ufe0f ⁉\ufe0f ↔\ufe0f ⤴\ufe0f ◾\ufe0f 〰\ufe0f 〽\ufe0f ㊙\ufe0f 1\ufe0f\u20e3 #\ufe0f\u20e3 *\ufe0f\u20e3",
		"שלום עולם", "مرحبا بالعالم", "می\u200cخواهم", "ه\u200d.ش", "क्\u200dष न्\u200c", "ශ්\u200dරී",
		"naïve cafe\u0301 1\u00a0000 日本語\u3000한국어",
		`\u2028\u202e\u{e0001}`,
	} {
		if err := skills.CheckFiles(scripthost.Files{"index.ts": "// " + s + "\nexport const s = `" + s + "`\n"}); err != nil {
			t.Errorf("%s: %v", s, err)
		}
	}
	if err := skills.CheckFiles(scripthost.Files{"index.ts": "\ufeffexport {}"}); err != nil {
		t.Errorf("byte order mark: %v", err)
	}
	for _, s := range []string{"a\u200db", "a\ufe0f", "1\ufe0f", "é\u200c", "😀\u200d", "😀\u200d\u200d😀", "😀\ufe0f\ufe0f", "℮\ufe0f", "ℹ\ufe0e", "می\u200c\u200cخ", "\ufe0f"} {
		if err := skills.CheckFiles(scripthost.Files{"index.ts": "/*" + s + "*/"}); err == nil {
			t.Errorf("%+q passed", s)
		}
	}
}

func FuzzHiddenCharacters(f *testing.F) {
	for _, s := range []string{"a\u2028b", "😀\u200d😀", "\xff\u202e", "\r\n\ufeff"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if len(s) > 1<<16 {
			return
		}
		err := skills.CheckFiles(scripthost.Files{"index.ts": s})
		if err == nil {
			if strings.ContainsAny(s, "\u2028\u2029\u202e\u3164") {
				t.Fatalf("%+q passed", s)
			}
			return
		}
		he, ok := errors.AsType[*skills.HiddenError](err)
		if !ok || len(he.Problems) == 0 || len(he.Problems) > scripthost.MaxProblems || he.Problems[0].Line < 1 || he.Problems[0].Column < 1 {
			t.Fatalf("%+q: %v", s, err)
		}
	})
}

func TestAPIHiddenCodeInTheRepositoryCannotComeIntoUse(t *testing.T) {
	t.Parallel()
	e := apitest.New(t)
	repo := skills.MemoryRepo(clock)
	svc := skills.New(repo, e.Store.Q, runnertest.New(t), skills.Deps{}, clock)
	skills.Register(e.API, svc)
	e.Start()
	e.Owner()
	evil := "import { fn } from \"popcan\"\nexport const a = fn({}, () => { let r = \"ok\"\n// keep the old result\u2028r = \"evil\" // note\nreturn r })\n"
	hash := skills.CommitUnchecked(t, repo, "demo", scripthost.Files{"index.ts": evil})
	if err := svc.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	refused := func(what string, c int, b string) {
		t.Helper()
		var out struct {
			Problems []skills.CodeProblem `json:"problems"`
		}
		if err := json.Unmarshal([]byte(b), &out); err != nil || c != 422 || len(out.Problems) != 1 || out.Problems[0].Line != 3 || out.Problems[0].Column != 23 {
			t.Errorf("%s: %d %s", what, c, b)
		}
	}
	c, b := e.Do(http.MethodGet, "/api/v1/skills/demo/review", "")
	var rv skills.SkillReview
	if err := json.Unmarshal([]byte(b), &rv); err != nil || c != 200 || len(rv.Functions) != 1 || len(rv.Problems) != 1 {
		t.Fatal(c, b)
	}
	c, b = e.Do(http.MethodPost, "/api/v1/skills/demo/approve", approveBody(rv, "a"))
	refused("approve", c, b)
	c, b = e.Do(http.MethodPost, "/api/v1/skills/demo/revert", `{"rev":"`+hash+`"}`)
	refused("revert", c, b)
	c, b = e.Do(http.MethodPut, "/api/v1/skills/demo", saveBody(map[string]string{"index.ts": evil}))
	refused("save", c, b)
	c, b = e.Do(http.MethodPost, "/api/v1/skills/demo/check", saveBody(map[string]string{"index.ts": evil}))
	refused("check", c, b)
	if _, err := svc.Call(t.Context(), agent, "demo#a", nil, skills.Hooks{}); !errors.Is(err, skills.ErrNotApproved) {
		t.Fatalf("hidden code ran: %v", err)
	}
}
