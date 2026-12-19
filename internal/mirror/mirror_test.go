package mirror

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi"
)

func screenOf(t *testing.T, nodes ...deviceapi.Node) Screen {
	t.Helper()
	return FromTree(deviceapi.Tree{Windows: []deviceapi.Window{{
		WindowID: 7, Display: 0, Type: "application", Layer: 1, Bounds: []int{0, 0, 1080, 2400}, Package: "org.example.chat", Title: "Chats", Nodes: nodes,
	}}}, 0, func(string) string { return "Chat" }, nil)
}

func TestRolesFollowWhatTheNodeIs(t *testing.T) {
	cases := []struct {
		n    deviceapi.BridgeNode
		kids bool
		want string
	}{
		{deviceapi.BridgeNode{Role: "button"}, false, "button"},
		{deviceapi.BridgeNode{Role: "link"}, false, "link"},
		{deviceapi.BridgeNode{Role: "text", Heading: true}, false, "heading"},
		{deviceapi.BridgeNode{Role: "group", PaneTitle: "Settings"}, true, "pane"},
		{deviceapi.BridgeNode{Class: "android.widget.EditText", Editable: true}, false, "textbox"},
		{deviceapi.BridgeNode{Role: "combobox"}, false, "button"},
		{deviceapi.BridgeNode{Role: "option"}, false, "listitem"},
		{deviceapi.BridgeNode{Role: "option", Clickable: true}, false, "button"},
		{deviceapi.BridgeNode{Range: &deviceapi.BridgeRange{Type: "int"}, Actions: []string{"setProgress"}}, false, "slider"},
		{deviceapi.BridgeNode{Range: &deviceapi.BridgeRange{Type: "percent"}}, false, "progressbar"},
		{deviceapi.BridgeNode{Class: "androidx.appcompat.widget.SwitchCompat", Checked: new(true)}, false, "switch"},
		{deviceapi.BridgeNode{Class: "android.widget.RadioButton", CheckedState: "false"}, false, "radio"},
		{deviceapi.BridgeNode{Class: "android.view.View", CheckedState: "mixed"}, false, "checkbox"},
		{deviceapi.BridgeNode{Role: "group", Collection: &deviceapi.BridgeCollection{Rows: 3, Columns: 1}}, true, "list"},
		{deviceapi.BridgeNode{Role: "group", CollectionItem: &deviceapi.BridgeCollectionItem{Row: 1}}, true, "listitem"},
		{deviceapi.BridgeNode{Role: "group", Clickable: true}, true, "button"},
		{deviceapi.BridgeNode{Role: "", Text: "Hello"}, false, "text"},
		{deviceapi.BridgeNode{Role: "group"}, true, "group"},
		{deviceapi.BridgeNode{Role: "document"}, false, ""},
	}
	for _, c := range cases {
		if got := RoleOf(c.n, c.kids); got != c.want {
			t.Errorf("%+v: %q, want %q", c.n, got, c.want)
		}
	}
}

func TestTheTreeBecomesADocument(t *testing.T) {
	s := screenOf(t, deviceapi.Node{Ref: "w7:0", Role: "group", Children: []deviceapi.Node{
		{Ref: "w7:0.0", Role: "text", Text: "Mom"},
		{Ref: "w7:0.1", Role: "button", Clickable: true, Children: []deviceapi.Node{{Ref: "w7:0.1.0", Role: "text", Text: "Send"}}},
		{Ref: "w7:0.2", Role: "textbox", Editable: true, Hint: "Message", Text: "On my way"},
		{Ref: "w7:0.3", Role: "checkbox", Class: "android.widget.CheckBox", Name: "Silent", Checked: new(false), Enabled: new(false)},
		{Ref: "w7:0.4", Role: "image"},
		{Ref: "w7:0.5", Role: "text", Text: "gone", Visible: new(false)},
	}})
	if len(s.Windows) != 1 || s.Windows[0].Kind != "app" || s.Windows[0].App != "Chat" || s.Windows[0].Title != "Chats" || s.Package != "org.example.chat" {
		t.Fatalf("window: %+v", s.Windows)
	}
	b, _ := json.Marshal(s.Windows[0].Nodes)
	want := `[{"id":"w7:0.0","key":"t:text:Mom","role":"text","name":"Mom"},` +
		`{"id":"w7:0.1","key":"t:button:Send","role":"button","name":"Send"},` +
		`{"id":"w7:0.2","key":"t:textbox:Message","role":"textbox","name":"Message","value":"On my way"},` +
		`{"id":"w7:0.3","key":"t:checkbox:Silent","role":"checkbox","name":"Silent","checked":false,"disabled":true}]`
	if string(b) != want {
		t.Fatalf("nodes:\n%s\nwant\n%s", b, want)
	}
}

func TestSemanticsReachTheMirror(t *testing.T) {
	b := NewBridge(0)
	b.Snapshot(deviceapi.UISnapshot{Seq: 1, Windows: []deviceapi.Window{
		{WindowID: 3, Display: 0, Type: "application", Layer: 1, Bounds: []int{0, 0, 1080, 2400}, Package: "org.example.mail"},
		{WindowID: 4, Display: 0, Type: "application", Layer: 2, Bounds: []int{100, 800, 980, 1600}, Package: "org.example.mail", Title: "Delete?"},
		{WindowID: 5, Display: 0, Type: "input_method", Layer: 3, Package: "com.example.ime"},
		{WindowID: 6, Display: 0, Type: "divider"},
	}, Nodes: []deviceapi.BridgeNode{
		{NodeID: "w3:1", WindowID: 3, Role: "list", ChildIDs: []string{"w3:2", "w3:3"}, Collection: &deviceapi.BridgeCollection{Rows: 40, Columns: 1}, Actions: []string{"scrollForward"}},
		{NodeID: "w3:2", WindowID: 3, Parent: "w3:1", Role: "button", Name: "Invoice", CollectionItem: &deviceapi.BridgeCollectionItem{Row: 0}, CustomActions: []deviceapi.BridgeCustomAction{{ID: 9, Label: "Archive"}, {ID: 10}}, Actions: []string{"click", "longClick"}},
		{NodeID: "w3:3", WindowID: 3, Parent: "w3:1", Role: "slider", Name: "Volume", Range: &deviceapi.BridgeRange{Type: "int", Min: new(0.0), Max: new(10.0), Current: new(12.0)}, Actions: []string{"setProgress"}, StateDescription: "Loud"},
		{NodeID: "w4:1", WindowID: 4, Role: "textbox", Name: "PIN", Password: true, TextLength: new(4), Required: true, Invalid: true, Error: "Too short"},
		{NodeID: "w4:2", WindowID: 4, Role: "button", Name: "More", Expanded: new(false), Actions: []string{"expand"}},
	}})
	s := b.Screen(nil, nil)
	if len(s.Windows) != 3 || s.Windows[0].Kind != "app" || s.Windows[1].Kind != "dialog" || s.Windows[1].Title != "Delete?" || s.Windows[2].Kind != "keyboard" {
		t.Fatalf("windows: %+v", s.Windows)
	}
	got, _ := json.Marshal(s.Windows[0].Nodes)
	want := `[{"id":"w3:1","role":"list","actions":["scrollForward"],"children":[` +
		`{"id":"w3:2","key":"t:button:Invoice","role":"button","name":"Invoice","setSize":40,"posInSet":1,"actions":["longClick"],"customActions":[{"id":9,"label":"Archive"}]},` +
		`{"id":"w3:3","key":"t:slider:Volume","role":"slider","name":"Volume","state":"Loud","range":{"min":0,"max":10,"value":10}}]}]`
	if string(got) != want {
		t.Fatalf("app:\n%s\nwant\n%s", got, want)
	}
	got, _ = json.Marshal(s.Windows[1].Nodes)
	want = `[{"id":"w4:1","key":"t:textbox:PIN","role":"textbox","name":"PIN","required":true,"invalid":true,"error":"Too short","password":true,"textLength":4},` +
		`{"id":"w4:2","key":"t:button:More","role":"button","name":"More","expanded":false,"actions":["expand"]}]`
	if string(got) != want {
		t.Fatalf("dialog:\n%s\nwant\n%s", got, want)
	}
}

func TestPasswordsNeverShow(t *testing.T) {
	s := screenOf(t, deviceapi.Node{Ref: "w7:0", Role: "textbox", Editable: true, Password: true, Text: "hunter22", Name: "hunter22", Hint: "Password"})
	b, _ := json.Marshal(s)
	if strings.Contains(string(b), "hunter22") {
		t.Fatalf("password leaked: %s", b)
	}
	if n := s.Windows[0].Nodes[0]; n.Name != "Password" || !n.Password || n.Value != "" {
		t.Fatalf("%+v", n)
	}
	d, err := deviceapi.DecodeUISnapshot([]byte(`{"display":0,"seq":1,"windows":[],"nodes":[{"nodeId":"w1:1","windowId":1,"role":"textbox","inputType":"password","text":"hunter22"}]}`))
	if err != nil || d.Nodes[0].Text != "" || !d.Nodes[0].Password {
		t.Fatalf("decode kept the value: %+v %v", d.Nodes, err)
	}
}

func TestTextIsCleaned(t *testing.T) {
	s := screenOf(t, deviceapi.Node{Ref: "w7:0", Role: "button", Clickable: true, Name: "Pay\u202e 001$\u0007\n now " + strings.Repeat("x", 2000)})
	n := s.Windows[0].Nodes[0]
	if strings.ContainsAny(n.Name, "\u202e\u0007\n") || !strings.HasPrefix(n.Name, "Pay 001$ now x") || len([]rune(n.Name)) > maxName {
		t.Fatalf("%q", n.Name)
	}
}

func TestExcludedAppsShowNothing(t *testing.T) {
	s := FromTree(deviceapi.Tree{Windows: []deviceapi.Window{{WindowID: 1, Type: "application", Package: "com.bank.app", Nodes: []deviceapi.Node{{Ref: "w1:0", Role: "button", Name: "Balance"}}}}}, 0, nil,
		func(p string) bool { return p == "com.bank.app" })
	if s.Paused != "excluded" || s.Package != "com.bank.app" || len(s.Windows) != 0 {
		t.Fatalf("%+v", s)
	}
	b := NewBridge(0)
	b.Snapshot(deviceapi.UISnapshot{Seq: 4, Paused: &deviceapi.UIPause{Reason: "excluded", Package: "com.bank.app"}})
	if s := b.Screen(nil, nil); s.Paused != "excluded" || s.Package != "com.bank.app" {
		t.Fatalf("%+v", s)
	}
}

func TestOtherDisplaysAndHugeTreesStayOut(t *testing.T) {
	var kids []deviceapi.Node
	for i := range MaxNodes + 50 {
		kids = append(kids, deviceapi.Node{Ref: "w1:0." + string(rune('a'+i%26)) + strings.Repeat("x", i/26), Role: "button", Name: "b", Clickable: true})
	}
	s := FromTree(deviceapi.Tree{Windows: []deviceapi.Window{
		{WindowID: 1, Display: 0, Type: "application", Nodes: []deviceapi.Node{{Ref: "w1:0", Role: "list", Children: kids}}},
		{WindowID: 2, Display: 3, Type: "application", Nodes: []deviceapi.Node{{Ref: "w2:0", Role: "button", Name: "elsewhere"}}},
	}}, 0, nil, nil)
	if !s.Truncated || len(s.Windows) != 1 || len(s.Windows[0].Nodes[0].Children) != MaxNodes-1 {
		t.Fatalf("truncated=%v windows=%d", s.Truncated, len(s.Windows))
	}
}

func TestTheGuardRefusesAnotherElement(t *testing.T) {
	s := screenOf(t, deviceapi.Node{Ref: "w7:0", Role: "button", Name: "Send", Clickable: true})
	n, ok := s.Find("w7:0")
	if !ok || !Same(n, Expect{Role: "button", Name: "Send"}) {
		t.Fatal("same element refused")
	}
	if Same(n, Expect{Role: "button", Name: "Delete"}) || Same(n, Expect{Role: "link", Name: "Send"}) {
		t.Fatal("another element passed")
	}
	if _, ok := s.Find("w7:9"); ok {
		t.Fatal("found a missing ref")
	}
}

func TestDeltasKeepTheTreeAndGapsAskForASnapshot(t *testing.T) {
	b := NewBridge(0)
	if b.Delta(deviceapi.UIDelta{Seq: 1}) {
		t.Fatal("delta before a snapshot")
	}
	b.Snapshot(deviceapi.UISnapshot{Seq: 1, Windows: []deviceapi.Window{{WindowID: 1, Type: "application"}}, Nodes: []deviceapi.BridgeNode{
		{NodeID: "w1:1", WindowID: 1, Role: "list", ChildIDs: []string{"w1:2"}},
		{NodeID: "w1:2", WindowID: 1, Parent: "w1:1", Role: "button", Name: "One"},
	}})
	if !b.Delta(deviceapi.UIDelta{
		Seq: 2, Added: []deviceapi.BridgeNode{{NodeID: "w1:3", WindowID: 1, Parent: "w1:1", Role: "button", Name: "Two"}},
		Changed: []deviceapi.BridgeNode{{NodeID: "w1:1", WindowID: 1, Role: "list", ChildIDs: []string{"w1:3"}}}, Removed: []string{"w1:2"},
	}) {
		t.Fatal("delta refused")
	}
	s := b.Screen(nil, nil)
	if l := s.Windows[0].Nodes; len(l) != 1 || len(l[0].Children) != 1 || l[0].Children[0].Name != "Two" {
		t.Fatalf("%+v", s.Windows)
	}
	if b.Delta(deviceapi.UIDelta{Seq: 4}) {
		t.Fatal("gap accepted")
	}
}

func TestCyclesAndOrphansDoNotHang(t *testing.T) {
	b := NewBridge(0)
	b.Snapshot(deviceapi.UISnapshot{Seq: 1, Windows: []deviceapi.Window{{WindowID: 1, Type: "application"}}, Nodes: []deviceapi.BridgeNode{
		{NodeID: "w1:1", WindowID: 1, Role: "group", ChildIDs: []string{"w1:2", "w1:1"}},
		{NodeID: "w1:2", WindowID: 1, Parent: "w1:1", Role: "group", ChildIDs: []string{"w1:1"}},
		{NodeID: "w1:3", WindowID: 1, Parent: "w1:9", Role: "button", Name: "Orphan"},
	}})
	s := b.Screen(nil, nil)
	if _, ok := s.Find("w1:3"); !ok {
		t.Fatalf("%+v", s)
	}
}
