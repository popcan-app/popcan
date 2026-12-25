package skills_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"maps"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/popcan-app/popcan/internal/gitssh"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
)

// gitClient is a real git with a real ssh on the owner's computer.
type gitClient struct {
	t   *testing.T
	dir string
	url string
	env []string
}

func gitServer(t *testing.T, e env) *gitClient {
	t.Helper()
	c, _ := gitServerOf(t, e.svc.Clone())
	return c
}

func gitServerOf(t *testing.T, repo gitssh.Repository) (*gitClient, *gitssh.Server) {
	t.Helper()
	for _, bin := range []string{"git", "ssh"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skip(bin + " is not installed")
		}
	}
	_, hostKey, _ := ed25519.GenerateKey(rand.Reader)
	host, err := ssh.NewSignerFromKey(hostKey)
	if err != nil {
		t.Fatal(err)
	}
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	mine, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	block, err := ssh.MarshalPrivateKey(priv, "")
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	key := filepath.Join(home, "key")
	if err := os.WriteFile(key, pem.EncodeToMemory(block), 0o600); err != nil {
		t.Fatal(err)
	}
	srv := gitssh.NewServer(gitssh.Options{
		Repo:    repo,
		Limits:  gitssh.Limits{PerMinute: 1000, Handshake: time.Minute, Idle: 5 * time.Minute},
		HostKey: func(context.Context) (ssh.Signer, error) { return host, nil },
		Allowed: func(_ context.Context, k ssh.PublicKey) (string, string, bool) {
			return "gkey_1", "laptop", string(k.Marshal()) == string(mine.PublicKey().Marshal())
		},
	})
	if err := srv.Listen(t.Context(), "127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	_, port, _ := net.SplitHostPort(srv.Addr().String())
	known := filepath.Join(home, "known")
	line := "[127.0.0.1]:" + port + " " + string(ssh.MarshalAuthorizedKey(host.PublicKey()))
	if err := os.WriteFile(known, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	c := &gitClient{t: t, url: "ssh://git@127.0.0.1:" + port + gitssh.RepoPath, env: []string{
		"HOME=" + home, "PATH=" + os.Getenv("PATH"), "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0",
		"GIT_AUTHOR_NAME=Ada", "GIT_AUTHOR_EMAIL=ada@example.com", "GIT_COMMITTER_NAME=Ada", "GIT_COMMITTER_EMAIL=ada@example.com",
		"GIT_SSH_COMMAND=ssh -F /dev/null -i " + key + " -o IdentitiesOnly=yes -o IdentityAgent=none -o UserKnownHostsFile=" + known + " -o StrictHostKeyChecking=yes",
	}}
	c.dir = home
	c.must("clone", "-q", c.url, "work")
	c.dir = filepath.Join(home, "work")
	return c, srv
}

func (c *gitClient) git(args ...string) (string, error) {
	cmd := exec.CommandContext(c.t.Context(), "git", args...)
	cmd.Dir, cmd.Env = c.dir, c.env
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (c *gitClient) must(args ...string) string {
	c.t.Helper()
	out, err := c.git(args...)
	if err != nil {
		c.t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return out
}

func (c *gitClient) write(p, text string) {
	c.t.Helper()
	full := filepath.Join(c.dir, p)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		c.t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(text), 0o600); err != nil {
		c.t.Fatal(err)
	}
}

func (c *gitClient) read(p string) string {
	b, _ := os.ReadFile(filepath.Join(c.dir, p))
	return string(b)
}

func (c *gitClient) commit(msg string) {
	c.t.Helper()
	c.must("add", "-A", "-f")
	c.must("commit", "-q", "-m", msg)
}

// refused pushes and expects the server to say all of want, then takes the last commit back.
func (c *gitClient) refused(want ...string) {
	c.t.Helper()
	out, err := c.git("push", "origin", "HEAD:main")
	if err == nil {
		c.t.Fatalf("the push was taken:\n%s", out)
	}
	for _, w := range append(want, "remote rejected") {
		if !strings.Contains(out, w) {
			c.t.Fatalf("%q is not in\n%s", w, out)
		}
	}
	c.must("reset", "-q", "--hard", "origin/main")
}

func mainHead(t *testing.T, e env) string {
	t.Helper()
	h, err := e.svc.Repo().History("alone", 1)
	if err != nil || len(h) == 0 {
		t.Fatal(h, err)
	}
	return h[0].Hash
}

func TestCloneAndPush(t *testing.T) {
	t.Parallel()
	e, n := squad(t)
	c := gitServer(t, e)
	for _, p := range []string{"AGENTS.md", "tsconfig.json", ".popcan/popcan.d.ts", ".popcan/skills-guide.md", "workflows/alone/index.ts", "shared/money.ts", ".gitignore"} {
		if c.read(p) == "" {
			t.Errorf("%s is not in the clone", p)
		}
	}
	if c.read("workflows/alone/AGENTS.md") != "" {
		t.Error("a passport is in the clone")
	}
	if log := c.must("log", "--format=%an %s"); !strings.Contains(log, "Owner Add") {
		t.Error("the history is not in the clone:", log)
	}

	src := c.read("workflows/alone/index.ts")
	c.write("workflows/alone/index.ts", src+"\n// one\n")
	c.commit("First")
	c.write("AGENTS.local.md", "Be kind.\n")
	c.commit("Second thing")
	out := c.must("push")
	for _, want := range []string{"Checking 2 changed files and 1 skills", "Landed on main."} {
		if !strings.Contains(out, want) {
			t.Errorf("%q is not in\n%s", want, out)
		}
	}
	if got := status(t, e, "alone"); got != skills.StatusApproved {
		t.Error("a harmless edit of the owner waits:", got)
	}
	if len(n.self) != 1 || n.self[0].Actor != "owner" || n.self[0].Caller != "Git (laptop)" || n.self[0].Note != "Second thing (2 commits)" {
		t.Errorf("%+v", n.self)
	}
	if text, err := e.svc.WorkspaceRead(t.Context(), owner, "AGENTS.local.md", true); err != nil || text != "Be kind.\n" {
		t.Error(text, err)
	}
	if _, err := e.svc.WorkspaceRead(t.Context(), owner, "workflows/one/index.ts", true); err != nil {
		t.Error(err)
	}
	v, err := e.svc.Repo().View("")
	if err != nil {
		t.Fatal(err)
	}
	for p := range v.Files {
		if strings.HasPrefix(p, ".popcan/") || p == "AGENTS.md" || p == "tsconfig.json" {
			t.Errorf("%s landed on main", p)
		}
	}

	// The pushed commits stay what the client has, and what others land comes on top of them.
	if out := c.must("pull", "--ff-only"); !strings.Contains(out, "up to date") {
		t.Error(out)
	}
	draftFiles(t, e, owner, map[string]string{"shared/new.ts": "export const a = 1\n"})
	if _, err := e.svc.ApplyWorkspace(t.Context(), owner, "Owner", ""); err != nil {
		t.Fatal(err)
	}
	c.must("pull", "--ff-only", "-q")
	if c.read("shared/new.ts") == "" || c.read("AGENTS.local.md") == "" {
		t.Error("the pull did not bring both changes")
	}

	if _, err := e.svc.Revert(t.Context(), n.self[0].ID); err != nil {
		t.Fatal(err)
	}
	c.must("pull", "--ff-only", "-q")
	if c.read("workflows/alone/index.ts") != src {
		t.Error("the revert did not reach the clone")
	}
}

func TestPushRefusals(t *testing.T) {
	t.Parallel()
	e, _ := squad(t)
	c := gitServer(t, e)
	before := mainHead(t, e)

	c.write("secret.txt", "x")
	c.commit("Outside")
	c.refused("secret.txt", "HEAD -> main", "some files were refused")

	c.write("shared/a.ts", "export const a = 1\n")
	if err := os.Symlink("/etc/passwd", filepath.Join(c.dir, "shared", "link.ts")); err != nil {
		t.Fatal(err)
	}
	c.commit("Link")
	c.refused("shared/link.ts", "is a link")

	c.must("update-index", "--add", "--cacheinfo", "160000,"+strings.Repeat("a", 40)+",shared/sub")
	c.must("commit", "-q", "-m", "Submodule")
	c.refused("shared/sub", "is a submodule")

	c.write("shared/big.ts", strings.Repeat("// filler of a file that is too big for the workspace\n", 12000))
	c.commit("Big")
	c.refused("shared/big.ts", "a file may have 512")

	c.write("shared/bin.ts", "a\x00b")
	c.commit("Binary")
	c.refused("shared/bin.ts", "is not text")

	c.write(".popcan/popcan.d.ts", "declare const broken: number\n")
	c.commit("Types")
	c.refused(".popcan/popcan.d.ts", "is written by Popcan", "git checkout origin/main")

	c.must("rm", "-q", "tsconfig.json")
	c.commit("No types")
	c.refused("tsconfig.json", "is written by Popcan")

	c.write(".gitignore", "nothing\n")
	c.commit("Ignore")
	c.refused(".gitignore", "is written by Popcan")

	token := "pc_" + strings.Repeat("a1B2c3D4", 5)
	c.write("shared/keys.ts", "export const k = \""+token+"\"\n")
	c.commit("Secret")
	c.write("shared/keys.ts", "export const k = \"\"\n")
	c.commit("Take it out again")
	c.refused("shared/keys.ts", "a token of Popcan", "in the commit")

	c.must("commit", "-q", "--allow-empty", "-m", "Use "+token)
	c.refused("a secret was found")

	c.write("workflows/alone/index.ts", "this is not code")
	c.commit("Broken")
	c.refused("the check found errors", "workflows/alone/index.ts:", "Nothing was changed")

	src := c.read("workflows/alone/index.ts")
	c.write("workflows/alone/index.test.ts", "import { test, expect } from \"popcan\"\ntest(\"no\", () => expect(1).toBe(2))\n")
	c.write("workflows/alone/index.ts", src+"\n")
	c.commit("Failing test")
	c.refused("tests failed", "failed: workflows/alone/")

	c.must("rm", "-rq", "workflows/alone")
	c.commit("Delete a skill")
	c.refused("alone", "Delete a skill in the panel")

	if out, err := c.git("push", "origin", "HEAD:refs/heads/other"); err == nil || !strings.Contains(out, "only main is taken") {
		t.Error(out, err)
	}
	if out, err := c.git("push", "origin", "HEAD:refs/tags/v1"); err == nil {
		t.Error(out)
	}
	if out, err := c.git("push", "origin", ":main"); err == nil {
		t.Error(out)
	}
	c.must("checkout", "-q", "--orphan", "fresh")
	c.commit("Another history")
	if out, err := c.git("push", "--force", "origin", "HEAD:main"); err == nil || !strings.Contains(out, "main cannot be rewritten") {
		t.Error(out, err)
	}
	c.must("checkout", "-q", "main")
	if out, err := c.git("push", "--force", "origin", "HEAD~1:main"); err == nil {
		t.Error(out)
	}
	if after := mainHead(t, e); after != before {
		t.Error("main moved", before, after)
	}
}

func TestPushWaitsForWhatIsNew(t *testing.T) {
	t.Parallel()
	e, n := squad(t)
	c := gitServer(t, e)
	c.write("workflows/alone/index.ts", c.read("workflows/alone/index.ts")+"\nexport const more = fn({ why: \"More\", needs: [\"kv\"] }, () => kv.get(\"a\"))\n")
	src := c.read("workflows/alone/index.ts")
	c.write("workflows/alone/index.ts", strings.Replace(src, "import { ", "import { kv, ", 1))
	c.write("workflows/fresh/index.ts", aloneSrc)
	c.commit("More rights")
	out := c.must("push")
	for _, want := range []string{"Landed on main.", "alone: new function more", "fresh: a new skill needs"} {
		if !strings.Contains(out, want) {
			t.Errorf("%q is not in\n%s", want, out)
		}
	}
	if status(t, e, "alone") == skills.StatusApproved || status(t, e, "fresh") == skills.StatusApproved {
		t.Error("new rights were approved by a push")
	}
	if len(n.self) != 1 || len(n.self[0].Reasons) != 2 {
		t.Errorf("%+v", n.self)
	}
}

func TestAPushKeepsAndWidensWhatASkillDeclares(t *testing.T) {
	t.Parallel()
	e := newDeclareEnv(t)
	ctx := t.Context()
	files := maps.Clone(declaring)
	files["index.ts"] = strings.Replace(declareCode, "export const noNeed = fn({ why: \"No need\" }, () => storage.list())\n", "", 1)
	e.save(t, files)
	approveAll(t, e.svc, shopSlug)
	var landed []skills.Landed
	changed := 0
	e.svc.OnDeclared(func(context.Context) { changed++ })
	e.svc.OnTasksLanded(func(_ context.Context, l skills.Landed) { landed = append(landed, l) })
	c, _ := gitServerOf(t, e.svc.Clone())
	country := func() string {
		t.Helper()
		f, err := e.svc.InForce(ctx)
		if err != nil || len(f[shopSlug].Slots) != 2 {
			t.Fatalf("%+v %v", f, err)
		}
		return skills.NetworkFor(f)["com.example.shop"].ExitCountry
	}
	index, network := "apps/com.example.shop/index.ts", "apps/com.example.shop/network.ts"

	c.write(index, c.read(index)+"// checked\n")
	c.write("tasks/prices/TASK.md", "---\ntitle: Prices\nenabled: true\ncron: 0 8 * * *\n---\nCompare the prices.\n")
	c.commit("A comment and a task")
	if out := c.must("push"); strings.Contains(out, "Waits for your approval") {
		t.Fatal(out)
	}
	if got := country(); got != "DE" || changed == 0 {
		t.Fatalf("after an edit that widens nothing the exit is %q, %d changes told", got, changed)
	}
	if len(landed) != 1 || landed[0].By.Kind != "owner" || !landed[0].Accepted || len(landed[0].Tasks) != 1 || landed[0].Tasks[0] != "prices" {
		t.Fatalf("%+v", landed)
	}

	c.must("pull", "-q")
	c.write(network, strings.Replace(c.read(network), `"DE"`, `"FR"`, 1))
	c.commit("Another country")
	if out := c.must("push"); !strings.Contains(out, "Waits for your approval in the panel: "+shopSlug) {
		t.Fatal(out)
	}
	if got := country(); got != "DE" {
		t.Fatalf("the exit %q is in force before the owner agreed", got)
	}
	if approved(t, e.svc, shopSlug) {
		t.Fatal("a push approved a declaration that widens")
	}
}

func TestAPushOfAWiderDeclarationWaits(t *testing.T) {
	t.Parallel()
	files := maps.Clone(declaring)
	files["index.ts"] = strings.Replace(declareCode, "export const noNeed = fn({ why: \"No need\" }, () => storage.list())\n", "", 1)
	files["index.ts"] = strings.ReplaceAll(files["index.ts"], `"devices.control"`, `"devices", "devices.control"`)
	files["tasks.ts"] = "import { hooks } from \"popcan\"\nexport const a = hooks.onAppUpdated({ run: \"login\", title: \"Shop updated\" })\n"
	for _, tc := range []struct{ name, file, from, to, says string }{
		{"a new hook", "tasks.ts", "", "export const b = hooks.onAppUpdated({ run: \"files\", title: \"Keep a file\" })\n", "starts files"},
		{"another function of a hook", "tasks.ts", `run: "login"`, `run: "cardPays"`, "cardPays"},
		{"a new slot", "stash.ts", "", "export const bank = stash.defineAccount({ key: \"bank\", title: \"Bank account\" })\n", "Bank account"},
		{"a file more in the backup", "backup.ts", `"data/files/notes.db"`, `"data/files/notes.db", "data/files/keys.db"`, "keys.db"},
		{"no rule for the network", "network.ts", "", "", ""},
		{"the camera again", "media.ts", `camera: "disabled", `, "", "camera"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newDeclareEnv(t)
			e.save(t, files)
			approveAll(t, e.svc, shopSlug)
			before, err := e.svc.InForce(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			c, _ := gitServerOf(t, e.svc.Clone())
			file := "apps/com.example.shop/" + tc.file
			switch src := c.read(file); {
			case tc.to == "" && tc.from == "":
				c.must("rm", "-q", file)
			case tc.from == "":
				c.write(file, src+tc.to)
			default:
				next := strings.Replace(src, tc.from, tc.to, 1)
				if next == src {
					t.Fatal("nothing changed")
				}
				c.write(file, next)
			}
			c.commit("Widen")
			if out := c.must("push"); !strings.Contains(out, "Waits for your approval in the panel: "+shopSlug) || !strings.Contains(out, tc.says) {
				t.Fatal(out)
			}
			after, err := e.svc.InForce(t.Context())
			if err != nil || after[shopSlug].Encode() != before[shopSlug].Encode() || approved(t, e.svc, shopSlug) {
				t.Fatalf("in force before the owner agreed: %s %v", after[shopSlug].Encode(), err)
			}
		})
	}
}

func TestTheTypesOfACloneCoverEveryModule(t *testing.T) {
	t.Parallel()
	e := newDeclareEnv(t)
	c, _ := gitServerOf(t, e.svc.Clone())
	src := "import { agent, db, fn, hooks, media, network, page, s, signin, sms, stash, storage, task, widget } from \"popcan\"\nexport const meta = { name: \"All\", needs: [\"storage\", \"db\", \"mail\"] }\n" +
		"export const look = fn({ why: \"Look\", needs: [\"mail\"] }, () => [typeof agent.handoff, typeof db, typeof hooks.waitNotification, typeof media.defineMedia, typeof network.defineNetwork, typeof page, typeof signin.request, typeof sms.send, typeof stash.defineAccount, typeof storage.list, typeof task.lastSnapshots, typeof widget, typeof s.string].join())\n"
	c.write("workflows/all/index.ts", src)
	c.write("workflows/all/tasks.ts", "import { hooks } from \"popcan\"\nexport const a = hooks.onMail({ run: \"look\", title: \"Look\", from: [\"ann@example.org\"] })\n")
	c.commit("Everything")
	if out := c.must("push"); !strings.Contains(out, "Landed on main.") {
		t.Fatal(out)
	}
	types := c.read(".popcan/popcan.d.ts")
	for _, name := range []string{"onMail", "waitNotification", "saveSnapshot", "handoff", "defineBackup", "defineNetwork", "defineMedia", "defineAccount"} {
		if !strings.Contains(types, name) {
			t.Errorf("%s is not in the types of the clone", name)
		}
	}
}

func approved(t *testing.T, svc *skills.Service, slug string) bool {
	t.Helper()
	sk, err := svc.Get(t.Context(), slug)
	if err != nil {
		t.Fatal(err)
	}
	return !slices.ContainsFunc(sk.Functions, func(f skills.Function) bool { return f.Status != skills.StatusApproved })
}

func TestPushRespectsLocks(t *testing.T) {
	t.Parallel()
	e, _ := squad(t)
	c := gitServer(t, e)
	if err := e.svc.Hold(t.Context(), agent, "Robin", "alone"); err != nil {
		t.Fatal(err)
	}
	c.write("workflows/alone/index.ts", c.read("workflows/alone/index.ts")+"\n// mine\n")
	c.commit("Mine")
	out, err := c.git("push")
	if err == nil || !strings.Contains(out, "is being edited by Robin") {
		t.Fatal(out, err)
	}
	e.svc.Release(agent, "alone")
	c.must("push")
	if l, held := e.svc.EditedBy("alone"); held {
		t.Errorf("the push kept the skill: %+v", l)
	}
}

func TestPushAfterMainMoved(t *testing.T) {
	t.Parallel()
	e, _ := squad(t)
	c := gitServer(t, e)
	if _, err := e.svc.Save(t.Context(), "alone", scripthost.Files{"index.ts": aloneSrc + "// theirs\n"}, "Theirs", "Owner"); err != nil {
		t.Fatal(err)
	}
	c.write("AGENTS.local.md", "Mine.\n")
	c.commit("Mine")
	if out, err := c.git("push"); err == nil || !strings.Contains(out, "fetch first") {
		t.Fatal(out, err)
	}
	c.must("pull", "-q", "--no-rebase", "--no-edit")
	c.must("push")
	if text, err := e.svc.WorkspaceRead(t.Context(), owner, "AGENTS.local.md", true); err != nil || text != "Mine.\n" {
		t.Error(text, err)
	}
	if text, _ := e.svc.WorkspaceRead(t.Context(), owner, "workflows/alone/index.ts", true); !strings.Contains(text, "theirs") {
		t.Error("the merge lost their change")
	}
}

func TestTwoClientsPushAtOnce(t *testing.T) {
	t.Parallel()
	e, _ := squad(t)
	c := gitServer(t, e)
	c.must("clone", "-q", c.url, "../second")
	d := *c
	d.dir = filepath.Join(c.dir, "..", "second")
	c.write("shared/a.ts", "export const a = 1\n")
	c.commit("A")
	d.write("shared/b.ts", "export const b = 1\n")
	d.commit("B")
	var wg sync.WaitGroup
	landed := make([]bool, 2)
	for i, one := range []*gitClient{c, &d} {
		wg.Go(func() {
			_, err := one.git("push")
			landed[i] = err == nil
		})
	}
	wg.Wait()
	if landed[0] == landed[1] {
		t.Error("one of two pushes should land:", landed)
	}
}

func TestCloneOfAnEmptyWorkspace(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	c := gitServer(t, e)
	if c.read("tsconfig.json") == "" {
		t.Error("no types")
	}
	c.write("workflows/first/index.ts", aloneSrc)
	c.commit("First skill")
	c.must("push")
	if _, err := e.svc.Get(t.Context(), "first"); err != nil {
		t.Error(err)
	}
}
