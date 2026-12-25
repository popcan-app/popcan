package app

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/agentpolicy"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/hooks"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/toolbox"
)

func TestNotificationsFollowTheAnswerAboutReading(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	ctx := t.Context()
	bank := deviceapi.Notification{Key: "k1", Package: "com.bank.example", AppLabel: "Bank", Title: "Your code is 482913", Text: "Never share it"}
	shop := deviceapi.Notification{Key: "k2", Package: "com.shop.example", AppLabel: "Shop", Title: "Your parcel is here", Text: "Locker open until Friday"}
	e.dev.Update(func(s *deviceapitest.State) { s.Notifications = []deviceapi.Notification{bank, shop} })
	var ids []string
	for _, n := range []deviceapi.Notification{bank, shop} {
		id, err := e.a.Surfaces.Inbox.Notify(ctx, inbox.Notification{App: n.Package, AppLabel: n.AppLabel, Key: n.Key, Title: n.Title, Body: n.Text})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	_, token, err := e.a.Auth.CreateAPIToken(ctx, "reader", []string{"inbox.read", "devices.read"})
	if err != nil {
		t.Fatal(err)
	}
	can := func(string) bool { return true }
	tool := func(name string, c toolbox.Caller) func() string {
		return func() string {
			res, err := e.a.Agents.Box.Call(ctx, c, name, json.RawMessage(`{}`))
			if err != nil {
				return err.Error()
			}
			return res.Text
		}
	}
	get := func(token, path string) func() string {
		return func() string { _, body := e.send(token, http.MethodGet, path, ""); return body }
	}
	own := toolbox.Caller{Kind: "agent", ID: agent.CallerID, Can: can}
	lite := toolbox.Caller{Kind: "token", ID: "tok", Lite: true, Can: can, Holds: can}
	ways := map[string]func() string{
		"the agent's tool":        tool("notifications_recent", own),
		"a client's tool":         tool("notifications_recent", lite),
		"a client's inbox":        tool("inbox_list", lite),
		"the list over the API":   get(token, "/api/v1/inbox"),
		"one item over the API":   get(token, "/api/v1/inbox/"+ids[1]),
		"a code over the API":     get(token, "/api/v1/inbox/"+ids[0]),
		"the phone's list":        get(token, "/api/v1/device/notifications"),
		"the owner's list":        get(e.owner, "/api/v1/inbox"),
		"the phone for the owner": get(e.owner, "/api/v1/device/notifications"),
	}
	for _, answer := range []string{agentpolicy.ReadNothing, agentpolicy.ReadCodes, agentpolicy.ReadAll} {
		e.set(agentpolicy.KeyRead, answer)
		for way, read := range ways {
			got := read()
			switch owner := strings.Contains(way, "owner"); {
			case owner:
				if !strings.Contains(got, "parcel") || !strings.Contains(got, "482913") {
					t.Errorf("%s: %s lost something: %s", answer, way, got)
				}
			case answer == agentpolicy.ReadAll:
				if want := "parcel"; way != "a code over the API" && !strings.Contains(got, want) {
					t.Errorf("%s: %s shows no notification: %s", answer, way, got)
				}
			default:
				for _, word := range []string{"parcel", "Locker", "Never share", "482913", "Shop"} {
					if strings.Contains(got, word) {
						t.Errorf("%s: %s shows %q: %s", answer, way, word, got)
					}
				}
				if answer == agentpolicy.ReadNothing && strings.Contains(got, "Bank") {
					t.Errorf("%s: %s says who wrote: %s", answer, way, got)
				}
			}
		}
		if got := e.a.readable(ctx, hooks.Notification, "", shop.Package); got != (answer == agentpolicy.ReadAll) {
			t.Errorf("%s: skills are told of notifications: %t", answer, got)
		}
		if err := (agentRules{e.a}).Need(ctx, false, "notifications"); (err == nil) != (answer != agentpolicy.ReadNothing) {
			t.Errorf("%s: the need of a skill: %v", answer, err)
		}
	}
}
