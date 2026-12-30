package app

import (
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/packs"
	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/packs/sources"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/takes"
)

const (
	leafApp  = "com.greenleaf.example"
	leafCert = "5f1c0d2b7a9e4c83b6f05d1e2a7c9b40d3e8f6a1c5b2970e4d8f3a6b1c7e9052"
	leafCode = "files/apps/" + leafApp + "/"
)

var packGitEnv = []string{
	"PATH=" + os.Getenv("PATH"), "HOME=/nonexistent", "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0",
	"GIT_AUTHOR_NAME=Ada", "GIT_AUTHOR_EMAIL=ada@example.org", "GIT_COMMITTER_NAME=Ada", "GIT_COMMITTER_EMAIL=ada@example.org",
}

// packHost is a repository of packs on this machine, read over https as any other.
type packHost struct {
	t   *testing.T
	dir string
	url string
}

func newPackHost(t *testing.T) (*packHost, Option) {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), "git", "--exec-path").Output()
	if err != nil {
		t.Skip("git is not installed")
	}
	backend := filepath.Join(strings.TrimSpace(string(out)), "git-http-backend")
	if _, err := os.Stat(backend); err != nil {
		t.Skip("git-http-backend is not installed")
	}
	root := t.TempDir()
	h := &packHost{t: t, dir: filepath.Join(root, "packs.git")}
	srv := httptest.NewTLSServer(&cgi.Handler{Path: backend, Stderr: io.Discard, Env: append(slices.Clone(packGitEnv),
		"GIT_PROJECT_ROOT="+root, "GIT_HTTP_EXPORT_ALL=1", "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=safe.directory", "GIT_CONFIG_VALUE_0=*")})
	t.Cleanup(srv.Close)
	h.url = srv.URL + "/packs.git"
	h.git("init", "-q", "-b", "main", h.dir)
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	return h, func(a *App) { a.packHost = roots }
}

func (h *packHost) git(args ...string) {
	h.t.Helper()
	cmd := exec.CommandContext(h.t.Context(), "git", args...)
	cmd.Env = packGitEnv
	if len(args) > 0 && args[0] != "init" {
		cmd.Dir = h.dir
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		h.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func (h *packHost) commit() {
	h.t.Helper()
	h.git("add", "-A")
	h.git("commit", "-q", "-m", "change")
}

func (h *packHost) edit(rel string, change func(string) string) {
	h.t.Helper()
	at := filepath.Join(h.dir, packfile.Folder, leaf, rel)
	b, err := os.ReadFile(at)
	if err != nil {
		h.t.Fatal(err)
	}
	next := change(string(b))
	if next == string(b) {
		h.t.Fatalf("%s did not change", rel)
	}
	if err := os.WriteFile(at, []byte(next), 0o600); err != nil {
		h.t.Fatal(err)
	}
}

func (h *packHost) withdraw(text string) {
	h.t.Helper()
	h.git("checkout", "-q", "--orphan", "withdrawn")
	h.git("rm", "-rfq", ".")
	if err := os.WriteFile(filepath.Join(h.dir, packfile.WithdrawnFile), []byte(text), 0o600); err != nil {
		h.t.Fatal(err)
	}
	h.commit()
	h.git("checkout", "-q", "main")
}

func swap(old, next string) func(string) string {
	return func(s string) string { return strings.Replace(s, old, next, 1) }
}

// do asks as the owner and reads the answer into out.
func (e *signInEnv) do(method, path string, in, out any) {
	e.t.Helper()
	body := ""
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			e.t.Fatal(err)
		}
		body = string(b)
	}
	req, err := http.NewRequestWithContext(e.t.Context(), method, e.srv.URL+path, strings.NewReader(body))
	if err != nil {
		e.t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+e.owner)
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	b, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode >= 300 {
		e.t.Fatalf("%s %s: %d %s %v", method, path, res.StatusCode, b, err)
	}
	if out != nil {
		if err := json.Unmarshal(b, out); err != nil {
			e.t.Fatal(err)
		}
	}
}

func (e *signInEnv) hasLeaf() {
	e.t.Helper()
	waitSkills(e.t, e.a)
	e.dev.Update(func(st *deviceapitest.State) {
		st.Packages = append(st.Packages, deviceapi.Package{Package: leafApp, VersionCode: 81500, VersionName: "8.15.0", Signers: []string{leafCert}, Enabled: true})
		st.Apps = append(st.Apps, deviceapi.App{Package: leafApp, Label: "Greenleaf"})
	})
	if err := e.a.Workspaces.Refresh(e.t.Context()); err != nil {
		e.t.Fatal(err)
	}
}

func TestATakeNamesTheAppItWasMadeWith(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	e.hasLeaf()
	ctx := t.Context()
	code := map[string]string{"index.ts": `import { devices, fn } from "popcan"
export const meta = { name: "Greenleaf", app: "com.greenleaf.example", needs: ["devices", "apps:com.greenleaf.example"] }
export const size = fn({ why: "Look", needs: ["devices", "apps:com.greenleaf.example"] }, () => JSON.stringify(devices.tree(0)).length > 0)
`}
	sk := e.a.Agents.Skills
	if _, err := sk.Save(ctx, leaf, code, "Mine", "Owner"); err != nil {
		t.Fatal(err)
	}
	take := func(scratch bool) (takes.Take, error) {
		t.Helper()
		r, err := e.a.Agents.Runs.Submit(ctx, runs.Request{Ref: leaf + "#size", Caller: skills.Caller{Kind: "owner"}, CallerLabel: "You", Scratch: scratch})
		if err == nil {
			r, err = e.a.Agents.Runs.Wait(ctx, r.ID, time.Minute)
		}
		if err != nil || r.Status != runs.StatusDone {
			t.Fatalf("%+v %v", r, err)
		}
		return sk.Take(ctx, r.Work, r.ID)
	}
	if _, err := take(false); !errors.Is(err, skills.ErrInvalid) {
		t.Fatal(err)
	}
	got, err := take(true)
	if err != nil || got.App == nil || *got.App != (takes.App{Version: "8.15.0", Code: 81500, Language: "en"}) || string(got.Returns) != "true" || len(got.Calls) == 0 {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestAPackFromItsSourceToItsEnd(t *testing.T) {
	t.Parallel()
	host, with := newPackHost(t)
	example := filepath.Join("..", "packs", "packfile", "testdata", "example", packfile.Folder)
	if err := os.CopyFS(filepath.Join(host.dir, packfile.Folder), os.DirFS(example)); err != nil {
		t.Fatal(err)
	}
	host.commit()

	e := newSignInEnv(t, with)
	e.hasLeaf()
	agents := e.fullToken("*")

	var src sources.Source
	e.do(http.MethodPost, packsAt+"/sources", sources.Add{Name: "Friends", Address: host.url, Access: sources.Public}, &src)
	if src.Packs != 1 || src.Error != "" || src.Commit == "" {
		t.Fatalf("%+v", src)
	}
	at := packsAt + "/" + src.ID + "/" + leaf
	card := func() (v packs.View) {
		t.Helper()
		e.do(http.MethodGet, at, nil, &v)
		return v
	}
	rests := func(want packs.State) packs.View {
		t.Helper()
		for end := time.Now().Add(time.Minute); ; time.Sleep(30 * time.Millisecond) {
			v := card()
			if v.State == packs.Adding && time.Now().Before(end) && !slices.ContainsFunc(v.Steps, func(s packs.Step) bool { return s.State == "asks" }) {
				continue
			}
			if v.State != want {
				t.Fatalf("%s instead of %s: %+v\n%s", v.State, want, v, e.log)
			}
			return v
		}
	}
	look := func() {
		t.Helper()
		e.do(http.MethodPost, packsAt+"/sources/"+src.ID+"/look", nil, &src)
		if src.Error != "" || src.ListBroken {
			t.Fatalf("%+v", src)
		}
	}
	files := func() map[string]string {
		t.Helper()
		code, _, _, err := e.a.Agents.Skills.WorkingCode(skillsOwner, leaf)
		if err != nil {
			t.Fatal(err)
		}
		return code
	}
	run := func(token string) (int, string) {
		t.Helper()
		return e.ask(token, http.MethodPost, "/api/v1/skills/"+leaf+"/functions/promos/run", `{"waitMs":20000}`)
	}

	var rows []packs.Row
	e.do(http.MethodGet, packsAt+"?app="+leafApp, nil, &rows)
	if len(rows) != 1 || rows[0].Source != src.ID || rows[0].State != packs.Free || rows[0].Mark != "source" || rows[0].Fits != "" {
		t.Fatalf("%+v", rows)
	}
	v := card()
	if v.AppHere != "8.15.0" || len(v.Notes) != 0 || len(v.Failing) != 0 || len(v.Can.Functions) == 0 || len(v.Settings) != 1 || v.SourceName != "Friends" {
		t.Fatalf("%+v", v)
	}
	e.do(http.MethodPost, packsAt+"/notice", map[string]int{"version": packs.NoticeVersion}, nil)
	// The workspace begins with an example skill for the same app, which gives way.
	if !v.OwnSkill {
		t.Fatalf("%+v", v)
	}
	e.do(http.MethodPost, at+"/add", packs.Yes{Digest: v.Digest, CardHash: v.CardHash, Replace: true, Settings: map[string]any{"only": "milk"}}, nil)
	v = rests(packs.Failed)
	if last := v.Steps[slices.IndexFunc(v.Steps, func(s packs.Step) bool { return s.State == "failed" })]; last.Name != "first" || v.Installed != 7 {
		t.Fatalf("%+v", v.Steps)
	}
	// The phone of the test has no screen of this app, so only the first run is left out.
	e.do(http.MethodPost, at+"/step", packs.StepDo{Name: "first", Do: "skip"}, nil)
	if v = rests(packs.Added); v.Installed != 7 || v.Waiting != 0 || len(v.Changes) != 0 {
		t.Fatalf("%+v", v)
	}
	sk, err := e.a.Agents.Skills.Get(t.Context(), leaf)
	if err != nil || len(sk.Functions) != 2 || slices.ContainsFunc(sk.Functions, func(f skills.Function) bool { return f.Status != "approved" }) {
		t.Fatalf("%+v %v", sk, err)
	}
	set, err := e.a.Agents.Skills.Settings(t.Context(), leaf)
	if err != nil || len(set) != 1 || set[0].Value != "milk" {
		t.Fatalf("%+v %v", set, err)
	}
	if o, ok := e.a.packs.Load().Origin(t.Context(), leaf); !ok || o.SourceName != "Friends" || o.Version != 7 {
		t.Fatalf("%+v %v", o, ok)
	}
	var begun runs.SkillRun
	if c, b := run(agents); c != http.StatusOK || json.Unmarshal([]byte(b), &begun) != nil || begun.ID == "" {
		t.Fatal(c, b)
	}

	save := func(name, old, next string) {
		t.Helper()
		mine := files()
		if mine[name] = swap(old, next)(mine[name]); mine[name] == files()[name] {
			t.Fatalf("%s did not change", name)
		}
		if _, err := e.a.Agents.Skills.Save(t.Context(), leaf, mine, "Mine", "Owner"); err != nil {
			t.Fatal(err)
		}
	}
	save("widgets.tsx", "Promos now", "My promos")
	host.edit("pack.yaml", swap("version: 7", "version: 8"))
	host.edit(leafCode+"types.ts", func(s string) string { return s + "\nexport type Word = string\n" })
	host.commit()
	look()
	v = card()
	if v.Waiting != 8 || v.Installed != 7 || len(v.Changes) != 2 || slices.ContainsFunc(v.Changes, func(c packs.Change) bool { return c.Conflict }) || len(v.Failing) != 0 {
		t.Fatalf("%+v", v)
	}
	e.do(http.MethodPost, at+"/update", packs.Yes{Digest: v.Digest, CardHash: v.CardHash}, nil)
	if v = rests(packs.Added); v.Installed != 8 || v.Back != 7 {
		t.Fatalf("%+v", v)
	}
	if f := files(); !strings.Contains(f["widgets.tsx"], "My promos") || !strings.Contains(f["types.ts"], "type Word") {
		t.Fatalf("%v", f)
	}

	host.edit("pack.yaml", swap("version: 8", "version: 9"))
	host.edit(leafCode+"widgets.tsx", swap("Promos now", "Promos today"))
	host.commit()
	look()
	v = card()
	if i := slices.IndexFunc(v.Changes, func(c packs.Change) bool { return c.Conflict }); v.Waiting != 9 || i < 0 || v.Changes[i].Why != "both" || !strings.HasSuffix(v.Changes[i].Path, "widgets.tsx") {
		t.Fatalf("%+v", v)
	}
	clash := v.Changes[slices.IndexFunc(v.Changes, func(c packs.Change) bool { return c.Conflict })].Path
	open, _ := json.Marshal(packs.Yes{Digest: v.Digest, CardHash: v.CardHash})
	if c, b := e.ask(e.owner, http.MethodPost, at+"/update", string(open)); c != http.StatusConflict || !strings.Contains(b, "conflict") {
		t.Fatal(c, b)
	}
	answers := map[string]string{clash: "mine"}
	e.do(http.MethodPost, at+"/card", map[string]any{"choices": answers}, &v)
	e.do(http.MethodPost, at+"/update", packs.Yes{Digest: v.Digest, CardHash: v.CardHash, Choices: answers}, nil)
	if v = rests(packs.Added); v.Installed != 9 {
		t.Fatalf("%+v", v)
	}
	if f := files(); !strings.Contains(f["widgets.tsx"], "My promos") {
		t.Fatalf("%v", f)
	}
	if set, err = e.a.Agents.Skills.Settings(t.Context(), leaf); err != nil || set[0].Value != "milk" {
		t.Fatalf("%+v %v", set, err)
	}

	host.withdraw("- pack: " + leaf + "\n  versions: [9]\n  why: It sent too much.\n  on: 2026-12-30\n")
	look()
	if v = rests(packs.Stopped); v.Withdrawn == nil || v.Withdrawn.Why != "It sent too much." {
		t.Fatalf("%+v", v)
	}
	if c, b := run(agents); c < 400 || !strings.Contains(b, "paused") {
		t.Fatal(c, b)
	}
	if sk, err = e.a.Agents.Skills.Get(t.Context(), leaf); err != nil || sk.Paused != "It sent too much." {
		t.Fatalf("%+v %v", sk, err)
	}
	e.do(http.MethodPost, at+"/anyway", nil, nil)
	if v = rests(packs.Added); !v.Anyway {
		t.Fatalf("%+v", v)
	}
	if c, b := run(agents); c != http.StatusOK {
		t.Fatal(c, b)
	}

	e.do(http.MethodDelete, at+"?data=true", nil, nil)
	if _, err := e.a.Agents.Skills.Get(t.Context(), leaf); !errors.Is(err, skills.ErrNotFound) {
		t.Fatal(err)
	}
	if v = card(); v.State != packs.Free || v.Fits != "withdrawn" {
		t.Fatalf("%+v", v)
	}
	e.do(http.MethodDelete, packsAt+"/sources/"+src.ID, nil, nil)
	e.do(http.MethodGet, packsAt+"?app="+leafApp, nil, &rows)
	if len(rows) != 0 {
		t.Fatalf("%+v", rows)
	}
}
