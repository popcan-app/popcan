package app

import (
	"bytes"
	"compress/zlib"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/serverlog"
	"github.com/popcan-app/popcan/internal/vault"
)

// formerIn are the files with the words of the former owner, also in the packed objects of git.
func formerIn(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		b, err := os.ReadFile(p)
		if r, zerr := zlib.NewReader(bytes.NewReader(b)); zerr == nil {
			open, _ := io.ReadAll(r)
			b = append(b, open...)
		}
		if bytes.Contains(b, []byte(formerOwner)) {
			name, _ := filepath.Rel(dir, p)
			out = append(out, filepath.ToSlash(name))
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestAServerInUseIsErasedAndWorksForTheNextOwner(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	written, err := serverlog.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer written.Close()
	cfg := config.Config{DataDir: dir, Listen: ":0"}
	a, err := Build(t.Context(), cfg, cfg.DatabasePath(), slog.New(written.Handler(slog.DiscardHandler)), WithLog(written), WithScripts(runnertest.New(t)))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	buildsPages(t, a)
	d, at := &door{t: t, a: a, h: a.Handler()}, "http://192.0.2.10:8080"
	page := "export const meta = { title: \"Page\" }\nexport default function Page() { return <p>" + formerOwner + "</p> }\n"
	use := func(word string) {
		t.Helper()
		src := `import { fn } from "popcan"; export const one = fn({ why: "` + word + `" }, () => 1)`
		if _, err := a.Agents.Skills.Save(t.Context(), "shop", scripthost.Files{"index.ts": src}, word, "Owner"); err != nil {
			t.Fatal(err)
		}
		if _, err := a.Surfaces.Stash.Create(t.Context(), vault.StashInput{Kind: vault.KindNote, Name: word, Note: word, Value: &word}, vault.StashActor{Kind: "owner"}); err != nil {
			t.Fatal(err)
		}
		leaveTraces(t, a)
	}

	owner := d.setUp(at, nil).Cookies()[0]
	use(formerOwner)
	publishFile(t, a, "album", page)
	for _, q := range []string{
		"INSERT INTO agent_chats (id, title, created_at, updated_at) VALUES ('chat_a', ?1, 1, 1)",
		"INSERT INTO agent_messages (chat_id, role, content, created_at) VALUES ('chat_a', 'user', ?1, 1)",
		"INSERT INTO mail_accounts (id, name, address, created_at, updated_at) VALUES ('mail_a', ?1, ?1, 1, 1)",
		"INSERT INTO mail_messages (id, account_id, subject, body, at, created_at) VALUES ('msg_a', 'mail_a', ?1, ?1, 1, 1)",
	} {
		if _, err := a.Store.DB.ExecContext(t.Context(), q, formerOwner); err != nil {
			t.Fatal(err)
		}
	}
	a.Log.Info(formerOwner)
	fill(t, dir, []string{"logs/left/a"})
	before := formerIn(t, dir)
	for _, name := range []string{"skills/workflows/shop/index.ts", "skills/server/diary/files/secret.conf", "skills/public/album/index.tsx", "storage/shop/a.txt", "logs/server.log", "logs/left/a"} {
		if !slices.Contains(before, name) {
			t.Errorf("%s was not filled: %q", name, before)
		}
	}

	res := d.ask(http.MethodPost, at+"/api/v1/system/reset", `{"confirm":"reset"}`, map[string]string{"X-Popcan": "1"}, owner)
	if res.StatusCode >= 300 {
		b, _ := io.ReadAll(res.Body)
		t.Fatalf("%d %s", res.StatusCode, b)
	}
	if after := formerIn(t, dir); len(after) > 0 {
		t.Errorf("the former owner is still in %q", after)
	}

	for end := time.Now().Add(20 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if hist, err := a.Agents.Skills.Repo().History("weather", 1); err == nil && len(hist) == 1 {
			break
		} else if time.Now().After(end) {
			t.Fatal("no examples", err)
		}
	}
	if err := a.Settings.Set(t.Context(), "server.pagesOrigin", "https://pages.example"); err != nil {
		t.Fatal(err)
	}
	if res := d.setUp(at, nil); res.StatusCode >= 300 {
		t.Fatal("the next owner cannot set the server up", res.StatusCode)
	}
	use("next")
	publishFile(t, a, "album", page)
	out, err := a.Agents.Skills.Get(t.Context(), "shop")
	if err != nil || len(out.Functions) != 1 {
		t.Fatal("the new skill is not there", out, err)
	}
}
