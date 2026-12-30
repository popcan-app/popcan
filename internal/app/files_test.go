package app

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/admin"
	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/savedfiles"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/tasks"
)

const filingSkill = `import { fn, files, hooks } from "popcan"
export const meta = { name: "Filing", description: "Files", needs: ["files.read", "files.write"] }
export const filed = fn({ why: "Mark a print", mutates: true, needs: ["files.read", "files.write"], timeoutMs: 60000 }, (p) => files.rename(p.event.path, "Filed " + p.event.title))
export const next = fn({ why: "Wait for a download", needs: ["files.read"], timeoutMs: 60000 }, () => hooks.waitFile({ kind: "download", words: "ticket" }, { timeoutMs: 30000 }).path)
`

const filingTasks = `import { hooks } from "popcan"
export const a = hooks.onFile({ run: "filed", title: "File it", type: "application/pdf" })
`

func TestANewFileStartsAHookOnce(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	ctx := t.Context()
	e.set("agents.read", "all")
	if _, err := e.a.Agents.Skills.Save(ctx, "filing", scripthost.Files{"index.ts": filingSkill, "tasks.ts": filingTasks}, "x", "Agent"); err != nil {
		t.Fatal(err)
	}
	e.approve("filing")
	var task tasks.Task
	e.until("the hook is in force", func() bool {
		l, _ := e.a.Agents.Tasks.List(ctx)
		if len(l) == 1 {
			task = l[0]
		}
		return len(l) == 1
	})
	ch, stop, err := e.a.Fleet.Subscribe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	go e.a.hearFiles(ctx)
	go (&bridge{a: e.a, now: time.Now}).watch(ctx, ch, nil)
	e.until("the first look", func() bool { _, err := e.a.Store.Q.SavedFilesHeard(ctx); return err == nil })

	list := func() []runs.SkillRun {
		l, err := e.a.Agents.Runs.List(ctx, "", task.ID, 9)
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	after := func(n int) {
		t.Helper()
		e.until("runs of the hook", func() bool { l := list(); return len(l) >= n && l[0].FinishedAt != 0 })
		time.Sleep(time.Second)
		if l := list(); len(l) != n || l[0].Status != runs.StatusDone {
			t.Fatalf("%d runs, want %d: %+v", len(l), n, l)
		}
	}
	print := func(name string) deviceapi.SavedFile {
		return deviceapi.SavedFile{Path: "/Documents/Prints/" + name, Kind: "print", Package: shopApp, Type: "application/pdf"}
	}
	e.dev.SaveFile(print("Bill.pdf"), []byte("%PDF"))
	after(1)
	if r := list()[0]; !strings.Contains(string(r.Result), "/Documents/Prints/Filed Bill.pdf") {
		t.Fatalf("%s", r.Result)
	}
	l, err := e.a.Files.List(ctx, "/Documents/Prints", 0, 10, shopApp, "print")
	if err != nil || len(l.Entries) != 1 || l.Entries[0].Name != "Filed Bill.pdf" {
		t.Fatalf("the app of the file is lost with its old name: %+v %v", l, err)
	}

	e.dev.RecordFile(print("While away.pdf"), []byte("%PDF"))
	e.a.wakeFiles()
	after(2)

	r, err := e.a.Agents.Runs.Submit(ctx, runs.Request{Ref: "filing#next", Caller: skills.Caller{Kind: "owner"}, CallerLabel: "Owner"})
	if err != nil {
		t.Fatal(err)
	}
	e.until("the run waits", func() bool { x, _ := e.a.Agents.Runs.Get(ctx, r.ID); return x.Status == runs.StatusRunning })
	time.Sleep(time.Second)
	e.dev.SaveFile(deviceapi.SavedFile{Path: "/Download/ticket 7.txt", Kind: "download", Package: shopApp, Type: "text/plain"}, []byte("x"))
	if r, err = e.a.Agents.Runs.Wait(ctx, r.ID, 30*time.Second); err != nil || string(r.Result) != `"/Download/ticket 7.txt"` {
		t.Fatalf("%+v %s %v", r, r.Result, err)
	}

	e.set("a11y.excludePackages", shopApp)
	e.dev.SaveFile(print("Kept.pdf"), []byte("%PDF"))
	e.until("the store knows it", func() bool {
		l, err := e.a.Files.List(ctx, "/Documents/Prints", 0, 10, "", "print")
		return err == nil && len(l.Entries) == 3
	})
	time.Sleep(time.Second)
	if n := len(list()); n != 2 {
		t.Fatalf("%d runs although its app is kept from agents", n)
	}

	of := sharedFiles{e.a}
	kept := "/Documents/Prints/Kept.pdf"
	if _, err := of.Stat(ctx, 0, kept); !errors.Is(err, agenttools.ErrDenied) {
		t.Errorf("stat: %v", err)
	}
	if err := of.Remove(ctx, 0, kept+"/"); !errors.Is(err, agenttools.ErrDenied) {
		t.Errorf("remove: %v", err)
	}
	if _, err := of.Open(ctx, 0, kept, 0, 0); !errors.Is(err, agenttools.ErrDenied) {
		t.Errorf("open: %v", err)
	}
	if l, err := of.List(ctx, 0, "/Documents/Prints", agenttools.FileQuery{Limit: 10}); err != nil || len(l.Files) != 0 {
		t.Errorf("list: %+v %v", l, err)
	}
	if l, err := of.Saved(ctx, agenttools.FileQuery{}); err != nil || len(l) != 0 {
		t.Errorf("saved: %+v %v", l, err)
	}
}

func TestAfterAResetTheFilesOfThePhoneAreNoNews(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	ctx := t.Context()
	go e.a.hearFiles(ctx)
	e.dev.RecordFile(deviceapi.SavedFile{Path: "/Download/a.pdf", Kind: "print", Package: shopApp}, []byte("%PDF"))
	e.a.wakeFiles()
	there := func() bool {
		l, err := e.a.Saved.List(ctx, savedfiles.Query{})
		return err == nil && len(l) == 1
	}
	e.until("the first look", there)
	if err := e.a.Surfaces.Admin.Reset(ctx, admin.ResetPhrase); err != nil {
		t.Fatal(err)
	}
	e.until("the look after the reset", func() bool { _, err := e.a.Store.Q.SavedFilesHeard(ctx); return err == nil && there() })
}
