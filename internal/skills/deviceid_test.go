package skills

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/scripthost"
)

func TestDeviceIDIsDropped(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, in, want string }{
		{"devices.tap", `["pixel-1",0,5,6]`, `[0,5,6]`},
		{"devices.tap", `[0,5,6]`, `[0,5,6]`},
		{"devices.text", `["pixel-1",0,"hi"]`, `[0,"hi"]`},
		{"devices.text", `[0,"hi"]`, `[0,"hi"]`},
		{"devices.page", `[0,"html"]`, `[0,"html"]`},
		{"devices.page", `["pixel-1",0,"html"]`, `[0,"html"]`},
		{"devices.apps", `["pixel-1"]`, `[]`},
		{"devices.apps", `[10]`, `[10]`},
		{"devices.launch", `["pixel-1",0,"com.a.b"]`, `[0,"com.a.b"]`},
		{"devices.launch", `[0,"com.a.b",{"profile":10}]`, `[0,"com.a.b",{"profile":10}]`},
		{"devices.stop", `["pixel-1","com.a.b"]`, `["com.a.b"]`},
		{"devices.stop", `["com.a.b",{"profile":10}]`, `["com.a.b",{"profile":10}]`},
		{"devices.stop", `["com.a.b"]`, `["com.a.b"]`},
		{"devices.shell", `["pixel-1","pm.list",{}]`, `["pm.list",{}]`},
		{"devices.shell", `["pm.list",{}]`, `["pm.list",{}]`},
		{"devices.open", `["https://example.com"]`, `["https://example.com"]`},
		{"appdata.query", `["pixel-1","com.a.b","a.db","select ?",["x"]]`, `["com.a.b","a.db","select ?",["x"]]`},
		{"appdata.query", `["com.a.b","a.db","select ?",["x"]]`, `["com.a.b","a.db","select ?",["x"]]`},
		{"appdata.query", `["com.a.b","a.db","select 1"]`, `["com.a.b","a.db","select 1"]`},
		{"appdata.summary", `["pixel-1","com.a.b"]`, `["com.a.b"]`},
		{"appdata.summary", `["com.a.b",{"profile":10}]`, `["com.a.b",{"profile":10}]`},
		{"artifacts.screenshot", `["shot","pixel-1",2]`, `["shot",2]`},
		{"artifacts.screenshot", `["shot",2]`, `["shot",2]`},
		{"artifacts.text", `["note","pixel-1"]`, `["note","pixel-1"]`},
		{"devices.tap", `[]`, `[]`},
	} {
		var args []any
		if err := json.Unmarshal([]byte(tc.in), &args); err != nil {
			t.Fatal(err)
		}
		got, _ := json.Marshal(withoutDeviceID(tc.name, args))
		if kept, _ := json.Marshal(args); string(got) != tc.want || string(kept) != tc.in {
			t.Errorf("%s%s: got %s, want %s; the caller's args are now %s", tc.name, tc.in, got, tc.want, kept)
		}
	}
}

func TestDeviceIDGrantsNothing(t *testing.T) {
	t.Parallel()
	d := fake.New()
	m := deviceModule(d, fake.WebContent{}, []string{"devices.control", "apps:com.mine.app"}, 0)
	data := appDataModule(&liveRows{}, []string{"appdata:com.mine.app"}, 0)
	for name, run := range map[string]func() (any, error){
		"launch": func() (any, error) {
			return m["launch"].Call(t.Context(), []any{"com.mine.app", float64(0), "com.other.app"})
		},
		"stop": func() (any, error) { return m["stop"].Call(t.Context(), []any{"com.mine.app", "com.other.app"}) },
		"query": func() (any, error) {
			return data["query"].Call(t.Context(), []any{"com.mine.app", "com.other.app", "a.db", "select 1"})
		},
		"summary": func() (any, error) {
			return data["summary"].Call(t.Context(), []any{"com.mine.app", "com.other.app"})
		},
	} {
		if _, err := run(); !errors.Is(err, scripthost.ErrCapability) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if len(d.Log()) != 0 {
		t.Fatalf("the phone was touched: %v", d.Log())
	}
}

func TestTapesDropDeviceID(t *testing.T) {
	t.Parallel()
	old, _ := json.Marshal([]any{"pixel-1", 0, hashText("a secret note")})
	tape := Tape{Calls: []TapeCall{{Kind: tapeCall, Name: "devices.text", Args: old}, {Kind: tapeCheck, Name: "home"}, {Kind: tapeCall, Name: "devices.text", Args: json.RawMessage(`broken`)}}}
	tapeWithoutDeviceIDs(&tape)
	for _, args := range [][]any{{"pixel-1", float64(0), "a secret note"}, {float64(0), "a secret note"}} {
		got := maskArgs("devices.text", args, nil)
		if strings.Contains(string(got), "secret") || !sameJSON(got, tape.Calls[0].Args) {
			t.Errorf("%v: tape keeps %s, the old tape became %s", args, got, tape.Calls[0].Args)
		}
	}
	act := maskArgs("devices.act", []any{"pixel-1", float64(0), map[string]any{"text": "Name"}, map[string]any{"kind": "setText", "text": "a secret note"}}, nil)
	if strings.Contains(string(act), "secret") {
		t.Fatalf("typed text reached the tape: %s", act)
	}
}

func TestDroppingTheDeviceOfACheckpointIsNotWeaker(t *testing.T) {
	t.Parallel()
	check := func(args map[string]string) []scripthost.Check {
		return []scripthost.Check{{Kind: scripthost.CheckHard, Name: "home", Args: args}}
	}
	old := check(map[string]string{"device": "device", "app": `"com.a.b"`})
	if w := Weakened(old, check(map[string]string{"app": `"com.a.b"`})); len(w) != 0 {
		t.Fatalf("an edit that drops the id waits for the owner: %v", w)
	}
	for name, after := range map[string]map[string]string{
		"condition dropped with it": {},
		"another app":               {"app": `"com.c.d"`},
	} {
		if len(Weakened(old, check(after))) != 1 {
			t.Errorf("%s passed", name)
		}
	}
}
