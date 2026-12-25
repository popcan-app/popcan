package app

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/terminal"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/slots"
	"github.com/popcan-app/popcan/internal/work"
)

func TestACallForACopyReachesTheCopy(t *testing.T) {
	t.Parallel()
	m, srv := fleetDevice(t, deviceapi.FeatureLogs, deviceapi.FeaturePackageUsers)
	const pkg = "com.example.notes"
	srv.Update(func(st *deviceapitest.State) {
		i := slices.IndexFunc(st.Packages, func(p deviceapi.Package) bool { return p.Package == pkg })
		st.Packages[i].Users = []int{0, 10}
		st.NetUIDs = append(st.NetUIDs, deviceapi.NetUID{UID: 1010071, Packages: []string{pkg}})
		st.Logs = []deviceapi.LogEntry{{Time: 1, UID: 10071, Level: "I", Buffer: "main", Message: "main user"}, {Time: 2, UID: 1010071, Level: "I", Buffer: "main", Message: "copy"}}
	})
	sm := slots.NewManager(nil, time.Now)
	ws := work.New(work.Options{Slots: sm})
	ad := agentDevices{m: m, slots: sm, works: ws, wait: 10 * time.Second}
	w, _ := ws.Begin(work.KindChat, "agent:builtin", "chat", 0)
	defer ws.End(w)
	ctx := work.With(context.Background(), w)
	if res, err := terminal.Run(ctx, ad, "pm.list", map[string]string{"filter": "all", "profile": "10"}, false); err != nil || res.Output != "package:"+pkg {
		t.Error("pm.list", res.Output, err)
	}
	if _, err := terminal.Run(ctx, ad, "pm.clear", map[string]string{"package": pkg, "profile": "10"}, true); err != nil {
		t.Fatal(err)
	}
	if c := srv.State().Cleared; c[pkg] != "" || c[pkg+"@10"] != "data" {
		t.Error("cleared", c)
	}
	logs, err := agentLogs{m: m}.Read(ctx, agenttools.LogQuery{Package: pkg, Profile: 10})
	if err != nil || len(logs.Entries) != 1 || logs.Entries[0].Message != "copy" {
		t.Error("logs", logs, err)
	}
	if err := (notifyActions{m: m, start: time.Second}).Open(ctx, "", pkg+"@10"); err != nil {
		t.Fatal(err)
	}
	if ts := srv.State().Tasks; ts[0].Package != pkg || ts[0].User != 10 {
		t.Error("opened", ts[0])
	}
}
