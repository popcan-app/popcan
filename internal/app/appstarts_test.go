package app

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/apphistory"
	"github.com/popcan-app/popcan/internal/apps"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/slots"
	"github.com/popcan-app/popcan/internal/work"
)

const notesApp = "com.example.notes"

func TestAStartTellsTheAgentHowItWent(t *testing.T) {
	t.Parallel()
	old, _ := fleetDevice(t)
	m, phone := fleetDevice(t, deviceapi.FeatureAppEnded)
	ad := agentDevices{m: m, starts: &appStarts{}}
	quick := func(what string, err error, from time.Time) {
		if took := time.Since(from); took > startWait/2 {
			t.Errorf("%s took %v: %v", what, took, err)
		}
	}
	from := time.Now()
	err := agentDevices{m: old, starts: &appStarts{}}.LaunchApp(t.Context(), 0, notesApp, 0)
	if quick("a phone that does not tell", err, from); err != nil {
		t.Fatal(err)
	}
	from = time.Now()
	err = ad.LaunchApp(t.Context(), 0, notesApp, 0)
	if quick("a start that went well", err, from); err != nil {
		t.Fatal(err)
	}
	phone.Update(func(s *deviceapitest.State) {
		s.Ends = map[string]deviceapi.AppEnded{notesApp: {Kind: deviceapi.ClosedCrash, Error: "com.example.notes.No", Own: true, Cleared: true}}
	})
	for what, start := range map[string]func() error{
		"launch":  func() error { return ad.LaunchApp(t.Context(), 0, notesApp, 0) },
		"restart": func() error { return ad.RestartApp(t.Context(), 0, notesApp, 0) },
		"open": func() error {
			return ad.Open(t.Context(), 0, agenttools.Open{Package: notesApp})
		},
	} {
		from = time.Now()
		err = start()
		quick(what, err, from)
		if !errors.Is(err, agenttools.ErrAppClosed) || !errors.Is(err, agenttools.ErrRejected) || skills.ClassOf(err) != "" {
			t.Fatalf("%s of an app that ends at once: %v", what, err)
		}
		for _, words := range []string{notesApp + " closed itself", "crash, com.example.notes.No", "took its empty window away", "Tell the owner"} {
			if !strings.Contains(err.Error(), words) {
				t.Errorf("%s: %q lacks %q", what, err, words)
			}
		}
	}
}

func TestALaterEndIsToldOnce(t *testing.T) {
	t.Parallel()
	m, _ := fleetDevice(t, deviceapi.FeatureAppEnded)
	ws := work.New(work.Options{Slots: slots.NewManager(nil, time.Now)})
	ad := agentDevices{m: m, works: ws, starts: &appStarts{}}
	w, err := ws.Begin(work.KindRun, "owner:", "run", 0)
	if err != nil {
		t.Fatal(err)
	}
	other, err := ws.Begin(work.KindChat, "agent:x", "chat", 0)
	if err != nil {
		t.Fatal(err)
	}
	ctx := work.With(t.Context(), w)
	if err := ad.LaunchApp(ctx, 0, notesApp, 0); err != nil {
		t.Fatal(err)
	}
	end := deviceapi.AppEnded{Package: notesApp, User: 10, Kind: deviceapi.ClosedMemory}
	ad.starts.closed(end)
	if _, err := ad.Screenshot(ctx, 0); err != nil {
		t.Fatalf("the end of its copy: %v", err)
	}
	end.User = 0
	ad.starts.closed(end)
	if err := ad.starts.ended(work.With(t.Context(), other)); err != nil {
		t.Fatalf("another work: %v", err)
	}
	if _, err := ad.Screenshot(ctx, 0); !errors.Is(err, agenttools.ErrAppClosed) || !strings.Contains(err.Error(), "was closed (memory)") {
		t.Fatalf("the next step: %v", err)
	}
	if _, err := ad.Screenshot(ctx, 0); err != nil {
		t.Fatalf("told twice: %v", err)
	}
}

func TestAStartNobodyTellsOfEnds(t *testing.T) {
	t.Parallel()
	m, phone := fleetDevice(t, deviceapi.FeatureAppEnded)
	phone.Update(func(s *deviceapitest.State) { s.Ends = map[string]deviceapi.AppEnded{notesApp: {}} })
	from := time.Now()
	if err := (agentDevices{m: m}).LaunchApp(t.Context(), 0, notesApp, 0); err != nil || time.Since(from) < startWait {
		t.Fatalf("%v after %v", err, time.Since(from))
	}
}

func TestAnAppThatEndedIsShownUntilItStarts(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	version := func(code int64) {
		t.Helper()
		e.dev.Update(func(s *deviceapitest.State) {
			for i := range s.Packages {
				s.Packages[i].VersionCode = code
			}
		})
		if err := e.a.Workspaces.Refresh(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	version(1)
	closed := func() *apps.AppClosed {
		_, r := e.overview(e.owner)
		return r.Closed
	}
	end := map[string]any{"package": ruledApp, "display": 0, "kind": "crash", "error": "com.shop.No", "own": true}
	b := &bridge{a: e.a, now: time.Now}
	said := func(name string, data any) { b.event(t.Context(), deviceapi.Event{Name: name, Data: mustJSON(data)}) }
	ends := func() {
		t.Helper()
		if said(deviceapi.EventAppEnded, end); closed() == nil {
			t.Fatal("the end is not shown")
		}
	}
	ends()
	if c := closed(); c.Kind != "crash" || c.Error != "com.shop.No" || !c.Own || c.At == 0 {
		t.Fatalf("%+v", c)
	}
	var page apps.AppHistoryPage
	if _, body := e.send(e.owner, http.MethodGet, "/api/v1/apps/workspaces/"+ruledApp+"/history", ""); json.Unmarshal([]byte(body), &page) != nil || len(page.Items) == 0 ||
		page.Items[0].Action != apphistory.Closed || page.Items[0].Kind != apphistory.KindPopcan || page.Items[0].Code != "crash" {
		t.Fatal(body)
	}
	if said(deviceapi.EventAppStarted, map[string]any{"package": ruledApp, "display": 0}); closed() != nil {
		t.Fatal("a start that went well did not end it")
	}

	ends()
	_, weak, _ := e.a.Auth.CreateAPIToken(t.Context(), "Panel", []string{"devices.read"})
	if code, _ := e.send(weak, http.MethodDelete, "/api/v1/apps/workspaces/"+ruledApp+"/closed", ""); code != http.StatusForbidden || closed() == nil {
		t.Fatalf("a token that only reads: %d", code)
	}
	if code, body := e.send(e.owner, http.MethodDelete, "/api/v1/apps/workspaces/"+ruledApp+"/closed", ""); code != http.StatusNoContent || closed() != nil {
		t.Fatal(code, body)
	}

	ends()
	version(2)
	if closed() != nil {
		t.Fatal("another version did not end it")
	}

	ends()
	if said(deviceapi.EventDeviceReady, map[string]any{}); closed() != nil {
		t.Fatal("a phone that started anew did not end it")
	}
}
