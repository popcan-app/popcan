package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/backup"
	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/engine/restic"
	"github.com/popcan-app/popcan/internal/backup/enginetest"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/helper"
	"github.com/popcan-app/popcan/internal/machines/link"
	"github.com/popcan-app/popcan/internal/machines/machinetest"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/netapply"
	"github.com/popcan-app/popcan/internal/netplan"
	"github.com/popcan-app/popcan/internal/serverapps/carry"
	"github.com/popcan-app/popcan/internal/serverapps/carry/carrytest"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/storetest"
)

// elsewhere is the fake engine with a network of its own around the phone.
type elsewhere struct{ *machinetest.Disk }

func (elsewhere) EgressAddr(context.Context) (netip.Addr, error) {
	return netip.MustParseAddr("172.30.255.254"), nil
}

// cable leads every address to the panel until it is cut.
type cable struct {
	to string

	mu   sync.Mutex
	cut  bool
	open []net.Conn
}

func (c *cable) dial(ctx context.Context, network, _ string) (net.Conn, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cut {
		return nil, errors.New("the line is cut")
	}
	n, err := (&net.Dialer{}).DialContext(ctx, network, c.to)
	if err == nil {
		c.open = append(c.open, n)
	}
	return n, err
}

func (c *cable) set(cut bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cut = cut; cut {
		for _, n := range c.open {
			_ = n.Close()
		}
		c.open = nil
	}
}

func TestAPhoneOnAnotherMachineFromTheCodeToTheEnd(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	cfg := config.Config{DataDir: t.TempDir(), Listen: ":0"}
	db := storetest.In(t, cfg.DataDir)
	a, err := Build(ctx, cfg, db, store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	err = errors.Join(a.Settings.Set(ctx, "devices.provider", "fake"), a.Settings.Set(ctx, machines.Setting, "true"), a.Settings.Set(ctx, "server.origin", "http://panel.example.com"))
	a.Close()
	if err != nil {
		t.Fatal(err)
	}
	if a, err = Build(ctx, cfg, db, store.NopLogger(), withNetScan(50*time.Millisecond), func(a *App) {
		a.machines.carry = &carrytest.Opener{From: carry.Size{Now: 1, Disk: 6}, To: carry.Size{Free: 50 << 30}, Bytes: 6}
	}, WithBackupEngine(restic.New(enginetest.Local{Program: enginetest.Program(t, restic.Version), Cache: t.TempDir()}))); err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if err := a.Surfaces.Own.EnsureKey(ctx); err != nil {
		t.Fatal(err)
	}
	owner := apitest.SetUp(t, a.Store)
	panel := httptest.NewServer(a.Handler())
	defer panel.Close()
	line := &cable{to: panel.Listener.Addr().String()}

	ask := func(method, path string, in any) (int, string) {
		t.Helper()
		b, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(method, "http://panel.example.com/api/v1"+path, strings.NewReader(string(b)))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set(api.CSRFHeader, "1")
		r.AddCookie(&http.Cookie{Name: api.SessionCookie, Value: owner})
		w := httptest.NewRecorder()
		a.Handler().ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	do := func(method, path string, in, out any) {
		t.Helper()
		code, body := ask(method, path, in)
		if code >= http.StatusBadRequest {
			t.Fatalf("%s %s: %d %s", method, path, code, body)
		}
		if out != nil {
			if err := json.Unmarshal([]byte(body), out); err != nil {
				t.Fatal(err)
			}
		}
	}
	until := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(90 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
			if ok() {
				return
			}
		}
		t.Fatalf("never: %s", what)
	}

	var code machines.NewCode
	do(http.MethodPost, "/machine-codes", nil, &code)
	there := elsewhere{machinetest.NewDisk(t)}
	client := &http.Client{Transport: &http.Transport{DialContext: line.dial}}
	// Its packets over UDP arrive nowhere, so the panel's address carries the tunnel.
	through := helper.Through(link.HelperOptions{HTTP: client, Bind: machinetest.NewNet(1).Bind(netip.MustParseAddrPort("198.51.100.2:20001"))})
	var end atomic.Pointer[helper.Tunnel]
	open := func(ctx context.Context, l helper.Line) (helper.Tunnel, error) {
		tun, err := through(ctx, l)
		if err == nil {
			end.Store(&tun)
		}
		return tun, err
	}
	around := netip.MustParsePrefix("172.30.0.0/16")
	facts := func(context.Context) wire.Facts {
		return wire.Facts{
			Protocol: wire.Protocol, Version: Version, Arch: runtime.GOARCH, CPUs: 4, Binder: "binder", Memory: 8 << 30, MemoryFree: 4 << 30, Disk: 100 << 30, DiskFree: 50 << 30,
			Networks: wire.Networks{Guard: []netip.Prefix{around}, Home: []netip.Prefix{netip.MustParsePrefix("203.0.113.9/32")}},
		}
	}
	dir, wishes := filepath.Join(t.TempDir(), "machine"), filepath.Join(t.TempDir(), "host")
	word := strings.Fields(code.Command)
	got, err := helper.Join(ctx, helper.Joining{Dir: dir, Wishes: wishes, Open: open, Facts: facts, HTTP: client, Phone: devices.Fill(there)}, word[1], word[2])
	if err != nil {
		t.Fatal(err)
	}
	runs, stop := context.WithCancel(ctx)
	ended := make(chan error, 1)
	go func() {
		ended <- helper.Run(runs, helper.Options{Dir: dir, Wishes: wishes, Phone: struct {
			devices.Full
			devices.VolumeKeeper
			devices.DataFitter
			devices.Trier
			devices.DataCarrier
			devices.CopyMarker
		}{devices.Fill(there), there, there, there, there, there}, Open: open, Facts: facts, Backups: func(dial helper.Dial) engine.Engine { return there.Backups(dial) }})
	}()
	defer func() { stop(); <-ended }()

	at := "/machines/" + got.Machine
	state := func() (d machines.ServerDetail) { do(http.MethodGet, at, nil, &d); return d }
	until("the machine works", func() bool { return state().State == machines.Works })
	var joined machines.Code
	do(http.MethodGet, "/machine-codes/"+code.ID, nil, &joined)
	if joined.State != machines.CodeUsed || joined.Machine == nil || joined.Machine.ID != got.Machine {
		t.Fatalf("%+v", joined)
	}

	do(http.MethodPost, "/device/start", nil, nil)
	var phone fleet.Device
	works := func() bool {
		phone = fleet.Device{}
		do(http.MethodGet, "/device", nil, &phone)
		return phone.State == devices.Running && phone.Connected && phone.Ready && phone.Away == nil
	}
	until("the phone runs here", works)
	var move machines.PhoneMove
	do(http.MethodPost, "/device/move", map[string]string{"machine": got.Machine}, &move)
	until("the phone moves", func() bool {
		var all machines.PhoneMoveState
		do(http.MethodGet, "/device/move", nil, &all)
		move = *all.Job
		return move.Status != "running"
	})
	if move.Status != "done" {
		t.Fatalf("%+v", move)
	}
	until("the phone runs there", works)
	if d, err := there.Get(ctx, fleet.PhoneID); err != nil || d.State != devices.Running {
		t.Fatalf("%+v %v", d, err)
	}
	if d, err := a.fakePhone.Get(ctx, fleet.PhoneID); err != nil || d.State != devices.Stopped {
		t.Fatalf("the phone runs twice: %+v %v", d, err)
	}

	var vpn struct {
		ID string `json:"id"`
	}
	const key = "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="
	do(http.MethodPost, "/network/exits", map[string]string{"name": "Office", "config": "[Interface]\nPrivateKey = " + key + "\nAddress = 10.64.0.2/32\n[Peer]\nPublicKey = " + key + "\nEndpoint = 192.0.2.80:51820\nAllowedIPs = 0.0.0.0/0\n"}, &vpn)
	const app = "com.example.notes"
	do(http.MethodPut, "/network/rules", map[string]any{"version": 0, "default": "direct", "rules": []any{
		map[string]any{"id": "office", "enabled": true, "exit": vpn.ID, "conditions": []any{map[string]string{"kind": "app", "value": app}}},
	}}, nil)
	applied := func() uint64 {
		var s netapply.Status
		do(http.MethodGet, "/network/status", nil, &s)
		if s.Error != "" || s.Waits != "" {
			return 0
		}
		return s.Applied
	}
	routed := func() bool {
		var st deviceapi.NetState
		err := a.Fleet.Do(ctx, func(c *deviceapi.Client) (err error) { st, err = c.NetState(ctx); return err })
		return err == nil && len(st.Apps) > 0 && !slices.ContainsFunc(st.Apps, func(x deviceapi.NetApp) bool { return x.Package == app && x.Route == "direct" })
	}
	until("the rule reaches the phone there", func() bool { return applied() > 0 && routed() })
	c, err := a.Fleet.NetClient(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var plan netplan.State
	if plan, err = c.NetState(ctx); err != nil || plan.Egress != "172.30.255.254:7320" || !slices.Contains(plan.Guard, around) || !slices.Contains(plan.Guard, netip.MustParsePrefix("203.0.113.9/32")) {
		t.Fatalf("%+v %v", plan, err)
	}
	waysOut := func() string {
		ctx, stop := context.WithTimeout(ctx, 5*time.Second)
		defer stop()
		c, err := (*end.Load()).Dial(ctx, netip.AddrPortFrom(wire.Main, wire.PortEgress))
		if err != nil {
			return ""
		}
		defer func() { _ = c.Close() }()
		_ = c.SetDeadline(time.Now().Add(10 * time.Second))
		_, _ = io.WriteString(c, "GET / HTTP/1.1\r\nHost: x\r\n\r\n")
		b := make([]byte, 5)
		_, _ = io.ReadFull(c, b)
		return string(b)
	}
	if got := waysOut(); got != "HTTP/" {
		t.Fatalf("the ways out do not answer there: %q", got)
	}
	var uses []machines.Use
	do(http.MethodGet, at+"/uses", nil, &uses)
	if !slices.Contains(uses, machines.Use{Kind: machines.UsePhone, ID: fleet.PhoneID}) || !slices.Contains(uses, machines.Use{Kind: machines.UseRouted, ID: app}) {
		t.Errorf("%+v", uses)
	}

	note := filepath.Join(there.Data(fleet.PhoneID), "note")
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(note, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	reads := func() string { b, _ := os.ReadFile(note); return string(b) }
	write("before")
	var saved backup.BackupItem
	do(http.MethodPost, "/backups", nil, &saved)
	until("the phone there is backed up", func() bool {
		do(http.MethodGet, "/backups/"+saved.ID, nil, &saved)
		return saved.Status == "done" || saved.Status == "failed"
	})
	if saved.Status != "done" || saved.Size != 6 || saved.Added == 0 || len(saved.Places) != 1 || len(there.Copies(fleet.PhoneID)) != 0 {
		t.Fatalf("%+v, copies there: %v", saved, there.Copies(fleet.PhoneID))
	}
	until("the phone is on after its backup", works)
	write("after")
	var status backup.BackupStatus
	if do(http.MethodGet, "/backups-status", nil, &status); !status.PhoneThere {
		t.Error("nothing says that the phone is elsewhere")
	}
	do(http.MethodPost, "/backups/"+saved.ID+"/restore", map[string]string{}, nil)
	until("the backup is back on the phone there", func() bool {
		do(http.MethodGet, "/backups-status", nil, &status)
		return status.LastRestore != nil && status.LastRestore.Finished > 0
	})
	if status.LastRestore.Error != "" || status.LastRestore.Copy == "" || reads() != "before" {
		t.Fatalf("%+v, the phone says %q", status.LastRestore, reads())
	}
	until("the phone is on after its restore", works)

	there.PublishImage(fake.DefaultImage, "sha256:next", true)
	if u, err := a.Fleet.UpdateImage(ctx, time.Minute); err != nil || !u.Changed {
		t.Fatalf("%+v %v", u, err)
	}
	do(http.MethodGet, "/backups-status", nil, &status)
	if list := there.Copies(fleet.PhoneID); status.WayBack == nil || !slices.Contains(list, status.WayBack.ID) {
		t.Errorf("the way back of the update: %+v, copies there: %v", status.WayBack, list)
	}
	until("the phone is on after its update", works)
	if n, err := os.ReadDir(filepath.Join(cfg.DataDir, "machine", "bring")); err == nil {
		t.Errorf("%d files of a restore stay", len(n))
	}

	line.set(true)
	until("the machine is away", func() bool { return state().State == machines.Away })
	if works(); phone.Away == nil || phone.Away.Code != "line" || phone.Away.Machine != got.Machine {
		t.Errorf("the machine is away and the phone is not: %+v", phone.Away)
	}
	if phone.State != devices.Running || phone.Desired != "running" {
		t.Errorf("%+v", phone)
	}
	if applied() != 0 {
		t.Error("nothing says that the network of the phone waits")
	}
	line.set(false)
	until("the phone is back", works)
	until("its network is applied", func() bool { return applied() > 0 && routed() })
	if got := waysOut(); got != "HTTP/" {
		t.Errorf("the ways out after the cut: %q", got)
	}

	if code, body := ask(http.MethodDelete, at, nil); code != http.StatusConflict || !strings.Contains(body, `"code":"used"`) {
		t.Fatal(code, body)
	}
	if code, body := ask(http.MethodPost, "/system/reset", map[string]string{"confirm": "reset"}); code != http.StatusConflict || !strings.Contains(body, `"code":"machines"`) {
		t.Fatal(code, body)
	}
	var place machines.PhonePlace
	do(http.MethodDelete, "/device/place", nil, &place)
	if place.Made || place.Machine != got.Machine {
		t.Errorf("%+v", place)
	}
	if _, err := there.Get(ctx, fleet.PhoneID); !errors.Is(err, devices.ErrNotFound) {
		t.Errorf("the phone is still there: %v", err)
	}
	do(http.MethodDelete, at+"?lost=true", nil, nil)
	until("the machine is gone", func() bool { code, _ := ask(http.MethodGet, at, nil); return code == http.StatusNotFound })
	place = machines.PhonePlace{}
	do(http.MethodGet, "/device/place", nil, &place)
	if place.Machine == got.Machine || place.Made || len(place.Places) != 1 {
		t.Errorf("%+v", place)
	}
	until("its key opens nothing", func() bool { return waysOut() == "" })
}
