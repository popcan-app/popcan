package netapply_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/netplan"
	"github.com/popcan-app/popcan/internal/routing"
	"github.com/popcan-app/popcan/internal/traffic"
)

var tvCopy = deviceapi.NetUID{UID: 1010100, Packages: []string{"com.example.tv"}}

func TestACopyInAProfileTakesThePlan(t *testing.T) {
	for _, features := range [][]string{allFeatures, storedFeatures} {
		t.Run(strconv.Itoa(len(features)), func(t *testing.T) {
			e := newEnv(t, features, []deviceapi.NetUID{tvApp, notesApp, chatApp}, kernel)
			exit := e.exit(t)
			e.choose(t, "com.example.tv", exit)
			e.apply(t)
			e.net().Install(tvCopy)
			uidsEvent(t, e, []deviceapi.NetUID{tvCopy})
			e.apply(t)
			from := len(e.net().Steps())
			e.choose(t, "com.example.notes", exit)
			e.apply(t)
			if r := e.net().Routes(); r[tvCopy.UID] != netplan.RouteID || r[notesApp.UID] != netplan.RouteID || r[chatApp.UID] != deviceapitest.RouteDirect {
				t.Fatal(r)
			}
			neverDirect(t, e.net(), from-1, tvApp.UID, tvCopy.UID)
			st, err := e.a.Status(context.Background())
			if err != nil || st.Error != "" || st.Applied != st.Generation {
				t.Fatal(st, err)
			}
			e.choose(t, "com.example.tv@10", routing.ExitDirect)
			e.apply(t)
			if r := e.net().Routes(); r[tvCopy.UID] != deviceapitest.RouteDirect || r[tvApp.UID] != netplan.RouteID {
				t.Fatal("the copy's own choice", r)
			}
		})
	}
}

func TestACopyIsOnTheRouteFromItsFirstPacket(t *testing.T) {
	copied := deviceapi.NetUID{UID: 1010102, Packages: []string{"com.example.notes"}}
	e := newEnv(t, storedFeatures, []deviceapi.NetUID{tvApp, notesApp, chatApp, copied}, kernel)
	exit := e.exit(t)
	e.choose(t, "com.example.tv", exit)
	e.choose(t, "com.example.chat", exit)
	e.choose(t, "com.example.chat@10", routing.ExitDirect)
	e.apply(t)
	from := len(e.net().Steps())
	e.net().Install(tvCopy)
	neverDirect(t, e.net(), from, tvCopy.UID)
	if _, ok := stored(e, "10:com.example.chat"); ok {
		t.Fatal("a copy the owner lets out directly is held")
	}
	uidsEvent(t, e, []deviceapi.NetUID{tvCopy})
	e.apply(t)
	neverDirect(t, e.net(), from, tvCopy.UID)
	e.net().Remove(tvCopy.UID)
	uidsEvent(t, e, nil, tvCopy.UID)
	e.choose(t, "com.example.tv", routing.ExitDirect)
	e.apply(t)
	if _, ok := stored(e, "10:com.example.tv"); ok || e.net().Default() != deviceapitest.RouteDirect {
		t.Fatal("the choice of a copy that is gone stays")
	}
}

func TestAWindowOpensForTheCopyItNames(t *testing.T) {
	e := newEnv(t, allFeatures, []deviceapi.NetUID{notesApp, tvCopy}, kernel)
	ctx := context.Background()
	if err := e.n.SetPolicy(ctx, traffic.AppPolicy{Package: "com.example.tv@10", Mode: traffic.Task, Consent: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.n.OpenWindow(ctx, "com.example.tv@10", "lease1", 10*time.Minute); err != nil {
		t.Fatal(err)
	}
	e.apply(t)
	if w := e.srv().State().MitmWindows; w["com.example.tv@10"] == 0 || len(w) != 1 {
		t.Fatal(w)
	}
}

func refuseApp(e *env, uid int, code string) {
	real := e.srv().Handler("net.apps.set")
	e.srv().Handle("net.apps.set", func(c *deviceapitest.Call) (any, error) {
		var p struct {
			Apps []struct {
				UID int `json:"uid"`
			} `json:"apps"`
		}
		if json.Unmarshal(c.Params, &p) != nil {
			return nil, &deviceapi.Error{Code: "bad_params"}
		}
		for _, a := range p.Apps {
			if a.UID == uid {
				return nil, &deviceapi.Error{Code: code}
			}
		}
		return real(c)
	})
}

func TestOneRefusedAppDoesNotKeepThePlanFromTheOthers(t *testing.T) {
	for _, features := range [][]string{allFeatures, storedFeatures} {
		for _, code := range []string{"bad_params", "not_found"} {
			for _, before := range []bool{false, true} {
				t.Run(fmt.Sprint(len(features), code, before), func(t *testing.T) {
					many := []deviceapi.NetUID{tvApp, notesApp, chatApp}
					for i := range 40 {
						many = append(many, deviceapi.NetUID{UID: 10300 + i, Packages: []string{fmt.Sprintf("com.example.more%d", i)}})
					}
					e := newEnv(t, features, many, kernel)
					exit := e.exit(t)
					if before {
						e.apply(t)
					}
					refuseApp(e, tvApp.UID, code)
					from := len(e.net().Steps())
					e.choose(t, "com.example.tv", exit)
					e.choose(t, "com.example.notes", exit)
					if err := e.a.Apply(context.Background()); err == nil {
						t.Fatal("a refused app passes for an applied plan")
					}
					staysProtected(t, e.net(), from, "com.example.tv", "com.example.notes")
					r := e.net().Routes()
					if r[tvApp.UID] != netplan.RouteID || r[notesApp.UID] != netplan.RouteID || r[chatApp.UID] != deviceapitest.RouteDirect || r[10339] != deviceapitest.RouteDirect {
						t.Fatal(r)
					}
					if e.srv().State().Net.DNS == nil {
						t.Fatal("the steps after the apps were left out")
					}
					st, err := e.a.Status(context.Background())
					if err != nil || st.Error != "net.apps.set:partial" || !slices.Equal(st.Held, []string{"com.example.tv"}) {
						t.Fatal(st, err)
					}
				})
			}
		}
	}
}

func TestAnAppTheOwnerLetsOutStaysOutWhenAnotherIsRefused(t *testing.T) {
	e := newEnv(t, storedFeatures, []deviceapi.NetUID{tvApp, notesApp, chatApp}, kernel)
	refuseApp(e, notesApp.UID, "bad_params")
	e.choose(t, "com.example.tv", e.exit(t))
	if err := e.a.Apply(context.Background()); err == nil {
		t.Fatal("no error")
	}
	if r := e.net().Routes(); e.net().Default() != deviceapitest.RouteDirect || r[tvApp.UID] != netplan.RouteID || r[notesApp.UID] != deviceapitest.RouteDirect {
		t.Fatal(r)
	}
}

func TestAnAppThatCameBackUnderAnotherUIDIsNotLeftDirect(t *testing.T) {
	e := newEnv(t, storedFeatures, []deviceapi.NetUID{tvApp, notesApp}, kernel)
	e.apply(t)
	e.net().Remove(tvApp.UID)
	e.net().Install(deviceapi.NetUID{UID: 10200, Packages: tvApp.Packages})
	e.choose(t, "com.example.tv", e.exit(t))
	if err := e.a.Apply(context.Background()); err == nil {
		t.Fatal("no error")
	}
	if r := e.net().Routes(); r[10200] != netplan.RouteID || r[notesApp.UID] != deviceapitest.RouteDirect {
		t.Fatal(r)
	}
	e.apply(t)
	if r := e.net().Routes(); r[10200] != netplan.RouteID || e.net().Default() != deviceapitest.RouteDirect {
		t.Fatal(r, e.net().Default())
	}
	if st, err := e.a.Status(context.Background()); err != nil || st.Error != "" || len(st.Held) != 0 {
		t.Fatal(st, err)
	}
}

func TestASharedAppThatCameBackUnderAnotherUIDIsNotLeftDirect(t *testing.T) {
	for _, base := range []int{0, 1000000} {
		old := deviceapi.NetUID{UID: base + 10150, Packages: []string{"com.example.one", "com.example.two"}, SharedUserID: "com.example.shared"}
		back := old
		back.UID = base + 10210
		e := newEnv(t, storedFeatures, []deviceapi.NetUID{notesApp, old}, kernel)
		e.apply(t)
		e.net().Remove(old.UID)
		e.net().Install(back)
		e.choose(t, deviceapi.FormatAppTarget("com.example.one", base/100000), e.exit(t))
		if err := e.a.Apply(context.Background()); err == nil {
			t.Fatal("no error")
		}
		if r := e.net().Routes(); r[back.UID] != netplan.RouteID || r[notesApp.UID] != deviceapitest.RouteDirect {
			t.Fatal(r)
		}
	}
}
