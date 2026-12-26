package netapply_test

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/netapply"
	"github.com/popcan-app/popcan/internal/netplan"
	"github.com/popcan-app/popcan/internal/network"
	"github.com/popcan-app/popcan/internal/routing"
)

const downloads = "com.android.providers.downloads"

var (
	heldFeatures  = append(slices.Clone(storedFeatures), "netHeld")
	byAppFeatures = append(slices.Clone(heldFeatures), "downloadsByApp")
	mediaApp      = deviceapi.NetUID{UID: 10023, Packages: []string{downloads, "com.android.providers.media"}, SharedUserID: "android.media"}
	mediaCopy     = deviceapi.NetUID{UID: 1010023, Packages: mediaApp.Packages, SharedUserID: "android.media"}
)

func (e *env) phone(t *testing.T) deviceapi.NetState {
	t.Helper()
	st, err := e.fleet.dev.cl.NetState(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func (e *env) status(t *testing.T) netapply.Status {
	t.Helper()
	st, err := e.a.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func TestNothingOfARemovedProfileStaysOnThePhone(t *testing.T) {
	for name, mitm := range map[string]bool{"decrypted": true, "plain": false} {
		for _, routed := range []bool{false, true} {
			t.Run(name, func(t *testing.T) {
				e := newEnv(t, heldFeatures, []deviceapi.NetUID{tvApp, notesApp, mediaApp, mediaCopy, tvCopy}, kernel)
				if routed {
					e.choose(t, "com.example.tv", routing.ExitBlock)
				}
				e.apply(t)
				e.srv().Update(func(st *deviceapitest.State) {
					for _, key := range []string{"10:shared:android.media", "10:com.example.tv"} {
						c := st.NetChoices[key]
						c.Mitm = &mitm
						st.NetChoices[key] = c
					}
				})
				from := len(e.net().Steps())
				e.net().Remove(mediaCopy.UID)
				e.net().Remove(tvCopy.UID)
				uidsEvent(t, e, nil, mediaCopy.UID, tvCopy.UID)
				e.apply(t)
				if _, ok := stored(e, "10:shared:android.media"); ok {
					t.Fatal("a choice of the removed profile stays")
				}
				if routed {
					neverDirect(t, e.net(), from, tvApp.UID)
					e.choose(t, "com.example.tv", network.ExitDefault)
					e.apply(t)
				} else if slices.ContainsFunc(e.net().Steps()[from:], func(s deviceapitest.NetStep) bool { return s.Routes[notesApp.UID] != deviceapitest.RouteDirect }) {
					t.Fatal("a direct app was put on the route for it")
				}
				st := e.phone(t)
				if st.NewApps != deviceapi.NewAppsDefault || len(st.Held) != 0 || st.Default.Route != deviceapitest.RouteDirect {
					t.Fatalf("not everything is direct: %+v", st)
				}
				if s := e.status(t); s.Downloads != nil {
					t.Fatal(s.Downloads)
				}
			})
		}
	}
}

func TestAppliedIsSaidOnlyOfTheSavedPlan(t *testing.T) {
	e := newEnv(t, storedFeatures, []deviceapi.NetUID{tvApp, notesApp}, kernel)
	ahead := func(when string) {
		t.Helper()
		if st := e.status(t); st.Applied >= st.Generation {
			t.Fatal(when, st)
		}
	}
	done := func(when string) {
		t.Helper()
		if st := e.status(t); st.Applied != st.Generation || st.Error != "" {
			t.Fatal(when, st)
		}
	}
	ahead("before the first plan")
	e.apply(t)
	done("the first plan")
	e.choose(t, "com.example.tv", routing.ExitBlock)
	ahead("a change the phone has not heard of")
	e.sc.onPut = func() { ahead("while the change goes out") }
	e.apply(t)
	e.sc.onPut = nil
	done("the change")
	e.choose(t, "com.example.tv", routing.ExitBlock)
	e.apply(t)
	done("the same again")
	e.a.Connected()
	ahead("a phone that came back")
	e.apply(t)
	done("the phone that came back")
	e.a = netapply.New(e.o)
	ahead("a server that came back")
}

func TestAChangeWhileAPlanGoesOutIsNotApplied(t *testing.T) {
	e := newEnv(t, storedFeatures, []deviceapi.NetUID{tvApp, notesApp}, kernel)
	e.sc.onPut = func() {
		e.sc.onPut = nil
		e.choose(t, "com.example.notes", routing.ExitBlock)
	}
	e.apply(t)
	if st := e.status(t); st.Applied >= st.Generation {
		t.Fatal(st)
	}
	e.apply(t)
	if st := e.status(t); st.Applied != st.Generation {
		t.Fatal(st)
	}
}

func answering(e *env, change func(map[string]any)) {
	h := e.srv().Handler("net.state")
	e.srv().Handle("net.state", func(c *deviceapitest.Call) (any, error) {
		v, err := h(c)
		if err != nil {
			return v, err
		}
		b, _ := json.Marshal(v)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		change(m)
		return m, nil
	})
}

func TestAPlanThePhoneDoesNotFollowIsNotApplied(t *testing.T) {
	for want, change := range map[string]func(map[string]any){
		"net.state:rules": func(m map[string]any) { m["helper"] = map[string]any{"connected": true, "applied": false} },
		"net.state:apps": func(m map[string]any) {
			for _, a := range m["apps"].([]any) {
				a.(map[string]any)["route"] = "direct"
			}
		},
		"net.state:default": func(m map[string]any) { m["default"] = map[string]any{"route": netplan.RouteID, "mitm": false} },
	} {
		t.Run(want, func(t *testing.T) {
			e := newEnv(t, storedFeatures, []deviceapi.NetUID{tvApp, notesApp}, kernel)
			e.choose(t, "com.example.tv", routing.ExitBlock)
			answering(e, change)
			if err := e.a.Apply(context.Background()); netapply.ErrorCode(err) != want {
				t.Fatal(err)
			}
			if st := e.status(t); st.Applied >= st.Generation || st.Error != want {
				t.Fatal(st)
			}
		})
	}
	t.Run("net.state:newApps", func(t *testing.T) {
		e := newEnv(t, storedFeatures, []deviceapi.NetUID{tvApp, notesApp}, kernel)
		answering(e, func(m map[string]any) { m["newApps"] = deviceapi.NewAppsReject })
		if err := e.a.Apply(context.Background()); netapply.ErrorCode(err) != "net.state:newApps" {
			t.Fatal(err)
		}
	})
}

func TestStatusSaysThatDownloadsWaitAndWhy(t *testing.T) {
	e := newEnv(t, heldFeatures, []deviceapi.NetUID{tvApp, notesApp, chatApp, mediaApp}, kernel)
	is := func(state, why string, apps ...string) {
		t.Helper()
		e.apply(t)
		d := e.status(t).Downloads
		if d == nil || d.State != state || d.Why != why || !slices.Equal(d.Apps, apps) {
			t.Fatalf("%+v, want %s %s %v", d, state, why, apps)
		}
	}
	e.apply(t)
	if d := e.status(t).Downloads; d != nil {
		t.Fatal(d)
	}
	home, work := e.exit(t), e.exitOf(t, "Work", "BAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8=")
	e.choose(t, "com.example.tv", home)
	is(netplan.DownloadsWaiting, netplan.WhyApps, "com.example.tv")
	e.choose(t, "com.example.tv", network.ExitDefault)
	e.choose(t, "com.example.later", routing.ExitBlock)
	is(netplan.DownloadsWaiting, netplan.WhyMissing, "com.example.later")
	e.choose(t, "com.example.later", network.ExitDefault)
	e.choose(t, downloads, home)
	e.choose(t, "com.example.tv", home)
	e.apply(t)
	if d := e.status(t).Downloads; d != nil {
		t.Fatal("they go through the VPN", d)
	}
	e.choose(t, "com.example.notes", routing.ExitBlock)
	is(netplan.DownloadsRefused, netplan.WhyBlocked, "com.example.notes")
	e.choose(t, "com.example.notes", work)
	is(netplan.DownloadsRefused, netplan.WhyMixed, downloads, "com.example.notes", "com.example.tv")
}

func TestStatusFollowsWhatThePhoneTellsOfDownloads(t *testing.T) {
	e := newEnv(t, heldFeatures, []deviceapi.NetUID{tvApp, mediaApp}, kernel)
	e.apply(t)
	e.a.Available(json.RawMessage(`{"available":{"redirect":true,"dns":true},"held":[{"package":"` + downloads + `","uid":10023,"user":0}]}`))
	if d := e.status(t).Downloads; d == nil || d.Why != netplan.WhyUnknown {
		t.Fatal(d)
	}
	e.a.Available(json.RawMessage(`{"available":{"redirect":true,"dns":true},"held":[{"package":"com.android.systemui","uid":10050,"user":0}]}`))
	if d := e.status(t).Downloads; d != nil {
		t.Fatal(d)
	}
}

func TestDownloadsOfAPhoneThatSendsThemAsTheAppFollowTheApp(t *testing.T) {
	e := newEnv(t, byAppFeatures, []deviceapi.NetUID{tvApp, notesApp, mediaApp, tvCopy}, kernel)
	home := e.exit(t)
	e.choose(t, "com.example.tv", routing.ExitBlock)
	e.choose(t, "com.example.tv@10", home)
	e.choose(t, downloads, home)
	e.apply(t)
	st := e.phone(t)
	if slices.ContainsFunc(st.Held, func(h deviceapi.NetHeld) bool { return h.Package == downloads }) {
		t.Fatal(st.Held)
	}
	if s := e.status(t); s.Downloads != nil || s.Applied != s.Generation || s.Error != "" {
		t.Fatalf("%+v", s)
	}
	for uid, want := range map[int]string{tvApp.UID: routing.ExitBlock, tvCopy.UID: home, notesApp.UID: routing.ExitDirect, notesApp.UID + 10000: routing.ExitDirect} {
		if d, err := e.a.Test(context.Background(), netplan.Conn{UID: uid, Host: "files.example"}); err != nil || d.Exit != want {
			t.Errorf("a download of %d: %+v %v, want %s", uid, d, err, want)
		}
	}
	routes := e.net().Routes()
	if routes[tvApp.UID] != netplan.RouteID || routes[tvCopy.UID] != netplan.RouteID || routes[notesApp.UID] != deviceapitest.RouteDirect {
		t.Fatal(routes)
	}
}
