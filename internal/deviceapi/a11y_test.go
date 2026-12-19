package deviceapi_test

import (
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi"
)

func TestBridgeEventsAreCapped(t *testing.T) {
	long := strings.Repeat("x", 10000)
	s, err := deviceapi.DecodeUISnapshot([]byte(`{"display":0,"seq":3,"windows":[{"windowId":1,"display":0,"type":"application","package":"bad package","title":"` + long + `","nodes":[{"ref":"x"}]}],` +
		`"nodes":[{"nodeId":"w1:1","windowId":1,"name":"` + long + `","childIds":["w1:2","bad id"],"bounds":[1,2,3],"customActions":[{"id":1,"label":"Go"}],"package":"org.example.app"},` +
		`{"nodeId":"bad id","windowId":1},{"nodeId":"w1:3","windowId":-1},{"nodeId":"w1:4","windowId":1,"parent":"bad id"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Windows) != 1 || s.Windows[0].Package != "" || len(s.Windows[0].Title) > 4096 || s.Windows[0].Nodes != nil {
		t.Fatalf("window: %+v", s.Windows)
	}
	if len(s.Nodes) != 1 {
		t.Fatalf("nodes: %+v", s.Nodes)
	}
	n := s.Nodes[0]
	if len(n.Name) > 4096 || len(n.ChildIDs) != 1 || n.Bounds != nil || n.Package != "org.example.app" || len(n.CustomActions) != 1 {
		t.Fatalf("node: %+v", n)
	}
	p, err := deviceapi.DecodeUISnapshot([]byte(`{"display":0,"seq":4,"windows":[{"windowId":1}],"nodes":[{"nodeId":"w1:1","windowId":1}],"paused":{"reason":"excluded","package":"com.bank.app"}}`))
	if err != nil || len(p.Windows) != 0 || len(p.Nodes) != 0 || p.Paused == nil || p.Paused.Package != "com.bank.app" {
		t.Fatalf("paused: %+v %v", p, err)
	}
	for _, bad := range []string{`{"display":-1,"seq":1}`, `{"display":0,"seq":-1}`, `[]`, `{"display":0,"seq":1,"nodes":"x"}`} {
		if _, err := deviceapi.DecodeUISnapshot([]byte(bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	d, err := deviceapi.DecodeUIDelta([]byte(`{"display":0,"seq":5,"added":[],"changed":[],"removed":["w1:2","bad id"]}`))
	if err != nil || len(d.Removed) != 1 || d.Windows != nil {
		t.Fatalf("delta: %+v %v", d, err)
	}
	a, err := deviceapi.DecodeUIAnnounce([]byte(`{"display":0,"kind":"toast","politeness":"loud","text":"Saved","nodeId":"bad id","package":"org.example.app"}`))
	if err != nil || a.Politeness != "polite" || a.NodeID != "" || a.Text != "Saved" {
		t.Fatalf("announce: %+v %v", a, err)
	}
	if _, err := deviceapi.DecodeUIAnnounce([]byte(`{"display":0,"kind":"shout","text":"x"}`)); err == nil {
		t.Fatal("unknown kind")
	}
	if _, err := deviceapi.DecodeUIFocus([]byte(`{"display":0,"kind":"input","nodeId":"w1:2"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := deviceapi.DecodeUIPaneTitle([]byte(`{"display":0,"change":"appeared","title":"Filters"}`)); err != nil {
		t.Fatal(err)
	}
	st, err := deviceapi.DecodeA11yState([]byte(`{"mode":"device","packages":["a.b","bad"],"excludePackages":["com.bank.app","com.bank.app"],"bridge":true,"service":true,"reason":"why"}`))
	if err != nil || len(st.Packages) != 1 || len(st.ExcludePackages) != 1 || st.Reason != "" {
		t.Fatalf("state: %+v %v", st, err)
	}
}

func TestBridgeActsAreChecked(t *testing.T) {
	p, id := 3.0, 2
	for _, a := range []deviceapi.BridgeAct{
		{NodeID: "w1:2", Action: "click"},
		{Ref: "w1:0.1", Action: "setText", Value: "hi"},
		{NodeID: "w1:2", Action: "setProgress", Progress: &p},
		{NodeID: "w1:2", Action: "custom", CustomID: &id},
	} {
		if err := a.Validate(); err != nil {
			t.Errorf("%+v: %v", a, err)
		}
	}
	for _, a := range []deviceapi.BridgeAct{
		{Action: "click"},
		{NodeID: "w1:2", Ref: "w1:0", Action: "click"},
		{NodeID: "w1 2", Action: "click"},
		{NodeID: "w1:2", Action: "eval"},
		{NodeID: "w1:2", Action: "setProgress"},
		{NodeID: "w1:2", Action: "click", CustomID: &id},
	} {
		if err := a.Validate(); err == nil {
			t.Errorf("accepted %+v", a)
		}
	}
}
