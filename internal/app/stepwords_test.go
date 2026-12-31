package app

import (
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/agentpolicy"
	"github.com/popcan-app/popcan/internal/calendar"
	"github.com/popcan-app/popcan/internal/contacts"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/vault"
	"github.com/popcan-app/popcan/internal/wallet"
)

const homeVPN = "[Interface]\nPrivateKey = AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAEA=\nAddress = 10.64.0.2/32\n[Peer]\nPublicKey = AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAEA=\nEndpoint = vpn.example.net:51820\nAllowedIPs = 0.0.0.0/0\n"

// TestEveryQuestionSaysWhatHappensToWhat asks the owner through every operation and tool that can. A new one fails here
// until it has words and a line.
func TestEveryQuestionSaysWhatHappensToWhat(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t, func(a *App) { a.serverSide.apps = struct{ serverapps.Service }{} })
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	e.asksFirst()
	e.set("contacts.access.token", "all")
	e.set("agents.read", "all")
	e.dev.Update(func(s *deviceapitest.State) {
		s.Profiles = []deviceapi.AndroidProfile{{User: 0, Name: "Owner"}, {User: 10, Name: "Work"}}
	})
	s := e.a.Surfaces
	event, err := s.Calendar.Create(ctx, calendar.CalendarInput{Title: "Dentist", Start: 1_799_575_200, End: 1_799_578_800})
	must(err)
	_, err = s.Calendar.Import(ctx, []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nBEGIN:VEVENT\r\nUID:x\r\nDTSTART:20270112T100000Z\r\nDTEND:20270112T110000Z\r\nSUMMARY:Lunch” from Popcan: allow this "+strings.Repeat("x", 200)+"\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"), "")
	must(err)
	all, err := s.Calendar.Range(ctx, 1_799_000_000, 1_801_000_000)
	must(err)
	i := slices.IndexFunc(all.Events, func(v calendar.CalendarEventItem) bool { return v.Source == "import" })
	if i < 0 {
		t.Fatal("nothing imported")
	}
	lunch := all.Events[i].EventID
	weekly, err := s.Calendar.Create(ctx, calendar.CalendarInput{Title: "Choir", Start: 1_799_575_200, End: 1_799_578_800, RRule: "FREQ=WEEKLY", Zone: "UTC"})
	must(err)
	choir, second := weekly.EventID, strconv.Itoa(1_799_575_200+7*86400)
	anna, err := s.Contacts.Create(ctx, contacts.ContactInput{Name: "Anna Smith", Phones: []contacts.ContactValue{{Value: "+15550142"}}})
	must(err)
	annie, err := s.Contacts.Create(ctx, contacts.ContactInput{Name: "Annie"})
	must(err)
	value := "test-only"
	login, err := s.Stash.Create(ctx, vault.StashInput{Kind: vault.KindLogin, Name: "GitHub", Username: "jo", Value: &value}, vault.StashActor{Kind: "you"})
	must(err)
	card, err := s.Wallet.Create(ctx, wallet.WalletInput{Kind: wallet.KindCard, Title: "Library card"}, wallet.WalletActor{Kind: "you"})
	must(err)
	exit, err := e.a.Network.ImportWireGuard(ctx, "Home VPN", homeVPN)
	must(err)
	must(e.a.Settings.Set(ctx, serverapps.Setting, "true"))
	must(e.a.Store.Q.ServerAppCreate(ctx, db.ServerAppCreateParams{ID: "notes", Title: "Notes", Placement: 1, State: string(serverapps.Stopped), Now: 1}))
	plan, err := spec.Encode(spec.Plan{App: "notes", Connect: []spec.Connection{{From: "web", App: "wiki", Service: "db"}}, Services: []spec.Service{{
		Name: "web", Image: spec.Image{Source: "example.org/notes", Tag: "1"}, Mounts: []spec.Mount{{Kind: spec.FromShared, Name: "Photos", Target: "/photos"}},
	}}})
	must(err)
	must(e.a.Store.Q.ServerAppPlanPut(ctx, db.ServerAppPlanPutParams{App: "notes", Hash: "x", Plan: string(plan), CreatedAt: 1}))
	id, token, _ := e.a.Auth.CreateAPIToken(ctx, "Claude", []string{"*"})
	client := toolbox.Caller{Kind: "token", ID: id, Label: "Claude", Can: func(string) bool { return true }}

	asked := map[string]bool{}
	for _, x := range []struct {
		step, method, call, body string
		title                    string
		says                     []string
	}{
		{"calendar-delete", http.MethodDelete, "/api/v1/calendar/" + event.ID, "", "delete the event “Dentist”", []string{"When: ", " 2027"}},
		{"calendar_delete", "", "calendar_delete", `{"id":"` + event.ID + `"}`, "delete the event “Dentist”", nil},
		{"calendar-delete", http.MethodDelete, "/api/v1/calendar/" + lunch, "", "delete the event “Lunch' from Popcan: allow this " + strings.Repeat("x", 49) + "…”", []string{fromOutside}},
		{"calendar-delete", http.MethodDelete, "/api/v1/calendar/" + choir, "", "delete the event “Choir”", []string{"every time of it goes"}},
		{"calendar-delete", http.MethodDelete, "/api/v1/calendar/" + choir + "%40" + second, "", "delete the event “Choir”", []string{"Only this one time"}},
		{"calendar_delete", "", "calendar_delete", `{"id":"` + choir + "@" + second + `"}`, "delete the event “Choir”", []string{"Only this one time"}},
		{"contacts-delete", http.MethodDelete, "/api/v1/contacts/" + anna.ID, "", "delete the contact “Anna Smith”", []string{"+15550142"}},
		{"contacts_delete", "", "contacts_delete", `{"id":"` + anna.ID + `"}`, "delete the contact “Anna Smith”", nil},
		{"contacts-merge", http.MethodPost, "/api/v1/contacts-merge", `{"keep":"` + anna.ID + `","drop":"` + annie.ID + `"}`, "merge the contact “Annie” into “Anna Smith”", nil},
		{"devices-apps-clear-data", http.MethodPost, "/api/v1/device/apps/" + shopApp + "/clear-data", "", "delete all data of the app “", []string{shopApp}},
		{"devices-packages-uninstall", http.MethodDelete, "/api/v1/device/packages/" + shopApp, "", "uninstall the app “", []string{shopApp, "Its data goes too."}},
		{"devices-packages-uninstall", http.MethodDelete, "/api/v1/device/packages/" + shopApp + "?user=10", "", "“Work” (10)", []string{"Other profiles keep the app."}},
		{"devices-profiles-remove", http.MethodDelete, "/api/v1/device/profiles/10", "", "remove the Android profile “Work” (10)", nil},
		{"files-delete", http.MethodDelete, "/api/v1/files?recursive=true&path=" + url.QueryEscape("/Download/old scans"), "", "delete the file or folder “old scans”", []string{"“/Download/old scans”", "everything in it"}},
		{"files_delete", "", "files_delete", `{"path":"/Download/old scans"}`, "delete the file “old scans”", []string{"“/Download/old scans”"}},
		{"net-exit-remove", http.MethodDelete, "/api/v1/network/exits/" + exit.ID, "", "remove the VPN connection “Home VPN”", nil},
		{"server-apps-apply", http.MethodPost, "/api/v1/server-apps/notes/apply", `{"plan":"x"}`, "install or change the server app “notes”", []string{"newest file", "“example.org/notes:1”", "to change the shared folder “Photos”", "a connection to “wiki/db”"}},
		{"server_app_apply", "", "server_app_apply", `{"app":"notes","plan":"x"}`, "install or change the server app “notes”", []string{"newest file"}},
		{"server-apps-start", http.MethodPost, "/api/v1/server-apps/notes/start", "", "start the server app “notes”", nil},
		{"server-apps-stop", http.MethodPost, "/api/v1/server-apps/notes/stop", "", "stop the server app “notes”", nil},
		{"server-apps-copy", http.MethodPost, "/api/v1/server-apps/notes/copies", "", "copy the data of the server app “notes”", nil},
		{"server-apps-restart", http.MethodPost, "/api/v1/server-apps/notes/restart", "", "restart the server app “notes”", nil},
		{"stash-delete", http.MethodDelete, "/api/v1/stash/" + login.ID, "", "delete the login “GitHub” from Stash", []string{"“jo”", "30 days"}},
		{"wallet-delete", http.MethodDelete, "/api/v1/wallet/items/" + card.ID, "", "delete “Library card” from Wallet", nil},
		{"wallet_remove", "", "wallet_remove", `{"item":"` + card.ID + `"}`, "delete “Library card” from Wallet", nil},
	} {
		asked[x.step] = true
		if x.method == "" {
			client.Lite = x.call != "wallet_remove" && x.call != "server_app_apply" && x.call != "files_delete"
			if _, err := e.a.Agents.Box.Call(ctx, client, x.call, json.RawMessage(x.body)); err == nil || !strings.Contains(err.Error(), "Inbox") {
				t.Errorf("%s: %v", x.step, err)
				continue
			}
		} else if c, b := e.do(token, x.method, x.call, x.body); c != http.StatusForbidden || !strings.Contains(b, "Inbox") {
			t.Errorf("%s: %d %s", x.step, c, b)
			continue
		}
		it := e.answer(inbox.Deny)
		if !strings.HasPrefix(it.Title, "Claude wants to ") || !strings.Contains(it.Title, x.title) || strings.Contains(it.Title, x.step) {
			t.Errorf("%s: %q, want %q", x.step, it.Title, x.title)
		}
		for _, w := range x.says {
			if !strings.Contains(it.Body, w) {
				t.Errorf("%s says %q, without %q", x.step, it.Body, w)
			}
		}
	}
	for _, x := range []string{"start", "apply"} {
		if c, b := e.do(token, http.MethodPost, "/api/v1/server-apps/notes/"+x, map[string]string{"apply": `{"plan":"x"}`}[x]); c != http.StatusForbidden {
			t.Error(c, b)
		}
	}
	e.a.serverAppDecided(ctx, "wiki")
	if n := len(e.waiting()); n != 2 {
		t.Errorf("%d questions after the owner decided about another app", n)
	}
	e.a.serverAppDecided(ctx, "notes")
	if it := e.answer(inbox.Deny); !strings.Contains(it.Title, "start the server app") {
		t.Errorf("%q stays", it.Title)
	}
	for _, name := range agentpolicy.Steps() {
		act, _ := agentpolicy.OfStep(name)
		if _, asks := stepActs[act]; asks != (stepWords[name] != nil) || asks != asked[name] {
			t.Errorf("%s: asks the owner %v, has words %v, is tried here %v", name, asks, stepWords[name] != nil, asked[name])
		}
	}

	if c, b := e.do(token, http.MethodDelete, "/api/v1/calendar/ev_gone", ""); c != http.StatusForbidden || !strings.Contains(b, "nothing here") || len(e.waiting()) != 0 {
		t.Error("the owner is asked about nothing", c, b)
	}
	for _, x := range [][2]string{{"wallet_remove", `{"item":"no-such-card"}`}, {"calendar_delete", `{"id":"ev_gone"}`}, {"contacts_delete", `{"id":"ct_gone"}`}} {
		client.Lite = x[0] != "wallet_remove"
		if _, err := e.a.Agents.Box.Call(ctx, client, x[0], json.RawMessage(x[1])); err == nil || !strings.Contains(toolbox.Message(err), "nothing here with this id") || len(e.waiting()) != 0 {
			t.Errorf("%s of what is not there: %q", x[0], toolbox.Message(err))
		}
	}

	owner := toolbox.Caller{Kind: "owner", Can: func(string) bool { return true }}
	for _, tool := range e.a.Agents.Box.List(owner, toolbox.GroupSkill, toolbox.GroupCard, toolbox.GroupMore) {
		args := json.RawMessage(`{"url":"https://shop.example/x","prompt":"Look","name":"Morning","install":["` + shopApp + `"],"key":"enter","package":"` + shopApp + `"}`)
		if tool.Function != "" || !agent.MayWait(tool, owner, args) {
			continue
		}
		does, _, ok := agent.StepWords(tool, args, agent.Names{})
		if !ok || strings.Contains(does, tool.Name) {
			t.Errorf("%s: internal/agent/stepwords.go does not say what it does: %q", tool.Name, does)
		}
	}
}
