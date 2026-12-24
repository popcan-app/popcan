package skills_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

func stores(t *testing.T) map[string]func() skills.ArtifactStore {
	return map[string]func() skills.ArtifactStore{
		"memory": skills.MemoryArtifacts,
		"sqlite": func() skills.ArtifactStore {
			st, err := store.Open(t.Context(), ":memory:")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = st.Close() })
			if err := st.Q.PutSkill(t.Context(), db.PutSkillParams{Slug: "demo", Meta: "{}"}); err != nil {
				t.Fatal(err)
			}
			return skills.SQLArtifacts(st.Q)
		},
	}
}

func tinyPNG(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, 3, 2))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestArtifactStores(t *testing.T) {
	t.Parallel()
	for name, mk := range stores(t) {
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			s := mk()
			put := func(id, kind string, content []byte, at int64) (skills.SkillArtifact, error) {
				return s.Put(ctx, "demo", skills.SkillArtifact{ID: id, Kind: kind, RunID: "run_1", SavedAt: at}, content)
			}
			a, err := put("selectors", skills.ArtifactJSON, []byte(`{ "offers" : "text=Offers" }`), 10)
			if err != nil || a.Name != "selectors.json" || a.Description != `{"offers":"text=Offers"}` || a.SizeBytes != 28 || a.RunID != "run_1" {
				t.Fatalf("%v %+v", err, a)
			}
			if a, err := put("notes", skills.ArtifactText, []byte("first line\nsecond"), 11); err != nil || a.Name != "notes.txt" || a.Description != "first line" {
				t.Fatalf("%v %+v", err, a)
			}
			if a, err := put("shot", skills.ArtifactPNG, tinyPNG(t), 12); err != nil || a.Name != "shot.png" || a.Description != "PNG 3×2" {
				t.Fatalf("%v %+v", err, a)
			}
			if a, err := put("long", skills.ArtifactJSON, []byte(`"`+strings.Repeat("x", 500)+`"`), 13); err != nil || len([]rune(a.Description)) != skills.MaxArtifactSummary {
				t.Fatalf("%v %d", err, len(a.Description))
			}
			l, err := s.List(ctx, "demo")
			if err != nil || len(l) != 4 || l[0].ID != "long" || l[3].ID != "shot" {
				t.Fatalf("%v %+v", err, l)
			}
			got, content, err := s.Get(ctx, "demo", "selectors")
			if err != nil || got.Kind != skills.ArtifactJSON || string(content) != `{ "offers" : "text=Offers" }` {
				t.Fatalf("%v %+v %s", err, got, content)
			}
			if _, err := put("selectors", skills.ArtifactJSON, []byte(`1`), 14); err != nil {
				t.Fatal(err)
			}
			if _, content, _ := s.Get(ctx, "demo", "selectors"); string(content) != "1" {
				t.Fatalf("not replaced: %s", content)
			}
			if l, _ := s.List(ctx, "other"); len(l) != 0 {
				t.Fatalf("artifacts leaked across skills: %+v", l)
			}
			if _, _, err := s.Get(ctx, "other", "selectors"); !errors.Is(err, skills.ErrNotFound) {
				t.Fatalf("read another skill's artifact: %v", err)
			}
			if err := s.Delete(ctx, "demo", "notes"); err != nil {
				t.Fatal(err)
			}
			if err := s.Delete(ctx, "demo", "notes"); !errors.Is(err, skills.ErrNotFound) {
				t.Fatal(err)
			}
			if err := s.DeleteAll(ctx, "demo"); err != nil {
				t.Fatal(err)
			}
			if l, _ := s.List(ctx, "demo"); len(l) != 0 {
				t.Fatalf("%+v", l)
			}
		})
	}
}

func TestArtifactAttacks(t *testing.T) {
	t.Parallel()
	for name, mk := range stores(t) {
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			s := mk()
			cases := []struct {
				name    string
				slug    string
				id      string
				kind    string
				content []byte
				err     error
			}{
				{"empty name", "demo", "", skills.ArtifactJSON, []byte("1"), skills.ErrInvalid},
				{"upper case", "demo", "Shot", skills.ArtifactJSON, []byte("1"), skills.ErrInvalid},
				{"dot first", "demo", ".env", skills.ArtifactJSON, []byte("1"), skills.ErrInvalid},
				{"parent", "demo", "../x", skills.ArtifactJSON, []byte("1"), skills.ErrInvalid},
				{"slash", "demo", "a/b", skills.ArtifactJSON, []byte("1"), skills.ErrInvalid},
				{"backslash", "demo", `a\b`, skills.ArtifactJSON, []byte("1"), skills.ErrInvalid},
				{"nul", "demo", "a\x00", skills.ArtifactJSON, []byte("1"), skills.ErrInvalid},
				{"too long", "demo", strings.Repeat("a", 65), skills.ArtifactJSON, []byte("1"), skills.ErrInvalid},
				{"bad slug", "../demo", "a", skills.ArtifactJSON, []byte("1"), skills.ErrInvalid},
				{"bad kind", "demo", "a", "exe", []byte("1"), skills.ErrInvalid},
				{"not json", "demo", "a", skills.ArtifactJSON, []byte("{"), skills.ErrInvalid},
				{"not png", "demo", "a", skills.ArtifactPNG, []byte("<svg onload=x>"), skills.ErrInvalid},
				{"text with nul", "demo", "a", skills.ArtifactText, []byte("a\x00b"), skills.ErrInvalid},
				{"text not utf-8", "demo", "a", skills.ArtifactText, []byte{0xff, 0xfe}, skills.ErrInvalid},
				{"oversized", "demo", "a", skills.ArtifactText, bytes.Repeat([]byte("a"), skills.MaxArtifactBytes+1), skills.ErrArtifactTooLarge},
			}
			for _, c := range cases {
				t.Run(c.name, func(t *testing.T) {
					if _, err := s.Put(ctx, c.slug, skills.SkillArtifact{ID: c.id, Kind: c.kind, SavedAt: 1}, c.content); !errors.Is(err, c.err) {
						t.Fatalf("err %v, want %v", err, c.err)
					}
				})
			}
			if l, _ := s.List(ctx, "demo"); len(l) != 0 {
				t.Fatalf("refused artifacts stored: %+v", l)
			}
			if _, err := s.Put(ctx, "demo", skills.SkillArtifact{ID: "a", Kind: skills.ArtifactText, SavedAt: 1}, bytes.Repeat([]byte("a"), skills.MaxArtifactBytes)); err != nil {
				t.Fatalf("an artifact at the cap was refused: %v", err)
			}
		})
	}
}

func TestArtifactEviction(t *testing.T) {
	t.Parallel()
	for name, mk := range stores(t) {
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			s := mk()
			for i := range skills.MaxArtifacts + 5 {
				if _, err := s.Put(ctx, "demo", skills.SkillArtifact{ID: fmt.Sprintf("a%02d", i), Kind: skills.ArtifactJSON, SavedAt: 100}, []byte("1")); err != nil {
					t.Fatal(err)
				}
			}
			l, _ := s.List(ctx, "demo")
			if len(l) != skills.MaxArtifacts || l[0].ID != "a05" {
				t.Fatalf("got %d artifacts starting at %s, want the newest %d", len(l), l[0].ID, skills.MaxArtifacts)
			}
			if err := s.DeleteAll(ctx, "demo"); err != nil {
				t.Fatal(err)
			}
			mib := bytes.Repeat([]byte("a"), skills.MaxArtifactBytes)
			for i := range 10 {
				if _, err := s.Put(ctx, "demo", skills.SkillArtifact{ID: fmt.Sprintf("b%d", i), Kind: skills.ArtifactText, SavedAt: int64(200 - i)}, mib); err != nil {
					t.Fatal(err)
				}
			}
			l, _ = s.List(ctx, "demo")
			var total int64
			for _, a := range l {
				total += a.SizeBytes
			}
			if total > skills.MaxArtifactsBytes || len(l) != skills.MaxArtifactsBytes/skills.MaxArtifactBytes || l[0].ID != "b2" {
				t.Fatalf("total %d over %d artifacts starting at %s", total, len(l), l[0].ID)
			}
		})
	}
}

func FuzzArtifactID(f *testing.F) {
	f.Add("selectors", "json")
	f.Add("shot.png", "png")
	f.Add("../x", "text")
	f.Add("a.json", "json")
	f.Fuzz(func(t *testing.T, name, kind string) {
		id, err := skills.ArtifactID(name, kind)
		if err != nil {
			return
		}
		if !skills.ValidArtifactID(id) || strings.ContainsAny(id, "/\\\x00") || strings.HasPrefix(id, ".") {
			t.Fatalf("accepted %q as %q", name, id)
		}
	})
}

const artifactSkill = `import { fn, artifacts } from "popcan"
export const keep = fn({ why: "Keep state", needs: ["artifacts"] }, () => {
  const before = artifacts.json("state", { n: 0 })
  artifacts.save("state", { n: before.n + 1 })
  artifacts.text("notes", "line one\nline two")
  return { before, notes: artifacts.text("notes"), missing: artifacts.text("nope") }
})
export const shot = fn({ why: "Screenshot", needs: ["artifacts", "devices"] }, () => artifacts.screenshot("screen"))
export const shotNoDevices = fn({ why: "Screenshot without devices", needs: ["artifacts"] }, () => artifacts.screenshot("screen"))
export const badName = fn({ why: "Bad name", needs: ["artifacts"] }, () => artifacts.save("../etc/passwd", 1))
export const tooBig = fn({ why: "Too big", needs: ["artifacts"] }, () => artifacts.text("big", "x".repeat(1100000)))
export const undeclared = fn({ why: "Undeclared" }, () => artifacts.save("x", 1))
`

func TestArtifactBindings(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	if _, err := e.svc.Save(ctx, "demo", scripthost.Files{"index.ts": artifactSkill}, "x", "Owner"); err != nil {
		t.Fatal(err)
	}
	hooks := skills.Hooks{RunID: "run_7"}
	for i, want := range []string{
		`{"before":{"n":0},"missing":null,"notes":"line one\nline two"}`,
		`{"before":{"n":1},"missing":null,"notes":"line one\nline two"}`,
	} {
		out, err := e.svc.Call(ctx, owner, "demo#keep", nil, hooks)
		var got, exp any
		_ = json.Unmarshal(out, &got)
		_ = json.Unmarshal([]byte(want), &exp)
		if err != nil || fmt.Sprint(got) != fmt.Sprint(exp) {
			t.Fatalf("run %d: %v %s", i, err, out)
		}
	}
	if _, err := e.svc.Call(ctx, owner, "demo#shot", nil, hooks); err != nil {
		t.Fatal(err)
	}
	l, err := e.svc.ListArtifacts(ctx, "demo")
	if err != nil || len(l) != 3 || l[2].Name != "state.json" || l[2].RunID != "run_7" || l[2].SavedAt != clock().Unix() || l[1].Name != "screen.png" {
		t.Fatalf("%v %+v", err, l)
	}
	if _, content, err := e.svc.GetArtifact(ctx, "demo", "screen"); err != nil || !bytes.HasPrefix(content, []byte("\x89PNG")) {
		t.Fatal(err)
	}
	for fn, want := range map[string]error{
		"shotNoDevices": scripthost.ErrCapability,
		"badName":       scripthost.ErrScript,
		"tooBig":        scripthost.ErrTooLarge,
		"undeclared":    scripthost.ErrCapability,
	} {
		if _, err := e.svc.Call(ctx, owner, "demo#"+fn, nil, hooks); !errors.Is(err, want) {
			t.Errorf("%s: err %v, want %v", fn, err, want)
		}
	}
	if _, err := e.svc.Call(ctx, owner, "demo#shot", nil, skills.Hooks{Display: 9999}); !errors.Is(err, scripthost.ErrScript) {
		t.Fatalf("a screenshot on an unknown display: %v", err)
	}
	if err := e.svc.Delete(ctx, "demo", "Owner"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.svc.GetArtifact(ctx, "demo", "state"); !errors.Is(err, skills.ErrNotFound) {
		t.Fatalf("artifacts outlived their skill: %v", err)
	}
}

func TestArtifactsInTestsStayInMemory(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	files := scripthost.Files{
		"index.ts": artifactSkill,
		"index.test.ts": `import { test, expect } from "popcan/test"
import { keep, shot } from "./index"
test("keeps", async () => { expect((await keep({})).before.n).toBe(0); expect((await keep({})).before.n).toBe(1) })
test("shoots", async () => { expect((await shot({})).name).toBe("screen.png") })
`,
	}
	if _, err := e.svc.Save(ctx, "demo", files, "x", "Owner"); err != nil {
		t.Fatal(err)
	}
	run, err := e.svc.Test(ctx, "demo")
	if err != nil || run.Error != "" || len(run.Results) != 2 || !run.Results[0].OK || !run.Results[1].OK {
		t.Fatalf("%v %+v", err, run)
	}
	if l, _ := e.svc.ListArtifacts(ctx, "demo"); len(l) != 0 {
		t.Fatalf("a test wrote artifacts to the database: %+v", l)
	}
}
