package skills_test

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agentdata"
	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/declare"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/skillfiles"
	"github.com/popcan-app/popcan/internal/skills"
)

const (
	shopSlug    = "com-example-shop"
	declareCode = `import { fn, signin, storage, s } from "popcan"
import { account } from "./stash"
export const meta = { name: "Shop", app: "com.example.shop", needs: ["devices.control", "storage", "apps:com.example.shop"] }
const needs = ["devices.control", "storage", "apps:com.example.shop"]
export const login = fn({ why: "Sign in", mutates: true, needs }, () => signin.request({ slot: account.key, reason: "To read" }).fields.join())
export const whole = fn({ why: "Sign in", mutates: true, needs }, () => signin.request({ slot: account, reason: "To read" }).fields.join())
export const unknown = fn({ why: "Sign in", mutates: true, needs }, () => signin.request({ slot: "bank", reason: "To read" }))
export const elsewhere = fn({ why: "Sign in", mutates: true, needs }, () => signin.request({ slot: "shop", app: "com.example.bank", reason: "To read" }))
export const cardFree = fn({ why: "Pay", mutates: true, needs }, () => signin.request({ slot: "shop-card", reason: "To pay" }).fields.join())
export const cardPays = fn({ why: "Pay", mutates: true, risk: ["pays"], needs }, () => signin.request({ slot: "shop-card", reason: "To pay" }).fields.join())
export const files = fn({ why: "Keep a file", mutates: true, needs }, () => {
  storage.write("invoices/2026/a.txt", "one ")
  storage.write("invoices/2026/a.txt", "two", { append: true })
  storage.write("b.bin", "AAEC", { encoding: "base64" })
  return [storage.read("invoices/2026/a.txt").data, storage.read("b.bin", { encoding: "base64" }).data, storage.list("invoices/**").map((f) => f.path).join(), storage.stat("nope"), storage.remove("b.bin"), storage.list().length]
})
export const escape = fn({ why: "Break out", mutates: true, needs, params: s.object({ path: s.string() }) }, (p: { path: string }) => storage.write(p.path, "x"))
export const noNeed = fn({ why: "No need" }, () => storage.list())
`
	stashTS   = "import { stash } from \"popcan\"\nexport const account = stash.defineAccount({ key: \"shop\", title: \"Shop account\" })\nexport const card = stash.defineCard({ key: \"shop-card\", title: \"Shop card\" })\n"
	networkTS = "import { network } from \"popcan\"\nexport const net = network.defineNetwork({ exitCountry: \"DE\", transport: \"cellular\" })\n"
	mediaTS   = "import { media } from \"popcan\"\nexport default media.defineMedia({ camera: \"disabled\", display: { width: 1280, height: 720, dpi: 240 } })\n"
	backupTS  = "import { storage } from \"popcan\"\nexport const backup = storage.defineBackup({ storage: [\"invoices/**\"], apps: [{ paths: [\"data/files/notes.db\"] }] })\n"
)

var declaring = scripthost.Files{"index.ts": declareCode, "stash.ts": stashTS, "network.ts": networkTS, "media.ts": mediaTS, "backup.ts": backupTS}

type declareEnv struct {
	svc     *skills.Service
	signIns *askedSignIns
	asks    *owns
	blocked string
	filled  []string
	storage *skillfiles.Store
}

func newDeclareEnv(t *testing.T) *declareEnv {
	t.Helper()
	st := newStore(t)
	t.Cleanup(func() { _ = st.Close() })
	data := agentdata.New(t.TempDir(), clock)
	t.Cleanup(func() { _ = data.Close() })
	e := &declareEnv{signIns: &askedSignIns{}, asks: &owns{}, storage: skillfiles.New(t.TempDir(), skillfiles.DefaultLimits)}
	e.svc = skills.New(skills.MemoryRepo(clock), st.Q, runnertest.New(t), skills.Deps{
		Devices: fake.New(), Data: data, SignIns: e.signIns, Asks: e.asks, Storage: e.storage,
		SlotFilled: func(_ context.Context, key string) bool { return slices.Contains(e.filled, key) },
		NetworkReady: func(_ context.Context, ns []declare.DeclaredNetwork) string {
			if len(ns) != 1 || ns[0].App != "com.example.shop" {
				t.Errorf("%+v", ns)
			}
			return e.blocked
		},
		Hide: func(b []byte) []byte { return []byte(strings.ReplaceAll(string(b), "hunter2", "***")) },
	}, clock)
	return e
}

func (e *declareEnv) save(t *testing.T, files scripthost.Files) {
	t.Helper()
	if _, err := e.svc.Save(t.Context(), shopSlug, files, "Edit", "Owner"); err != nil {
		t.Fatal(err)
	}
}

func TestDeclarationsWaitForTheOwner(t *testing.T) {
	t.Parallel()
	e := newDeclareEnv(t)
	ctx := t.Context()
	changed := 0
	e.svc.OnDeclared(func(context.Context) { changed++ })
	e.save(t, declaring)
	rv, err := e.svc.Review(ctx, shopSlug)
	if err != nil {
		t.Fatal(err)
	}
	all := strings.Join(rv.Declared.Added, "\n")
	for _, want := range []string{"Shop account", "Shop card", "DE", "camera", "invoices/**", "data/files/notes.db", "1280"} {
		if !strings.Contains(all, want) {
			t.Errorf("the review does not name %s:\n%s", want, all)
		}
	}
	if len(rv.Missed) != 1 || !strings.Contains(rv.Missed[0], "mobile data") {
		t.Errorf("cellular is not reported: %q", rv.Missed)
	}
	if f, err := e.svc.InForce(ctx); err != nil || len(f) != 0 {
		t.Fatalf("in force before the owner agreed: %+v %v", f, err)
	}
	if _, ok := e.svc.Geometry(ctx, shopSlug); ok {
		t.Fatal("a screen before the owner agreed")
	}
	before := changed
	approveAll(t, e.svc, shopSlug)
	f, err := e.svc.InForce(ctx)
	if err != nil || len(f[shopSlug].Slots) != 2 || skills.NetworkFor(f)["com.example.shop"].ExitCountry != "DE" || skills.MediaFor(f)["com.example.shop"].Camera != declare.MediaDisabled || changed == before {
		t.Fatalf("%+v %v after %d changes", f, err, changed-before)
	}
	if d, ok := e.svc.Geometry(ctx, shopSlug); !ok || d.Width != 1280 {
		t.Fatalf("%+v", d)
	}
}

func TestOnlyAWideningWaits(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, file, from, to string
		applied              bool
	}{
		{"another country", "network.ts", `"DE"`, `"FR"`, false},
		{"another app file", "backup.ts", "notes.db", "keys.db", false},
		{"a new slot", "stash.ts", `"shop-card"`, `"bank-card"`, false},
		{"fewer files", "backup.ts", `storage: ["invoices/**"], `, "", true},
		{"a comment", "network.ts", "export", "// why\nexport", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newDeclareEnv(t)
			files := maps.Clone(declaring)
			files["index.ts"], _, _ = strings.Cut(declareCode, "export const noNeed")
			e.save(t, files)
			approveAll(t, e.svc, shopSlug)
			before, _ := e.svc.InForce(t.Context())
			src := strings.Replace(declaring[tc.file], tc.from, tc.to, 1)
			if src == declaring[tc.file] {
				t.Fatal("nothing changed")
			}
			if _, problems, err := e.svc.SaveDraft(t.Context(), agent, "Agent", shopSlug, []skills.FileChange{{Path: tc.file, Content: &src}}, false, "Edit"); err != nil {
				t.Fatal(err, problems)
			}
			res, err := e.svc.ApplyDraft(t.Context(), agent, "Agent", shopSlug, "")
			if err != nil || res.Applied != tc.applied {
				t.Fatalf("%+v %v", res, err)
			}
			if after, _ := e.svc.InForce(t.Context()); !tc.applied && after[shopSlug].Encode() != before[shopSlug].Encode() {
				t.Fatalf("in force without the owner: %s", after[shopSlug].Encode())
			}
		})
	}
}

func TestASharedSlotIsNamed(t *testing.T) {
	t.Parallel()
	e := newDeclareEnv(t)
	e.save(t, declaring)
	approveAll(t, e.svc, shopSlug)
	other := scripthost.Files{
		"index.ts": module(map[string]string{"a": ":1"}) + `export const meta = { name: "Other", app: "com.example.other" }`,
		"stash.ts": strings.Replace(stashTS, "Shop account", "The same account", 1),
	}
	if _, err := e.svc.Save(t.Context(), "com-example-other", other, "Start", "Owner"); err != nil {
		t.Fatal(err)
	}
	rv, err := e.svc.Review(t.Context(), "com-example-other")
	if err != nil || !slices.ContainsFunc(rv.Declared.Added, func(l string) bool {
		return strings.Contains(l, "slot shop ") && strings.Contains(l, shopSlug)
	}) {
		t.Fatalf("%q %v", rv.Declared.Added, err)
	}
}

func TestBadDeclarationsAreRefused(t *testing.T) {
	t.Parallel()
	for name, src := range map[string]string{
		"another app": strings.Replace(networkTS, `{ exit`, `{ app: "com.example.bank", exit`, 1),
		"a parent":    strings.Replace(backupTS, "invoices/**", "../keys", 1),
		"a code":      strings.Replace(stashTS, `key: "shop",`, `key: "shop", fields: ["password", "otp"],`, 1),
		"unknown":     strings.Replace(mediaTS, "camera", "kamera", 1),
	} {
		t.Run(name, func(t *testing.T) {
			e := newDeclareEnv(t)
			files := maps.Clone(declaring)
			files[map[string]string{"another app": "network.ts", "a parent": "backup.ts", "a code": "stash.ts", "unknown": "media.ts"}[name]] = src
			if _, err := e.svc.Save(t.Context(), shopSlug, files, "Start", "Owner"); !errors.Is(err, skills.ErrInvalid) {
				t.Fatal(err)
			}
		})
	}
}

func TestSignInThroughASlot(t *testing.T) {
	t.Parallel()
	e := newDeclareEnv(t)
	e.save(t, declaring)
	approveAll(t, e.svc, shopSlug)
	for _, tc := range []struct {
		fn, out, says string
		asks          int
	}{
		{"login", `"login,password"`, "", 0},
		{"whole", `"login,password"`, "", 0},
		{"unknown", "", "has not approved", 0},
		{"elsewhere", "", "is not for com.example.bank", 0},
		{"cardFree", "", "pays", 0},
		{"cardPays", `"card cvc,card expiry,card holder,card number"`, "", 1},
	} {
		t.Run(tc.fn, func(t *testing.T) {
			e.asks.asked = nil
			out, err := e.svc.Call(t.Context(), owner, shopSlug+"#"+tc.fn, nil, skills.Hooks{RunID: "run_1"})
			if string(out) != tc.out || (err != nil) != (tc.says != "") || err != nil && !strings.Contains(err.Error(), tc.says) {
				t.Fatalf("%s %v", out, err)
			}
			if len(e.asks.asked) != tc.asks || tc.asks == 1 && !e.asks.asked[0].OnlyOwner {
				t.Fatalf("%+v", e.asks.asked)
			}
		})
	}
	t.Run("the owner says no", func(t *testing.T) {
		e.asks.answers, e.signIns.asked = map[string]error{skills.AskPay: skills.ErrRefused}, nil
		if out, err := e.svc.Call(t.Context(), owner, shopSlug+"#cardPays", nil, skills.Hooks{RunID: "run_1"}); err == nil || len(e.signIns.asked) != 0 {
			t.Fatalf("%s %v", out, err)
		}
	})
}

func TestStorageOfASkill(t *testing.T) {
	t.Parallel()
	e := newDeclareEnv(t)
	e.save(t, declaring)
	approveAll(t, e.svc, shopSlug)
	ctx := t.Context()
	out, err := e.svc.Call(ctx, owner, shopSlug+"#files", nil, skills.Hooks{})
	if err != nil || string(out) != `["one two","AAEC","invoices/2026/a.txt",null,true,1]` {
		t.Fatalf("%s %v", out, err)
	}
	for _, p := range []string{"../x", "/etc/x", "a/../../x", ".hidden", "a//b", "a\\b", ""} {
		if out, err := e.svc.Call(ctx, owner, shopSlug+"#escape", pathParams(p), skills.Hooks{}); !errors.Is(err, scripthost.ErrScript) {
			t.Errorf("%q: %s %v", p, out, err)
		}
	}
	if _, err := e.svc.Call(ctx, owner, shopSlug+"#noNeed", nil, skills.Hooks{}); !errors.Is(err, scripthost.ErrCapability) {
		t.Error(err)
	}
}

func TestARunWaitsForItsNetwork(t *testing.T) {
	t.Parallel()
	e := newDeclareEnv(t)
	e.save(t, declaring)
	approveAll(t, e.svc, shopSlug)
	e.blocked = "no exit in DE is up"
	if out, err := e.svc.Call(t.Context(), owner, shopSlug+"#files", nil, skills.Hooks{}); !errors.Is(err, scripthost.ErrScript) || !strings.Contains(err.Error(), e.blocked) {
		t.Fatalf("%s %v", out, err)
	}
}

func pathParams(p string) json.RawMessage {
	b, _ := json.Marshal(map[string]string{"path": p})
	return b
}

func otherSkill(files scripthost.Files) scripthost.Files {
	out := maps.Clone(files)
	out["index.ts"] = module(map[string]string{"a": ":1"}) + `export const meta = { name: "Other", app: "com.example.other", apps: ["com.example.shop"] }`
	return out
}

func TestAFilledSlotIsNamedInTheReview(t *testing.T) {
	t.Parallel()
	e := newDeclareEnv(t)
	e.filled = []string{"shop"}
	e.save(t, declaring)
	rv, err := e.svc.Review(t.Context(), shopSlug)
	if err != nil || !slices.ContainsFunc(rv.Declared.Added, func(l string) bool {
		return strings.Contains(l, "slot shop ") && strings.Contains(l, "already filled")
	}) {
		t.Fatalf("the review does not say that a saved entry comes with the slot: %q %v", rv.Declared.Added, err)
	}
	approveAll(t, e.svc, shopSlug)
	if rv, err = e.svc.Review(t.Context(), shopSlug); err != nil || strings.Contains(strings.Join(rv.Declared.Added, "\n"), "already filled") {
		t.Fatalf("said again about its own slot: %q %v", rv.Declared.Added, err)
	}
}

func TestASlotOfAnotherKindIsNamedInTheReview(t *testing.T) {
	t.Parallel()
	e := newDeclareEnv(t)
	e.save(t, declaring)
	approveAll(t, e.svc, shopSlug)
	if _, err := e.svc.Save(t.Context(), "com-example-other", otherSkill(scripthost.Files{"stash.ts": strings.Replace(stashTS, "defineAccount", "defineSecret", 1)}), "Start", "Owner"); err != nil {
		t.Fatal(err)
	}
	rv, err := e.svc.Review(t.Context(), "com-example-other")
	if err != nil || !slices.ContainsFunc(rv.Declared.Added, func(l string) bool {
		return strings.Contains(l, "slot shop ") && strings.Contains(l, "will not work") && strings.Contains(l, shopSlug)
	}) {
		t.Fatalf("%q %v", rv.Declared.Added, err)
	}
}

func TestSkillsThatDisagreeAboutAnApp(t *testing.T) {
	t.Parallel()
	e := newDeclareEnv(t)
	files := maps.Clone(declaring)
	files["media.ts"] = strings.Replace(mediaTS, `camera: "disabled"`, `camera: "onDemand"`, 1)
	e.save(t, files)
	approveAll(t, e.svc, shopSlug)
	other := otherSkill(scripthost.Files{
		"network.ts": "import { network } from \"popcan\"\nexport const net = network.defineNetwork({ app: \"com.example.shop\", transport: \"offline\", inspect: false })\n",
		"media.ts":   "import { media } from \"popcan\"\nexport const quiet = media.defineMedia({ app: \"com.example.shop\", camera: \"disabled\", microphone: \"disabled\" })\n",
	})
	if _, err := e.svc.Save(t.Context(), "com-example-other", other, "Start", "Owner"); err != nil {
		t.Fatal(err)
	}
	rv, err := e.svc.Review(t.Context(), "com-example-other")
	said := strings.Join(rv.Declared.Added, "\n")
	for _, want := range []string{shopSlug + " also declares the network of com.example.shop", shopSlug + " also declares the camera and sound of com.example.shop"} {
		if err != nil || !strings.Contains(said, want) {
			t.Errorf("the review does not say %q: %s %v", want, said, err)
		}
	}
	approveAll(t, e.svc, "com-example-other")
	all, err := e.svc.InForce(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if n := skills.NetworkFor(all)["com.example.shop"]; n.Transport != declare.Offline || n.Inspect == nil || *n.Inspect {
		t.Errorf("an approved limit does not hold: %+v", n)
	}
	if m := skills.MediaFor(all)["com.example.shop"]; m.Camera != declare.MediaDisabled || m.Microphone != declare.MediaDisabled || m.Display == nil {
		t.Errorf("an approved limit does not hold: %+v", m)
	}
}

func TestARunKeepsNoFilesForADeletedSkill(t *testing.T) {
	t.Parallel()
	e := newDeclareEnv(t)
	files := maps.Clone(declaring)
	files["index.ts"] = strings.Replace(declareCode, `export const noNeed`, `export const late = fn({ why: "Keep", mutates: true, needs }, () => { signin.request({ slot: "shop", reason: "To read" }); storage.write("late.txt", "x") })
export const noNeed`, 1)
	e.save(t, files)
	approveAll(t, e.svc, shopSlug)
	e.signIns.before = func() {
		if err := e.svc.Delete(t.Context(), shopSlug, "Owner"); err != nil {
			t.Error(err)
		}
	}
	_, err := e.svc.Call(t.Context(), owner, shopSlug+"#late", nil, skills.Hooks{RunID: "run_1"})
	if list, _ := e.storage.Files(shopSlug); err == nil || len(list) != 0 {
		t.Fatalf("a run wrote for a skill that is gone: %+v %v", list, err)
	}
}

func TestASharedDeclarationWaitsToo(t *testing.T) {
	t.Parallel()
	de := newDeclareEnv(t)
	e := env{svc: de.svc}
	const accounts = "shared/accounts.ts"
	src := "import { stash } from \"popcan\"\nexport const account = stash.defineAccount({ key: \"shop\", title: \"Shop account\" })\n"
	put(t, e, map[string]string{accounts: src})
	files := maps.Clone(declaring)
	files["index.ts"] = module(map[string]string{"a": ":1"}) + `export const meta = { name: "Shop", app: "com.example.shop" }`
	files["stash.ts"] = "export { account } from \"../../shared/accounts\"\n"
	de.save(t, files)
	approveAll(t, de.svc, shopSlug)
	if f, err := de.svc.InForce(t.Context()); err != nil || len(f[shopSlug].Slots) != 1 {
		t.Fatalf("%+v %v", f, err)
	}
	draftFiles(t, e, agent, map[string]string{accounts: strings.Replace(src, `"shop"`, `"bank"`, 1)})
	res, err := de.svc.ApplyWorkspace(t.Context(), agent, "Agent", "")
	if err != nil || res.Applied || !res.Review {
		t.Fatalf("a slot changed through shared/ without the owner: %+v %v", res, err)
	}
	if f, _ := de.svc.InForce(t.Context()); f[shopSlug].Slots[0].Key != "shop" {
		t.Fatalf("%+v", f)
	}
}
