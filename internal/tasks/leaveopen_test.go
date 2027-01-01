package tasks_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/declare"
	"github.com/popcan-app/popcan/internal/tasks"
)

func TestLeaveOpenGoesThroughFileAndRow(t *testing.T) {
	e, f := withFiles(t)
	ctx := t.Context()
	in := tasks.Input{Name: "Radio", Kind: "agent", Enabled: true, Prompt: "Open the radio", Cron: "0 8 * * *", LeaveOpen: true}
	task, err := e.svc.Create(ctx, owner, in)
	if err != nil || !task.LeaveOpen || !strings.Contains(f["radio"], "leave-open: true\n") {
		t.Fatalf("%+v %v\n%s", task, err, f["radio"])
	}
	if task, err = e.svc.SetEnabled(ctx, owner, task.ID, false); err != nil || !task.LeaveOpen || !strings.Contains(f["radio"], "leave-open: true\n") {
		t.Fatalf("turning it off lost the choice: %+v %v\n%s", task, err, f["radio"])
	}
	f["radio"] = strings.Replace(f["radio"], "leave-open: true\n", "", 1)
	if err := e.svc.SyncFiles(ctx, &tasks.Author{Kind: "owner", Slugs: []string{"radio"}}); err != nil {
		t.Fatal(err)
	}
	if task, _ = e.svc.Get(ctx, task.ID); task.LeaveOpen {
		t.Fatal("the row does not follow the file")
	}
	in.LeaveOpen = false
	if _, err := e.svc.Update(ctx, owner, task.ID, in); err != nil || strings.Contains(f["radio"], "leave-open") {
		t.Fatalf("%v\n%s", err, f["radio"])
	}
	in = tasks.Input{Name: "Shop", Kind: "script", Enabled: true, Ref: "shop#read", Cron: "0 9 * * *", LeaveOpen: true}
	if task, err = e.svc.Create(ctx, owner, in); err != nil || !task.LeaveOpen {
		t.Fatalf("%+v %v", task, err)
	}
	in.LeaveOpen = false
	if task, err = e.svc.Update(ctx, owner, task.ID, in); err != nil || task.LeaveOpen {
		t.Fatalf("%+v %v", task, err)
	}
}

func TestAHookBeginsWithItsLeaveOpenAndKeepsTheOwnersChoice(t *testing.T) {
	e := newHookEnv(t, ":memory:", noon)
	declared := func(more string) map[string]declare.Declared {
		d, err := declare.Parse(json.RawMessage(`[{"__popcan":"onSms","run":"ordered","from":"DHL"`+more+`}]`), "", nil)
		if err != nil {
			t.Fatal(err)
		}
		return map[string]declare.Declared{"shop": d}
	}
	if task := e.sync(t, declared(`,"leaveOpen":true`)); !task.LeaveOpen {
		t.Fatalf("%+v", task)
	}
	if task := e.sync(t, declared(`,"title":"Parcels"`)); task.Name != "Parcels" || !task.LeaveOpen {
		t.Fatalf("a later version of the skill changed the choice: %+v", task)
	}
}
