package wire

import (
	"bytes"
	"encoding/json"
	"net/netip"
	"strings"
	"testing"
)

func TestTheOrdersOfAMoveOfPopcan(t *testing.T) {
	t.Parallel()
	const job, was = "sjob_aaaaaaaaaaaaaaaa", "m_aaaaaaaaaaaaaaaa"
	digest, sum, k := "sha256:"+strings.Repeat("0a", 32), strings.Repeat("0b", 32), key(t, 1).Public()
	begin := MainBegins{Job: job, Sum: sum, Term: key(t, 2).Prove(8, "m_bbbbbbbbbbbbbbbb"), Was: was, Key: k, Address: Main.Next()}
	with := func(change func(*MainBegins)) MainBegins {
		b := begin
		change(&b)
		return b
	}
	for name, x := range map[string]struct {
		kind Kind
		body any
		ok   bool
	}{
		"ground":                {MainGround, MainGrounds{Job: job, Digest: digest}, true},
		"ground by a name":      {MainGround, MainGrounds{Job: job, Digest: "popcan:latest"}, false},
		"fetch":                 {MainFetch, MainFetches{Job: job}, true},
		"the last fetch":        {MainFetch, MainFetches{Job: job, Last: true}, true},
		"a job that is a path":  {MainFetch, MainFetches{Job: "../x"}, false},
		"drop":                  {MainDrop, MainDrops{Job: job}, true},
		"clear":                 {MainClear, MainClears{}, true},
		"clear with a field":    {MainClear, MainDrops{Job: job}, false},
		"begin":                 {MainBegin, begin, true},
		"begin without a sum":   {MainBegin, with(func(b *MainBegins) { b.Sum = "" }), false},
		"begin without a term":  {MainBegin, with(func(b *MainBegins) { b.Term = Term{} }), false},
		"begin without a key":   {MainBegin, with(func(b *MainBegins) { b.Key = Key{} }), false},
		"begin with its own ip": {MainBegin, with(func(b *MainBegins) { b.Address = Main }), false},
		"begin at any address":  {MainBegin, with(func(b *MainBegins) { b.Address = netip.MustParseAddr("192.0.2.1") }), false},
	} {
		if err := order(x.kind, 0, x.body).Check(); (err == nil) != x.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
	if order(MainFetch, 1, MainFetches{Job: job}).Check() == nil {
		t.Error("a placement for the machine itself")
	}
}

func TestTheFilesOfAMainMachineStayInItsFolder(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]bool{
		"popcan.db": true, "skills/a b/SKILL.md": true, "..x": true,
		"": false, ".": false, "..": false, "../popcan.db": false, "/etc/passwd": false, "a/../b": false, "a//b": false, "a/": false, `a\b`: false, "a\nb": false, strings.Repeat("a", maxFileName+1): false,
	} {
		if err := (MainList{Files: []MainFile{{Name: name}}}).Check(); (err == nil) != want {
			t.Errorf("%q: %v", name, err)
		}
	}
	for name, l := range map[string]MainList{
		"two of one name": {Files: []MainFile{{Name: "a"}, {Name: "a"}}}, "out of order": {Files: []MainFile{{Name: "b"}, {Name: "a"}}},
		"more after nothing": {More: true}, "too many": {Files: make([]MainFile, MaxMainFiles+1)}, "a size below nothing": {Files: []MainFile{{Name: "a", Size: -1}}},
	} {
		if l.Check() == nil {
			t.Error(name)
		}
	}
}

func TestOnlyTheMainKeySaysThatAnotherOneTookOver(t *testing.T) {
	t.Parallel()
	mine, other := key(t, 1), key(t, 2)
	n := mine.SayNewer(mine.Prove(8, "m_aaaaaaaaaaaaaaaa"), "https://panel.example.com")
	if n.Check() != nil || !mine.ProvesNewer(n, 7) {
		t.Fatal("the true one is not believed")
	}
	if mine.ProvesNewer(n, 8) || other.ProvesNewer(n, 7) {
		t.Error("an old term or another key is believed")
	}
	lie := n
	lie.Panel = "https://elsewhere.example.com"
	if mine.ProvesNewer(lie, 7) {
		t.Error("another address of the panel is believed")
	}
	if forged := other.SayNewer(n.Term, n.Panel); mine.ProvesNewer(forged, 7) {
		t.Error("a term that was seen is enough")
	}
	if (PrivateKey{}).ProvesNewer(Newer{Term: n.Term, Panel: n.Panel}, 7) {
		t.Error("no key proves something")
	}
}

func TestWhatAMachineSaysOfItsRole(t *testing.T) {
	t.Parallel()
	f := Facts{Protocol: Protocol, Main: &MainSide{State: "waits", Job: "sjob_aaaaaaaaaaaaaaaa", Ready: true}}
	b, err := json.Marshal(f)
	var got Facts
	if err != nil || Decode(bytes.NewReader(b), MaxMessage, &got) != nil || got.Main == nil || !got.Main.Ready {
		t.Fatal(err, got.Main)
	}
	for name, s := range map[string]MainSide{"a long word": {State: strings.Repeat("a", 17)}, "a job that is none": {State: "waits", Job: "x"}, "a line": {Code: "a\nb"}} {
		if (Facts{Protocol: Protocol, Main: &s}).Check() == nil {
			t.Error(name)
		}
	}
	for app, want := range map[string]bool{"notes": true, "": false, "../notes": false} {
		if err := (Question{Protocol: Protocol, Kind: AskAppPlan, App: app}).Check(); (err == nil) != want {
			t.Errorf("%q: %v", app, err)
		}
	}
	if (Question{Protocol: Protocol, Kind: AskApps, App: "notes"}).Check() == nil {
		t.Error("an app for a question about all")
	}
}
