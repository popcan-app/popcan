package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/notify"
	"github.com/popcan-app/popcan/internal/push"
	"github.com/popcan-app/popcan/internal/push/pushtest"
)

func pushEnv(t *testing.T) (*signInEnv, *pushtest.Service) {
	t.Helper()
	service := pushtest.New(t)
	return newSignInEnv(t, func(a *App) { a.pushClient = service.Client() }), service
}

func (e *signInEnv) pushTo(s *pushtest.Service) (*pushtest.Browser, push.PushDevice) {
	e.t.Helper()
	var key struct{ Key string }
	code, body := e.send(e.owner, http.MethodPost, "/api/v1/push/key", "")
	if err := json.Unmarshal([]byte(body), &key); code != http.StatusOK || err != nil || key.Key == "" {
		e.t.Fatalf("key: %d %s", code, body)
	}
	b := s.Subscribe(key.Key)
	code, body = e.send(e.owner, http.MethodPost, "/api/v1/push/devices", subJSON(b))
	var d push.PushDevice
	if err := json.Unmarshal([]byte(body), &d); code != http.StatusOK || err != nil {
		e.t.Fatalf("add: %d %s", code, body)
	}
	return b, d
}

func subJSON(b *pushtest.Browser) string {
	return fmt.Sprintf(`{"endpoint":%q,"key":%q,"secret":%q}`, b.Endpoint, b.Key, b.Secret)
}

func waitPush(t *testing.T, s *pushtest.Service, b *pushtest.Browser) pushtest.Notice {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if got := s.Got(b); len(got) > 0 {
			return got[len(got)-1]
		}
	}
	t.Fatalf("nothing came: %v", s.Refusals())
	return pushtest.Notice{}
}

func TestAMissedCallReachesTheOwnersBrowserUntilTheySignOut(t *testing.T) {
	t.Parallel()
	e, service := pushEnv(t)
	b, d := e.pushTo(service)

	if code, body := e.send(e.owner, http.MethodPost, "/api/v1/push/devices/"+d.ID+"/test", ""); code != http.StatusNoContent {
		t.Fatalf("test: %d %s", code, body)
	}
	if n := waitPush(t, service, b); n.Path != "/settings/notifications" {
		t.Fatalf("%+v", n)
	}
	if _, err := e.a.Surfaces.Inbox.Post(t.Context(), inbox.Message{Kind: inbox.KindMessage, Sender: "Phone", Title: "Missed call", Body: "Mira Okafor", Push: inbox.PushCall}); err != nil {
		t.Fatal(err)
	}
	if n := waitPush(t, service, b); n.Title != "Popcan" || n.Text != "Missed call." {
		t.Fatalf("%+v", n)
	}
	if code, body := e.send(e.owner, http.MethodPatch, "/api/v1/push/devices/"+d.ID, `{"words":true}`); code != http.StatusNoContent {
		t.Fatalf("words: %d %s", code, body)
	}
	if all, err := e.a.Push.Devices(t.Context()); err != nil || len(all) != 1 || !all[0].Words {
		t.Fatalf("%+v %v", all, err)
	}
	if code, body := e.send(e.owner, http.MethodPut, "/api/v1/push/here", subJSON(b)); code != http.StatusOK {
		t.Fatalf("renew: %d %s", code, body)
	}
	if code, body := e.send(e.owner, http.MethodDelete, "/api/v1/session", ""); code != http.StatusOK {
		t.Fatalf("sign out: %d %s", code, body)
	}
	if all, err := e.a.Push.Devices(t.Context()); err != nil || len(all) != 0 {
		t.Fatalf("a signed out browser is still told: %+v %v", all, err)
	}
}

func TestOnlyTheOwnerHasPushDevices(t *testing.T) {
	t.Parallel()
	e, service := pushEnv(t)
	b, d := e.pushTo(service)
	_, token, err := e.a.Auth.CreateAPIToken(t.Context(), "Dev", []string{"*"})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range [][3]string{
		{http.MethodGet, "/api/v1/push/devices"},
		{http.MethodPost, "/api/v1/push/key"},
		{http.MethodPost, "/api/v1/push/devices", subJSON(b)},
		{http.MethodPut, "/api/v1/push/here", subJSON(b)},
		{http.MethodPatch, "/api/v1/push/devices/" + d.ID, `{"words":true}`},
		{http.MethodDelete, "/api/v1/push/devices/" + d.ID},
		{http.MethodPost, "/api/v1/push/devices/" + d.ID + "/test"},
	} {
		if code, body := e.send(token, c[0], c[1], c[2]); code != http.StatusForbidden {
			t.Errorf("%s %s: %d %s", c[0], c[1], code, body)
		}
	}
	bad := `{"endpoint":"https://192.168.1.1/x","key":"` + b.Key + `","secret":"` + b.Secret + `"}`
	if code, body := e.send(e.owner, http.MethodPost, "/api/v1/push/devices", bad); code != http.StatusUnprocessableEntity {
		t.Errorf("an address in the own network: %d %s", code, body)
	}
}

func TestTheOwnerChoosesWhatReachesTheirDevices(t *testing.T) {
	t.Parallel()
	e, _ := pushEnv(t)
	failed := func(want inbox.PushKind) {
		t.Helper()
		title := "Backup failed: " + string(want)
		if err := e.a.Notify.Failed(t.Context(), notify.Failure{Sender: "Backups", Title: title}); err != nil {
			t.Fatal(err)
		}
		all, _, err := e.a.Surfaces.Inbox.List(t.Context(), inbox.FilterAll, "", 50)
		i := slices.IndexFunc(all, func(it inbox.InboxItem) bool { return it.Title == strings.TrimSpace(title) })
		if err != nil || i < 0 || all[i].Push() != want {
			t.Fatalf("want %q: %+v %v", want, all, err)
		}
	}
	failed(inbox.PushFailure)
	e.set("notify.failed", "inbox")
	failed("")

	for value, want := range map[string][2]bool{"push": {true, true}, "inbox": {false, true}, "off": {false, false}} {
		e.set("notify.apps", value)
		if got := [2]bool{e.a.wantsPush(t.Context(), inbox.PushApp), e.a.wantsPush(t.Context(), inbox.PushAppCall)}; got != want {
			t.Errorf("notify.apps %s: %v", value, got)
		}
	}
	if !e.a.wantsPush(t.Context(), inbox.PushQuestion) {
		t.Error("a question stays in the Inbox")
	}
}
