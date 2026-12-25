package app

import (
	"testing"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/deviceapi"
)

func TestAssistTargetIsTheSmallestElementUnderTheTap(t *testing.T) {
	t.Parallel()
	tree := deviceapi.Tree{Windows: []deviceapi.Window{
		{WindowID: 1, Display: 0, Type: "application", Layer: 1, Package: "com.whatsapp", Nodes: []deviceapi.Node{
			{Ref: "w1:0", Text: "Chat with Mom", Bounds: []int{0, 0, 1080, 2400}, Children: []deviceapi.Node{
				{Ref: "w1:0.0", Desc: "Send", Bounds: []int{900, 2200, 1080, 2400}},
				{Ref: "w1:0.1", Text: "hunter22", Password: true, Bounds: []int{0, 2200, 900, 2400}},
			}},
		}},
		{WindowID: 2, Display: 1, Type: "application", Layer: 5, Package: "org.other"},
	}}
	if name, pkg := TargetIn(tree, 0, "device_tap", 950, 2300); name != "Send" || pkg != "com.whatsapp" {
		t.Fatalf("%q %q", name, pkg)
	}
	if name, _ := TargetIn(tree, 0, "device_tap", 100, 2300); name != "" {
		t.Fatalf("a password field named %q", name)
	}
	if name, pkg := TargetIn(tree, 0, "device_act", 950, 2300); name != "" || pkg != "com.whatsapp" {
		t.Fatalf("%q %q", name, pkg)
	}
}

func TestAssistNamesWhatAnActFinds(t *testing.T) {
	t.Parallel()
	tree := deviceapi.Tree{Windows: []deviceapi.Window{{Nodes: []deviceapi.Node{
		{Class: "android.widget.Button", Role: "button", Name: "Back"},
		{Class: "android.widget.Button", Role: "button", Name: "Send", Text: "Send"},
		{Class: "android.widget.EditText", Role: "textbox", Name: "Password", Text: "hunter22", Password: true},
	}}}}
	for want, sel := range map[string]agenttools.Selector{
		"Back":     {Role: "button"},
		"Send":     {Class: "Button", Index: 1},
		"Password": {Role: "textbox"},
		"":         {Name: "Delete"},
	} {
		if got := actName(tree, sel); got != want {
			t.Errorf("%+v: %q, want %q", sel, got, want)
		}
	}
}

func TestTheReaderReadsTheVisiblePage(t *testing.T) {
	t.Parallel()
	if _, ok := ReaderPick(nil); ok {
		t.Fatal("picked a page from none")
	}
	pages := []agenttools.WebPage{{ID: "p1", Package: "com.android.chrome"}, {ID: "p2", Package: "com.bank", Visible: true}}
	if p, ok := ReaderPick(pages); !ok || p.ID != "p2" || p.Package != "com.bank" {
		t.Fatalf("%+v", p)
	}
	if p, _ := ReaderPick(pages[:1]); p.ID != "p1" {
		t.Fatalf("%+v", p)
	}
}
