package app

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/apphistory"
	"github.com/popcan-app/popcan/internal/apps"
	"github.com/popcan-app/popcan/internal/asks"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/work"
)

func (e *signInEnv) send(token, method, path, body string) (int, string) {
	e.t.Helper()
	req, err := http.NewRequestWithContext(e.t.Context(), method, e.srv.URL+path, strings.NewReader(body))
	if err != nil {
		e.t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func (e *signInEnv) overview(token string) (apps.AppOverview, apps.AppRow) {
	e.t.Helper()
	code, body := e.send(token, http.MethodGet, "/api/v1/apps/workspaces", "")
	var o apps.AppOverview
	if err := json.Unmarshal([]byte(body), &o); err != nil || code != http.StatusOK {
		e.t.Fatal(code, body)
	}
	for _, r := range o.Apps {
		if r.App == ruledApp {
			return o, r
		}
	}
	e.t.Fatalf("the app is not listed: %s", body)
	return o, apps.AppRow{}
}

func TestTheAppsSectionFollowsTheWork(t *testing.T) {
	e := newSignInEnv(t)
	e.payingSkill()
	e.dev.Update(func(s *deviceapitest.State) {
		for i := range s.Packages {
			s.Packages[i].Enabled = true
		}
	})
	if err := e.a.Workspaces.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, r := e.overview(e.owner); r.State != apps.StateReady || r.Label != "Shop" || len(r.Asks) != 0 {
		t.Fatalf("%+v", r)
	}
	e.rule(asks.Pay, asks.AskMe)
	run := e.ranShop("pay", "")
	if run.Status != runs.StatusWaiting {
		t.Fatalf("%+v", run)
	}
	o, r := e.overview(e.owner)
	if r.State != apps.StateAsk || len(r.Asks) != 1 || r.Asks[0].Item == "" || o.Asks != 1 {
		t.Fatalf("%+v", r)
	}
	_, weak, _ := e.a.Auth.CreateAPIToken(t.Context(), "Panel", []string{"devices.read"})
	if _, r := e.overview(weak); len(r.Asks) != 0 || r.State == apps.StateAsk {
		t.Fatalf("a token without inbox.read sees what waits in Inbox: %+v", r)
	}
	e.allow(run.ID)
	if r := e.ended(run.ID); r.Status != runs.StatusDone {
		t.Fatalf("%+v", r)
	}
	var page apps.AppHistoryPage
	_, body := e.send(e.owner, http.MethodGet, "/api/v1/apps/workspaces/"+ruledApp+"/history", "")
	if err := json.Unmarshal([]byte(body), &page); err != nil || len(page.Items) == 0 || page.Items[0].Kind != apphistory.KindSkill || page.Items[0].Run == "" {
		t.Fatal(body)
	}
	if strings.Contains(body, "42") && strings.Contains(body, "amount") {
		t.Fatal("the history holds what was paid")
	}
	if _, r := e.overview(e.owner); r.LastUse == nil || r.LastUse.Kind != apphistory.KindSkill {
		t.Fatalf("%+v", r)
	}
}

func TestAHeldAppIsSeenAndWaits(t *testing.T) {
	e := newSignInEnv(t)
	if err := e.a.Workspaces.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	w, err := e.a.Works.Begin(work.KindMCP, "token:x", "Desk client", 0)
	if err != nil {
		t.Fatal(err)
	}
	ctx := work.With(t.Context(), w)
	dev, _ := e.a.Agents.Devices.(agentDevices)
	if err := dev.lease(ctx, 0, "tap", []string{ruledApp}, nil); err != nil {
		t.Fatal(err)
	}
	if _, r := e.overview(e.owner); r.State != apps.StateAgent || r.Use.Label != "Desk client" || r.Use.Kind != apphistory.KindClient || r.Use.Work != w.ID {
		t.Fatalf("%+v %+v", r, r.Use)
	}
	if by := e.a.Workspaces.Busy(t.Context(), ruledApp); by != "agent" {
		t.Fatal(by)
	}
	e.a.Works.End(w)
	e.a.Slots.OwnerActivity()
	if _, r := e.overview(e.owner); r.State != apps.StateYou || e.a.Workspaces.Busy(t.Context(), ruledApp) != "owner" {
		t.Fatalf("%+v", r)
	}
	dev.updating = func(string) bool { return true }
	if err := dev.lease(ctx, 0, "tap", []string{ruledApp}, nil); !errors.Is(err, agenttools.ErrUnavailable) {
		t.Fatal("an agent entered an app that is being updated", err)
	}
}

func TestAnInstallThatBeganDuringTheWaitKeepsAgentsOut(t *testing.T) {
	e := newSignInEnv(t)
	w, err := e.a.Works.Begin(work.KindMCP, "token:x", "Desk client", 0)
	if err != nil {
		t.Fatal(err)
	}
	dev, _ := e.a.Agents.Devices.(agentDevices)
	asked := 0
	dev.updating = func(string) bool { asked++; return asked > 1 }
	if err := dev.lease(work.With(t.Context(), w), 0, "tap", []string{ruledApp}, nil); !errors.Is(err, agenttools.ErrUnavailable) {
		t.Fatal("an agent went on in an app that began to update while it waited for its turn", err)
	}
}

func TestAnAppTurnedOffIsShownAtOnce(t *testing.T) {
	e := newSignInEnv(t)
	e.dev.Update(func(s *deviceapitest.State) {
		for i := range s.Packages {
			s.Packages[i].Enabled = true
		}
	})
	if err := e.a.Workspaces.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	if code, body := e.send(e.owner, http.MethodPut, "/api/v1/device/apps/"+ruledApp+"/enabled", `{"enabled":false}`); code != http.StatusOK && code != http.StatusNoContent {
		t.Fatal(code, body)
	}
	if _, r := e.overview(e.owner); r.State != apps.StateOff {
		t.Fatalf("%+v", r)
	}
}

func TestAStepThatWaitsKeepsTheAppItWasIn(t *testing.T) {
	e := newSignInEnv(t)
	if err := e.a.Workspaces.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	w, err := e.a.Works.Begin(work.KindChat, "agent:builtin", "chat", 0)
	if err != nil {
		t.Fatal(err)
	}
	ctx := work.With(t.Context(), w)
	dev, _ := e.a.Agents.Devices.(agentDevices)
	if err := dev.lease(ctx, 0, "tap", []string{ruledApp}, nil); err != nil {
		t.Fatal(err)
	}
	e.set("approvals.auto", "false")
	x := agentApprovals{in: e.a.Surfaces.Inbox, asks: e.a.Surfaces.Asks, works: e.a.Works, held: e.a.heldApp}
	if v, err := x.Later(ctx, agent.Approval{Sender: "Agent", Title: "Agent wants to pay", Chat: "chat_9", Tool: "sms_send"}); err != nil || v != agent.StepWaits {
		t.Fatal(v, err)
	}
	if _, r := e.overview(e.owner); r.State != apps.StateAsk || len(r.Asks) != 1 || r.Use != nil {
		t.Fatalf("%+v", r)
	}
}

func TestTheOwnerCanKeepAgentsOutBeforeAnInstall(t *testing.T) {
	e := newSignInEnv(t)
	if code, body := e.send(e.owner, http.MethodPut, "/api/v1/apps/workspaces/com.example.later/rules", `{"act":"open","level":"never"}`); code != http.StatusOK {
		t.Fatal(code, body)
	}
	if ok, err := e.a.Apps.AgentsAllowed(t.Context(), "com.example.later"); err != nil || ok {
		t.Fatal(ok, err)
	}
}

func TestOnlyTheOwnerChangesAnAppsRules(t *testing.T) {
	e := newSignInEnv(t)
	path := "/api/v1/apps/workspaces/" + ruledApp
	_, all, _ := e.a.Auth.CreateAPIToken(t.Context(), "Dev", []string{"*"})
	for _, body := range []string{`{"act":"pay","level":"allow"}`, `{"act":"open","level":""}`} {
		if code, _ := e.send(all, http.MethodPut, path+"/rules", body); code != http.StatusForbidden {
			t.Fatal(code)
		}
	}
	if code, _ := e.send(all, http.MethodGet, path+"/history", ""); code != http.StatusForbidden {
		t.Fatal(code)
	}
	if code, _ := e.send(all, http.MethodPut, "/api/v1/settings/apps.updates", `{"value":"auto"}`); code != http.StatusForbidden {
		t.Fatal("a token changed the mode of updates", code)
	}
	if code, body := e.send(e.owner, http.MethodPut, "/api/v1/settings/apps.updates", `{"value":"auto"}`); code != http.StatusNoContent || e.a.Settings.Get(t.Context(), "apps.updates") != autoUpdates {
		t.Fatal(code, body)
	}
	code, body := e.send(e.owner, http.MethodPut, path+"/rules", `{"act":"pay","level":"never"}`)
	if code != http.StatusOK || !strings.Contains(body, `"gaps":["taps"]`) {
		t.Fatal(code, body)
	}
	if l, err := e.a.Apps.Level(t.Context(), ruledApp, asks.Pay); err != nil || l != asks.Never {
		t.Fatal(l, err)
	}
	if code, _ := e.send(e.owner, http.MethodPut, path+"/rules", `{"act":"tap","level":"never"}`); code != http.StatusUnprocessableEntity {
		t.Fatal(code)
	}
	if code, _ := e.send(e.owner, http.MethodGet, "/api/v1/apps/workspaces/..%2Fetc/rules", ""); code != http.StatusUnprocessableEntity {
		t.Fatal(code)
	}
}

var appsOperations = [][2]string{
	{http.MethodGet, "/api/v1/apps/workspaces"},
	{http.MethodGet, "/api/v1/apps/events"},
	{http.MethodGet, "/api/v1/apps/workspaces/com.example.shop"},
	{http.MethodGet, "/api/v1/apps/workspaces/com.example.shop/history"},
	{http.MethodGet, "/api/v1/apps/workspaces/com.example.shop/rules"},
	{http.MethodPut, "/api/v1/apps/workspaces/com.example.shop/rules"},
	{http.MethodGet, "/api/v1/apps/updates/list"},
	{http.MethodPost, "/api/v1/apps/updates/install"},
	{http.MethodPost, "/api/v1/apps/updates/com.example.shop/install"},
	{http.MethodGet, "/api/v1/apps/jobs"},
	{http.MethodDelete, "/api/v1/apps/jobs/job_a"},
	{http.MethodPost, "/api/v1/apps/files"},
	{http.MethodGet, "/api/v1/apps/files/file_a"},
	{http.MethodDelete, "/api/v1/apps/files/file_a"},
	{http.MethodPost, "/api/v1/apps/files/file_a/install"},
	{http.MethodGet, "/api/v1/apps/store"},
	{http.MethodGet, "/api/v1/apps/store/fdroid/search"},
	{http.MethodGet, "/api/v1/apps/store/fdroid/app?id=com.example.shop"},
	{http.MethodGet, "/api/v1/apps/store/fdroid/reviews?id=com.example.shop"},
	{http.MethodPost, "/api/v1/apps/store/fdroid/install"},
	{http.MethodGet, "/api/v1/apps/pictures/x"},
}

func TestWeakTokensStayOutOfTheAppsSection(t *testing.T) {
	e := newSignInEnv(t)
	_, lite := e.lite("Phone app", "*")
	_, other, _ := e.a.Auth.CreateAPIToken(t.Context(), "Mail", []string{"inbox.read", "wallet.read"})
	_, reader, _ := e.a.Auth.CreateAPIToken(t.Context(), "Reader", []string{"devices.read"})
	for _, o := range appsOperations {
		if code, body := e.send(lite, o[0], o[1], ""); code != http.StatusForbidden {
			t.Errorf("a lite token got %d from %s %s: %s", code, o[0], o[1], body)
		}
		if code, _ := e.send(other, o[0], o[1], ""); code != http.StatusForbidden {
			t.Errorf("a token of another scope got %d from %s %s", code, o[0], o[1])
		}
		if o[0] == http.MethodGet {
			continue
		}
		if code, _ := e.send(reader, o[0], o[1], ""); code != http.StatusForbidden {
			t.Errorf("a token that reads got %d from %s %s", code, o[0], o[1])
		}
	}
}

func TestAnUploadedFileGoesThroughTheServer(t *testing.T) {
	e := newSignInEnv(t)
	code, body := e.send(e.owner, http.MethodPost, "/api/v1/apps/files?name=a.apk&package=com.example.other", "any bytes")
	if code != http.StatusOK || !strings.Contains(body, `"verdict":"other-app"`) {
		t.Fatal(code, body)
	}
	code, body = e.send(e.owner, http.MethodPost, "/api/v1/apps/files?name=a.apk", "any bytes")
	var f struct{ ID, Package string }
	if err := json.Unmarshal([]byte(body), &f); err != nil || code != http.StatusOK {
		t.Fatal(code, body)
	}
	if code, body = e.send(e.owner, http.MethodPost, "/api/v1/apps/files/"+f.ID+"/install", `{"permissions":{"camera":"deny"}}`); code != http.StatusOK {
		t.Fatal(code, body)
	}
	defer func() {
		if t.Failed() {
			t.Log(e.send(e.owner, http.MethodGet, "/api/v1/apps/jobs", ""))
		}
	}()
	e.until("the app is installed and listed", func() bool {
		code, body := e.send(e.owner, http.MethodGet, "/api/v1/apps/workspaces/"+f.Package, "")
		return code == http.StatusOK && strings.Contains(body, `"kind":"file"`)
	})
}

func TestQuietHours(t *testing.T) {
	for h, want := range map[int]bool{0: false, 1: true, 5: true, 6: false, 13: false} {
		if quietHour(time.Date(2030, 1, 2, h, 30, 0, 0, time.UTC)) != want {
			t.Fatal(h)
		}
	}
}

func TestCopiesAreRemembered(t *testing.T) {
	e := newSignInEnv(t)
	if err := e.a.Workspaces.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	e.a.copiedApp(t.Context(), ruledApp, 10)
	code, body := e.send(e.owner, http.MethodGet, "/api/v1/apps/workspaces/"+deviceapi.FormatAppTarget(ruledApp, 10), "")
	if code != http.StatusOK || !strings.Contains(body, `"copies":["com.example.shop","com.example.shop@10"]`) || !strings.Contains(body, `"label":"Shop"`) {
		t.Fatal(code, body)
	}
	e.a.Workspaces.Removed(t.Context(), ruledApp)
	if code, _ := e.send(e.owner, http.MethodGet, "/api/v1/apps/workspaces/"+ruledApp, ""); code != http.StatusNotFound {
		t.Fatal(code)
	}
}
