package toolbox_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/slots"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/work"
)

type made struct{}

func (made) CreateDisplay(context.Context, slots.Shape) (int, error) { return 4, nil }
func (made) RemoveDisplay(context.Context, int) error                { return nil }

func TestAnAgentGetsADisplayOfItsOwn(t *testing.T) {
	t.Parallel()
	m := slots.NewManager(made{}, time.Now)
	m.SetBudget(slots.DefaultProfile(0, 0))
	m.DisplaysPresent([]int{0})
	ws := work.New(work.Options{Slots: m})
	box, err := toolbox.Default(toolbox.Deps{Works: ws})
	if err != nil {
		t.Fatal(err)
	}
	a := toolbox.Caller{Kind: "token", ID: "tok_a", Can: scopes("devices.read", "devices.control")}
	id := ""
	lease := func(args string) (float64, []any) {
		t.Helper()
		if id != "" {
			args = strings.Replace(args, "{", `{"work":"`+id+`",`, 1)
		}
		got, err := call(t, box, a, "lease_request", args)
		if err != nil {
			t.Fatal(err)
		}
		id, _ = got["work"].(string)
		l := got["leases"].([]any)[0].(map[string]any)
		return l["display"].(float64), l["apps"].([]any)
	}
	if n, _ := lease(`{"apps":["com.example.app"],"waitMs":1000}`); n != 0 {
		t.Fatalf("display %v", n)
	}
	if n, apps := lease(`{"own":true,"apps":["com.example.app"],"waitMs":1000}`); n != 4 || len(apps) != 1 {
		t.Fatalf("display %v %v", n, apps)
	}
	if n, apps := lease(`{"resources":["keyboard"],"waitMs":1000}`); n != 4 || len(apps) != 1 {
		t.Fatalf("more rights moved the work to display %v %v", n, apps)
	}
	if n, _ := lease(`{"own":true,"waitMs":1000}`); n != 4 {
		t.Fatalf("display %v", n)
	}
	if _, err := call(t, box, a, "lease_request", `{"own":true,"display":0}`); !errors.Is(err, toolbox.ErrArgs) {
		t.Fatal(err)
	}
	for _, tool := range box.List(a) {
		if tool.Name == "lease_request" {
			if s, _ := json.Marshal(tool.Schema); !strings.Contains(tool.Description, "main screen") || !strings.Contains(string(s), `"own"`) {
				t.Fatal("the tool does not say how to get a display")
			}
		}
	}
}
