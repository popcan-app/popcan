package app

import (
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/contracts/bundle"

	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/doctor"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/reach"
	"github.com/popcan-app/popcan/internal/shell"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/tunnel"
)

var aboutSupport = regexp.MustCompile(`(?i)ticket|support`)

func TestOnlyTheOwnerGetsIntoHelp(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	e.set("agents.read", "all")
	ctx := t.Context()
	_, dev, err := e.a.Auth.CreateAPIToken(ctx, "popcan.app", []string{"*"})
	if err != nil {
		t.Fatal(err)
	}
	_, lite := e.lite("Phone app", "*")
	_, wide, _, err := e.a.Auth.CreateOwnerToken(ctx, "Agent", []string{"*"}, 0, auth.ModeDev)
	if err != nil {
		t.Fatal(err)
	}
	ticket := strings.Repeat("a", 26)
	routes := 0
	for path, item := range e.a.API.API.OpenAPI().Paths {
		for method, op := range map[string]*huma.Operation{
			http.MethodGet: item.Get, http.MethodPost: item.Post, http.MethodPut: item.Put, http.MethodPatch: item.Patch, http.MethodDelete: item.Delete,
		} {
			if op == nil || !slices.Contains(op.Tags, "Help") || !strings.HasPrefix(path, "/api/v1/tickets") {
				continue
			}
			routes++
			if op.Metadata["scope"] != nil {
				t.Errorf("%s has a scope", op.OperationID)
			}
			at := strings.ReplaceAll(path, "{ticket}", ticket)
			if op.OperationID == "tickets-checks" {
				at += "?topic=phone"
			}
			for who, token := range map[string]string{"a token": dev, "a lite token": lite, "an agent": wide} {
				if code, b := e.ask(token, method, at, `{"topic":"phone","text":"Hi"}`); code != http.StatusForbidden {
					t.Errorf("%s, %s %s: %d %s", who, method, at, code, b)
				}
			}
			if code, _ := e.ask("pcs_x", method, at, `{"topic":"phone","text":"Hi"}`); code != http.StatusUnauthorized {
				t.Errorf("a stranger, %s %s: %d", method, at, code)
			}
		}
	}
	if routes != 8 {
		t.Errorf("%d routes of Help were tried", routes)
	}

	yes := func(string) bool { return true }
	for _, c := range []toolbox.Caller{{Kind: "agent", ID: "builtin", Can: yes}, {Kind: "token", ID: "x", Can: yes}, {Kind: "token", ID: "x", Can: yes, Lite: true}, {Kind: "owner", Can: yes}} {
		for _, tool := range e.a.Agents.Box.List(c, toolbox.GroupSkill, toolbox.GroupCard, toolbox.GroupMore) {
			if aboutSupport.MatchString(tool.Name) {
				t.Errorf("%s has the tool %s", c.Kind, tool.Name)
			}
		}
	}
	for _, name := range append(toolNames(t, e.mcp(dev)), toolNames(t, e.mcp(lite))...) {
		if aboutSupport.MatchString(name) {
			t.Errorf("a program has the tool %s", name)
		}
	}
	for _, need := range skills.Needs {
		if aboutSupport.MatchString(need) {
			t.Errorf("a skill can need %s", need)
		}
	}

	counts := func(token string) map[string]int {
		t.Helper()
		var st shell.Status
		code, b := e.ask(token, http.MethodGet, "/api/v1/shell", "")
		if err := json.Unmarshal([]byte(b), &st); err != nil || code != http.StatusOK {
			t.Fatal(code, b, err)
		}
		return st.Counts
	}
	e.a.supportUnseen(ctx, ticket, true)
	for who, token := range map[string]string{"a token": dev, "a lite token": lite} {
		if _, b := e.ask(token, http.MethodGet, "/api/v1/inbox", ""); strings.Contains(b, ticket) {
			t.Errorf("%s reads the talk in the Inbox: %s", who, b)
		}
	}
	if _, ok := counts(dev)["help"]; ok {
		t.Error("a token is told how many answers there are")
	}
	if _, b := e.ask(e.owner, http.MethodGet, "/api/v1/inbox", ""); !strings.Contains(b, `"ticket":"`+ticket+`"`) || !strings.Contains(b, inbox.SupportKey) {
		t.Errorf("the owner is not led to the talk: %s", b)
	}
	if n, ok := counts(e.owner)["help"]; !ok || n != 0 {
		t.Error("the owner is not told how many answers there are")
	}
	if code, b := e.ask(e.owner, http.MethodGet, "/api/v1/tickets/checks?topic=phone", ""); code != http.StatusOK || !strings.Contains(b, `"id":"memory"`) {
		t.Errorf("the checks: %d %s", code, b)
	}
	if code, b := e.ask(e.owner, http.MethodGet, "/api/v1/tickets/checks?topic=calls", ""); code != http.StatusOK || !strings.Contains(b, `"checks":[]`) {
		t.Errorf("a topic without checks: %d %s", code, b)
	}
}

func TestWhatHelpSaysAboutTheAddress(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	ctx := t.Context()
	found := func(want string) {
		t.Helper()
		var got []string
		for _, f := range e.a.topicChecks(ctx, bundle.TopicAddress) {
			got = append(got, f.ID+" "+f.Result)
			if f.Detail == "" || strings.Contains(f.Detail, "example") {
				t.Errorf("%s says %q", f.ID, f.Detail)
			}
		}
		if s := strings.Join(got, ", "); s != want {
			t.Errorf("got %q, want %q", s, want)
		}
	}
	checked := func(kind, address, problems string) {
		t.Helper()
		if err := e.a.Store.Q.AddressCheckPut(ctx, db.AddressCheckPutParams{Kind: kind, Address: address, At: 1, Problems: problems}); err != nil {
			t.Fatal(err)
		}
	}
	found("")
	e.set("server.origin", "https://panel.example")
	found("panel-address warn")
	checked(reach.Panel, "https://panel.example", `[]`)
	found("panel-address ok")
	e.set("server.pagesOrigin", "https://pages.example")
	checked(reach.Pages, "https://pages.example", `["otherHost","noLive"]`)
	found("pages-address fail, panel-address ok")
	checked(reach.Panel, "https://panel.example", `["noLive"]`)
	found("pages-address fail, panel-address warn")
	for _, p := range []string{reach.Unreachable, reach.OtherPort, reach.OtherHost, reach.NoTLS, reach.NoLive, reach.ProxyUnset, reach.ProxySilent} {
		if addressProblems[p].say == "" {
			t.Errorf("no words for %s", p)
		}
	}
}

func TestWhatHelpSaysAboutTheTunnel(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		st   tunnel.Status
		on   bool
		want doctor.Status
	}{
		{tunnel.Status{State: tunnel.StateOff}, false, ""},
		{tunnel.Status{State: tunnel.StateUnavailable}, false, ""},
		{tunnel.Status{State: tunnel.StateOff, Failed: &tunnel.FailedTry{}}, false, doctor.Fail},
		{tunnel.Status{State: tunnel.StateConnected}, true, doctor.OK},
		{tunnel.Status{State: tunnel.StateConnecting}, true, doctor.Warn},
		{tunnel.Status{State: tunnel.StateConnecting, Problem: "helper"}, true, doctor.Fail},
		{tunnel.Status{State: tunnel.StateUnavailable}, true, doctor.Fail},
		{tunnel.Status{State: tunnel.StateUnfinished}, true, doctor.Fail},
		{tunnel.Status{State: tunnel.StateWorking}, true, doctor.Warn},
	} {
		if r := tunnelFound(tc.st, tc.on); r.Status != tc.want && r.Detail != "" || (r.Detail == "") != (tc.want == "") {
			t.Errorf("%+v %v: %+v", tc.st, tc.on, r)
		}
	}
}
