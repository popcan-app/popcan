package tasks_test

import (
	"testing"

	"github.com/popcan-app/popcan/internal/declare"
	"github.com/popcan-app/popcan/internal/hooks"
)

func TestADeclaredHookOnARemovedProfileStaysOff(t *testing.T) {
	t.Parallel()
	e := newHookEnv(t, ":memory:", noon)
	e.acc.needs[0] = hooks.Need(hooks.Notification)
	all := map[string]declare.Declared{"shop": {Hooks: []declare.DeclaredHook{{Run: "read", Title: "Orders", On: hooks.Notification, App: "com.example.shop@10"}}}}
	if task := e.sync(t, all); !task.Enabled {
		t.Fatalf("%+v", task)
	}
	if err := e.svc.ForgetProfile(t.Context(), 11); err != nil {
		t.Fatal(err)
	}
	if task := e.sync(t, all); !task.Enabled {
		t.Fatal("a hook of another profile is off")
	}
	if err := e.svc.ForgetProfile(t.Context(), 10); err != nil {
		t.Fatal(err)
	}
	if task := e.sync(t, all); task.ID == "" || task.Enabled {
		t.Fatalf("%+v", task)
	}
}
