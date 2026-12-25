package toolbox_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/toolbox"
)

func TestNotificationsOfKeptAppsAreTheOwners(t *testing.T) {
	t.Parallel()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	in := inbox.New(st.Q, time.Now, store.NopLogger())
	for _, app := range []string{"net.example.bank", "net.example.chat"} {
		if _, err := in.Notify(t.Context(), inbox.Notification{App: app, AppLabel: app, Key: app, Title: "Title", Body: "Body"}); err != nil {
			t.Fatal(err)
		}
	}
	box, err := toolbox.Default(toolbox.Deps{Inbox: in, Notifications: in, Policy: readsAll, KeptApps: func(context.Context) []string { return []string{"net.example.bank"} }})
	if err != nil {
		t.Fatal(err)
	}
	reader := toolbox.Caller{Kind: "token", ID: "tok_r", Can: scopes("inbox.read")}
	for _, tc := range []struct {
		name   string
		caller toolbox.Caller
		args   string
		want   int
	}{
		{"a token", reader, `{}`, 1},
		{"a token asks for the app", reader, `{"app":"net.example.bank"}`, 0},
		{"the owner", owner, `{}`, 2},
	} {
		got, err := call(t, box, tc.caller, "notifications_recent", tc.args)
		if err != nil {
			t.Fatal(tc.name, err)
		}
		if l, _ := got["notifications"].([]any); len(l) != tc.want {
			t.Fatalf("%s: %v", tc.name, l)
		}
	}
	lite := reader
	lite.Lite = true
	got, err := call(t, box, lite, "inbox_list", `{}`)
	if err != nil {
		t.Fatal(err)
	}
	if l, _ := got["items"].([]any); len(l) != 1 || l[0].(map[string]any)["from"] != "net.example.chat" {
		t.Fatalf("the Inbox: %v", l)
	}
}

func TestUITreeTellsSensitiveAndMoving(t *testing.T) {
	t.Parallel()
	dev := fake.New()
	box, err := toolbox.Default(toolbox.Deps{Devices: dev})
	if err != nil {
		t.Fatal(err)
	}
	tree := func() string {
		t.Helper()
		res, err := box.Call(t.Context(), owner, "device_ui_tree", json.RawMessage(`{}`))
		if err != nil {
			t.Fatal(err)
		}
		return res.Text
	}
	if s := tree(); strings.Contains(s, "still scrolling") {
		t.Fatal(s)
	}
	dev.SetTree(agenttools.UINode{Class: "display", Moving: true, Children: []agenttools.UINode{{Class: "android.widget.EditText", Resource: "app:id/code", Sensitive: true}}})
	if s := tree(); !strings.Contains(s, " sensitive") || !strings.Contains(s, "still scrolling") {
		t.Fatal(s)
	}
}
