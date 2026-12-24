package skills_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/popcan-app/popcan/internal/gitssh"
	"github.com/popcan-app/popcan/internal/gitssh/gitpack"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/signin"
	"github.com/popcan-app/popcan/internal/skills"
)

// TestOlderCommitsAreLookedAt hides what a push may not hold behind a clean last commit, in a line and in a merged branch.
func TestOlderCommitsAreLookedAt(t *testing.T) {
	t.Parallel()
	e, _ := squad(t)
	c := gitServer(t, e)
	before := mainHead(t, e)
	key := "pc_" + strings.Repeat("a1B2c3D4", 5)
	for name, bad := range map[string]struct {
		do   func()
		path string
		want string
	}{
		"a link": {func() {
			if err := os.Symlink("/etc/passwd", filepath.Join(c.dir, "shared", "bad.ts")); err != nil {
				t.Fatal(err)
			}
			c.commit("Bad")
		}, "shared/bad.ts", "is a link"},
		"a submodule": {func() {
			c.must("update-index", "--add", "--cacheinfo", "160000,"+strings.Repeat("a", 40)+",shared/bad.ts")
			c.must("commit", "-q", "-m", "Bad")
		}, "shared/bad.ts", "is a submodule"},
		"a secret": {func() {
			c.write("shared/bad.ts", "export const k = \""+key+"\"\n")
			c.commit("Bad")
		}, "shared/bad.ts", "a token of Popcan"},
		"a path outside": {func() {
			c.write("home/.ssh/config", "x")
			c.commit("Bad")
		}, "home/.ssh/config", "home/.ssh/config"},
	} {
		t.Run(name, func(t *testing.T) {
			bad.do()
			c.must("rm", "-q", "--cached", bad.path)
			_ = os.Remove(filepath.Join(c.dir, bad.path))
			c.must("commit", "-q", "-m", "Clean")
			out, err := c.git("push", "origin", "HEAD:main")
			if err == nil || !strings.Contains(out, bad.want) || !strings.Contains(out, "in the commit") || strings.Contains(out, key) {
				t.Errorf("in a line: %v\n%s", err, out)
			}
			c.must("branch", "-f", "side")
			c.must("reset", "-q", "--hard", "origin/main")
			c.must("merge", "-q", "--no-ff", "-m", "Merge", "side")
			out, err = c.git("push", "origin", "HEAD:main")
			if err == nil || !strings.Contains(out, bad.want) {
				t.Errorf("in a branch: %v\n%s", err, out)
			}
			c.must("reset", "-q", "--hard", "origin/main")
		})
	}
	if after := mainHead(t, e); after != before {
		t.Error("main moved")
	}
}

// TestOldSecretsCoverNoNewOnes: what main held already passes, whatever its number, and nothing beside it does.
func TestOldSecretsCoverNoNewOnes(t *testing.T) {
	t.Parallel()
	e, _ := squad(t)
	var old strings.Builder
	for i := range 25 {
		_, _ = fmt.Fprintf(&old, "export const k%d = \"pc_%s%02d\"\n", i, strings.Repeat("a1B2c3D4", 4), i)
	}
	const pem = "-----BEGIN OPENSSH PRIVATE KEY-----\n%s\n-----END OPENSSH PRIVATE KEY-----\n"
	skills.PutUnchecked(t, e.svc.Repo(), "shared/keys.ts", old.String())
	skills.PutUnchecked(t, e.svc.Repo(), "shared/key.txt", fmt.Sprintf(pem, "b2xkIGtleSBvZiB0aGUgb3duZXI"))
	c := gitServer(t, e)

	c.write("shared/keys.ts", old.String()+"// a note\n")
	c.commit("Harmless")
	c.must("push")

	c.write("shared/keys.ts", old.String()+"export const fresh = \"pc_"+strings.Repeat("z9Y8x7W6", 4)+"\"\n")
	c.commit("One more")
	c.refused("shared/keys.ts", "line 26", "a token of Popcan")

	c.write("shared/key.txt", fmt.Sprintf(pem, "bmV3IGtleSBvZiB0aGUgb3duZXI"))
	c.commit("Another key")
	c.refused("shared/key.txt", "a private key")
}

func TestATypedValueOverLinesIsFound(t *testing.T) {
	t.Parallel()
	mask := signin.NewMask(clock)
	mask.Add("ab\nsecond half of it", clock().AddDate(1, 0, 0))
	svc := askService(t, nil, func(d *skills.Deps) { d.Hide = mask.Bytes })
	c := gitServer(t, env{svc: svc})
	c.write("AGENTS.local.md", "Sign in with\nab\nsecond half of it\n")
	c.commit("Note")
	c.refused("AGENTS.local.md", "a value from the Stash")
}

func TestOneFolderPerSkill(t *testing.T) {
	t.Parallel()
	e, _ := squad(t)
	c := gitServer(t, e)
	if err := e.svc.Hold(t.Context(), agent, "Robin", "alone"); err != nil {
		t.Fatal(err)
	}
	c.write("browser/alone/index.ts", strings.Replace(aloneSrc, "7", "8", 1))
	c.commit("Another folder")
	c.refused("browser/alone", "workflows/alone")

	if err := os.MkdirAll(filepath.Join(c.dir, "browser"), 0o755); err != nil {
		t.Fatal(err)
	}
	c.must("mv", "workflows/alone", "browser/alone")
	c.commit("Move it")
	c.refused("is being edited by Robin")
	e.svc.Release(agent, "alone")

	c.write("workflows/loose/helper.ts", "this is not code")
	c.commit("No entry")
	c.refused("workflows/loose", "index.ts")
	if got := call(t, e, "alone#total"); got != "7" {
		t.Error(got)
	}
}

func TestPushTakesOverFromARepair(t *testing.T) {
	t.Parallel()
	e, _ := squad(t)
	c := gitServer(t, e)
	yielded := ""
	e.svc.OnYield(func(slug string) { yielded = slug })
	if err := e.svc.Hold(skills.AsBackground(t.Context()), agent, "Repair", "alone"); err != nil {
		t.Fatal(err)
	}
	c.write("workflows/alone/index.ts", aloneSrc+"// mine\n")
	c.commit("Mine")
	c.must("push")
	if l, held := e.svc.EditedBy("alone"); held || yielded != "alone" {
		t.Error("the repair goes on over the owner's edit", l, yielded)
	}
}

func TestPushChangesAPayment(t *testing.T) {
	t.Parallel()
	for name, change := range map[string][2]string{
		"the mark is gone": {`why: "Buy it", mutates: true, risk: ["pays"]`, `why: "Buy it", mutates: true`},
		"more is harmless": {`put("bought");`, `ask.harmless(() => put("bought"));`},
		"another payment":  {`risk: ["deletes", "sends"]`, `risk: ["deletes", "sends", "pays"]`},
		"a new host":       {`export const meta = { `, `export const meta = { hosts: ["pay.example.com"], `},
	} {
		t.Run(name, func(t *testing.T) {
			svc := askService(t, nil)
			c := gitServer(t, env{svc: svc})
			src := strings.Replace(askingSkill, change[0], change[1], 1)
			if src == askingSkill {
				t.Fatal("nothing changed")
			}
			c.write("workflows/shop/index.ts", src)
			c.commit("Change")
			if out := c.must("push"); !strings.Contains(out, "Waits for your approval") {
				t.Error(out)
			}
			sk, err := svc.Get(t.Context(), "shop")
			if err != nil {
				t.Fatal(err)
			}
			for _, f := range sk.Functions {
				if f.Status == skills.StatusApproved {
					t.Errorf("%s stays approved", f.Name)
				}
			}
		})
	}
}

// TestAHarmlessPushNeverWaits: the setting makes drafts wait that widen a skill, and a push is judged as a draft is.
func TestAHarmlessPushNeverWaits(t *testing.T) {
	t.Parallel()
	e, _ := squad(t)
	e.review.Store(true)
	c := gitServer(t, e)
	c.write("workflows/alone/index.ts", aloneSrc+"// mine\n")
	c.commit("Mine")
	if out := c.must("push"); strings.Contains(out, "Waits") || status(t, e, "alone") != skills.StatusApproved {
		t.Error(out)
	}
}

func TestCloneAfterAPowerCut(t *testing.T) {
	t.Parallel()
	e, _ := squad(t)
	c := gitServer(t, e)
	skills.BreakClone(t, e.svc.Repo())
	c.must("clone", "-q", c.url, "../again")
	if text, err := os.ReadFile(filepath.Join(c.dir, "..", "again", "tsconfig.json")); err != nil || len(text) == 0 {
		t.Error("the clone is not whole", err)
	}
	c.must("pull", "-q", "--no-rebase", "--no-edit")
	c.write("shared/a.ts", "export const a = 1\n")
	c.commit("A")
	c.must("push")
}

// stopping stops the server as soon as a push is being checked.
type stopping struct {
	*skills.Clone
	stop func()
}

func (s *stopping) Take(ctx context.Context, by string, old, new plumbing.Hash, p *gitpack.Pack, say func(string)) error {
	return s.Clone.Take(ctx, by, old, new, p, func(line string) {
		if s.stop != nil {
			s.stop()
			<-ctx.Done()
		}
		say(line)
	})
}

func TestServerStopsDuringAPush(t *testing.T) {
	t.Parallel()
	e, _ := squad(t)
	repo := &stopping{Clone: e.svc.Clone()}
	c, srv := gitServerOf(t, repo)
	repo.stop = func() { go srv.Close() }
	before := mainHead(t, e)
	c.write("workflows/alone/index.ts", aloneSrc+"// mine\n")
	c.commit("Mine")
	if out, err := c.git("push"); err == nil {
		t.Error("the push was taken", out)
	}
	srv.Close()
	if mainHead(t, e) != before || status(t, e, "alone") != skills.StatusApproved {
		t.Error("half a push is on main")
	}
	if l, held := e.svc.EditedBy("alone"); held {
		t.Errorf("the push kept the skill: %+v", l)
	}
	if _, err := e.svc.Save(t.Context(), "alone", scripthost.Files{"index.ts": aloneSrc + "// later\n"}, "Later", "Owner"); err != nil {
		t.Error(err)
	}
}

var _ gitssh.Repository = (*stopping)(nil)
