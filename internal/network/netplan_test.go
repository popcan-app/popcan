package network

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/routing"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/traffic"
)

const testKey = "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func newService(t *testing.T) (*Service, *clock) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	c := &clock{t: time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)}
	s, err := New(ctx, st.Q, c.now)
	if err != nil {
		t.Fatal(err)
	}
	return s, c
}

func wg(key string) string {
	return "[Interface]\nPrivateKey = " + key + "\nAddress = 10.64.0.2/32\n[Peer]\nPublicKey = " + testKey + "\nEndpoint = vpn.example.net:51820\nAllowedIPs = 0.0.0.0/0\n"
}

func TestEgressTokens(t *testing.T) {
	s, _ := newService(t)
	ctx := context.Background()
	rec, err := s.NetRecord(ctx, "d1")
	if err != nil || len(rec.Token) < 32 {
		t.Fatal(err)
	}
	if strings.Contains(rec.String(), rec.Token) {
		t.Fatal("token printed")
	}
	again, _ := s.NetRecord(ctx, "d1")
	if again.Token != rec.Token {
		t.Fatal("token changed")
	}
	other, _ := s.NetRecord(ctx, "d2")
	if dev, ok := s.Device(rec.Token); !ok || dev != "d1" {
		t.Fatal("token not found")
	}
	if dev, ok := s.Device(other.Token); !ok || dev != "d2" {
		t.Fatal("second token")
	}
	for _, bad := range []string{"", "short", rec.Token[:len(rec.Token)-1] + "x", strings.Repeat("a", 200), rec.Token + " "} {
		if _, ok := s.Device(bad); ok {
			t.Fatal("forged token accepted")
		}
	}
	fresh, err := New(ctx, s.q, s.now)
	if err != nil {
		t.Fatal(err)
	}
	if dev, ok := fresh.Device(rec.Token); !ok || dev != "d1" {
		t.Fatal("tokens not loaded from the database")
	}
	if _, err := s.NetRecord(ctx, "../d1"); !errors.Is(err, ErrDevice) {
		t.Fatal("bad device id")
	}
	if p, _ := s.PeekRecord(ctx, "d3"); p.Token != "" || p.Generation != 0 {
		t.Fatal(p)
	}
	if p, _ := s.PeekRecord(ctx, "d1"); p.Token != "" {
		t.Fatal("peek leaked the token")
	}
}

func TestAllowed(t *testing.T) {
	s, _ := newService(t)
	ctx := context.Background()
	a, err := s.ImportWireGuard(ctx, "A", wg(testKey))
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.ImportWireGuard(ctx, "B", wg("AQECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="))
	if err != nil {
		t.Fatal(err)
	}
	if s.Allowed("d1", a.ID) {
		t.Fatal("unused exit allowed")
	}
	rules := routing.Rules{Default: routing.ExitDirect, Rules: []routing.Rule{{ID: "r1", Enabled: true, Conditions: []routing.Condition{{Kind: "device", Value: "d2"}}, Exit: a.ID}}}
	if _, err := s.SetRules(ctx, rules, 0); err != nil {
		t.Fatal(err)
	}
	if s.Allowed("d1", a.ID) || !s.Allowed("d2", a.ID) {
		t.Fatal("device condition ignored")
	}
	if err := s.SetAppExit(ctx, "d1", "com.example.tv", b.ID); err != nil {
		t.Fatal(err)
	}
	if !s.Allowed("d1", b.ID) || s.Allowed("d2", b.ID) {
		t.Fatal("app exit")
	}
	if s.Allowed("d1", "direct") || s.Allowed("bad id!", b.ID) {
		t.Fatal("reserved or bad ids")
	}
}

func TestRulesVersionAndErrors(t *testing.T) {
	s, _ := newService(t)
	ctx := context.Background()
	r := routing.Rules{Rules: []routing.Rule{{ID: "r1", Enabled: true, Conditions: []routing.Condition{{Kind: "app", Value: "com.example.tv"}}, Exit: "block"}}}
	v, err := s.SetRules(ctx, r, 0)
	if err != nil || v.Version != 1 || v.Default != routing.ExitDirect {
		t.Fatal(v, err)
	}
	if _, err := s.SetRules(ctx, r, 0); !errors.Is(err, ErrStale) {
		t.Fatal("stale accepted", err)
	}
	if _, err := s.SetRules(ctx, r, 7); !errors.Is(err, ErrStale) {
		t.Fatal("future version accepted", err)
	}
	bad := routing.Rules{Default: "Nope!", Rules: []routing.Rule{
		{ID: "r1", Enabled: true, Conditions: []routing.Condition{{Kind: "geo", Value: "x"}}, Exit: "block"},
		{ID: "r1", Enabled: true, Conditions: []routing.Condition{}, Exit: "direct"},
	}}
	_, err = s.SetRules(ctx, bad, 1)
	var ir *InvalidRules
	if !errors.As(err, &ir) || !errors.Is(err, routing.ErrRule) {
		t.Fatal(err)
	}
	want := map[string]bool{"body.default": true, "body.rules[0].conditions[0].kind": true, "body.rules[1].id": true, "body.rules[1].conditions": true}
	for _, e := range ir.Errors {
		delete(want, e.Location)
	}
	if len(want) > 0 {
		t.Fatal("missing", want, ir.Errors)
	}
	many := routing.Rules{}
	for i := range 201 {
		many.Rules = append(many.Rules, routing.Rule{ID: "r" + strconv.Itoa(i), Enabled: true, Conditions: []routing.Condition{{Kind: "app", Value: "a.b"}}, Exit: "block"})
	}
	if errs := RuleErrors(many); len(errs) != 1 || errs[0].Location != "body.rules" {
		t.Fatal(errs)
	}
	if v, _ := s.Rules(ctx); v.Version != 1 {
		t.Fatal("invalid rules moved the version")
	}
}

func FuzzRuleErrors(f *testing.F) {
	f.Add("r1", "app", "com.example.tv", "block", "direct")
	f.Add("R 1", "time", "25:00-01:00", "Bad", "")
	f.Add("x", "net", "10.0.0.0/8", "wg-1", "block")
	f.Fuzz(func(t *testing.T, id, kind, value, exit, def string) {
		r := routing.Rules{Default: def, Rules: []routing.Rule{{ID: id, Enabled: true, Conditions: []routing.Condition{{Kind: kind, Value: value}}, Exit: exit}}}
		errs := RuleErrors(r)
		if _, err := routing.Check(r, map[string]bool{}); len(errs) == 0 && err != nil {
			t.Fatal("RuleErrors accepted what Check refuses")
		}
	})
}

func TestDuplicateKeys(t *testing.T) {
	s, _ := newService(t)
	ctx := context.Background()
	a, err := s.ImportWireGuard(ctx, "A", wg(testKey))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ImportWireGuard(ctx, "B", wg(testKey)); !errors.Is(err, ErrDuplicateKey) {
		t.Fatal(err)
	}
	conf := strings.Replace(wg(testKey), "10.64.0.2/32", "10.64.0.3/32", 1)
	if e, err := s.UpdateExit(ctx, a.ID, nil, nil, &conf); err != nil || e.Addresses[0] != "10.64.0.3/32" {
		t.Fatal("own key refused on replacement", err)
	}
	specs, err := s.ExitSpecs(ctx)
	if err != nil || len(specs) != 1 || specs[0].Reconnect != 10*time.Second || specs[0].WireGuard.PrivateKey != testKey {
		t.Fatal(specs, err)
	}
	if strings.Contains(specs[0].String(), testKey) {
		t.Fatal("spec printed its key")
	}
	if _, err := s.SetSafety(ctx, routing.Safety{Reconnect: 7}, nil); err == nil {
		t.Fatal("reconnect 7")
	}
}

func TestAppExits(t *testing.T) {
	s, _ := newService(t)
	ctx := context.Background()
	for _, c := range []struct{ dev, pkg, exit string }{
		{"d1", "bad name", "direct"}, {"d 1", "com.example.tv", "direct"}, {"d1", "com.example.tv", "wg-none"}, {"d1", "com.example.tv", "Bad!"},
	} {
		if err := s.SetAppExit(ctx, c.dev, c.pkg, c.exit); err == nil {
			t.Fatal("accepted", c)
		}
	}
	for i := range 1024 {
		if err := s.SetAppExit(ctx, "d1", "com.example.a"+strconv.Itoa(i), "block"); err != nil {
			t.Fatal(i, err)
		}
	}
	if err := s.SetAppExit(ctx, "d1", "com.example.more", "block"); !errors.Is(err, ErrLimit) {
		t.Fatal("limit", err)
	}
	if err := s.SetAppExit(ctx, "d1", "com.example.a1", "direct"); err != nil {
		t.Fatal("update at the limit", err)
	}
	if err := s.SetAppExit(ctx, "d1", "com.example.a1", ExitDefault); err != nil {
		t.Fatal(err)
	}
	if e, _ := s.AppExit(ctx, "d1", "com.example.a1"); e != ExitDefault {
		t.Fatal(e)
	}
}

func TestDNSStatsAndLog(t *testing.T) {
	s, c := newService(t)
	ctx := context.Background()
	for i := range DNSLogSize + 5 {
		s.RecordDNS("d1", traffic.DNSQuery{Name: "h" + strconv.Itoa(i%3) + ".example.com", Ms: 2, Blocked: map[bool]string{true: "ads"}[i%2 == 0]})
	}
	if l := s.DNSLog("d1", false, 0, 1000); len(l) != DNSLogMax || l[0].ID <= l[1].ID {
		t.Fatal(len(l))
	}
	all := s.DNSLog("", false, 0, DNSLogMax)
	last := all[0].ID
	if l := s.DNSLog("d1", false, last-1, 0); len(l) != 1 {
		t.Fatal(len(l))
	}
	s.np.mu.Lock()
	n := len(s.np.logs["d1"])
	s.np.mu.Unlock()
	if n != DNSLogSize {
		t.Fatal("ring", n)
	}
	st, err := s.DNSStats(ctx, "d1", 1, 10)
	if err != nil || st.Total != DNSLogSize+5 || st.DomainsTotal != 3 || st.Trend[10] != st.Total || st.AverageMs != 2 {
		t.Fatalf("%+v %v", st, err)
	}
	if st, _ := s.DNSStats(ctx, "d2", 1, 10); st.Total != 0 || len(st.Domains) != 0 {
		t.Fatal("other device")
	}
	c.add(8 * 24 * time.Hour)
	s.RecordDNS("d1", traffic.DNSQuery{Name: "new.example.com"})
	st, _ = s.DNSStats(ctx, "d1", 1, 10)
	if st.Total != 1 {
		t.Fatal(st.Total)
	}
	if old, err := s.q.CountDNSDomains(ctx, db.CountDNSDomainsParams{Day: "2026-12-05", Device: "d1"}); err != nil || old != 0 {
		t.Fatal("old days kept", old, err)
	}
}

func TestDNSDomainCap(t *testing.T) {
	if testing.Short() {
		t.Skip()
	}
	s, _ := newService(t)
	ctx := context.Background()
	for i := range DNSDomainsPerDay + 50 {
		s.RecordDNS("d1", traffic.DNSQuery{Name: "h" + strconv.Itoa(i) + ".example.com"})
	}
	st, err := s.DNSStats(ctx, "d1", 1, 1)
	if err != nil || st.DomainsTotal != DNSDomainsPerDay || st.Total != DNSDomainsPerDay+50 {
		t.Fatalf("%d %d %v", st.DomainsTotal, st.Total, err)
	}
	if st.Domains[0].Domain != OtherDomain || st.Domains[0].Queries != 51 {
		t.Fatal(st.Domains)
	}
}

func TestTraffic(t *testing.T) {
	s, _ := newService(t)
	ctx := context.Background()
	s.RecordFlow("d1", traffic.Flow{Exit: "", ReqSize: 10, RespSize: -5, Rule: "r1"})
	s.RecordFlow("d1", traffic.Flow{Exit: "wg-a", ReqSize: 1 << 30})
	s.Add("d1", "wg-a", 300)
	s.Add("d1", "direct", 999)
	s.RecordFlow("bad id!", traffic.Flow{Exit: "direct", ReqSize: 5})
	items, total, err := s.TrafficToday(ctx, "")
	if err != nil || total != 310 || len(items) != 2 || items[0].Exit != "wg-a" || items[0].Connections != 1 {
		t.Fatal(items, total, err)
	}
	if h, _ := s.RuleHits(ctx); h["r1"] != 1 {
		t.Fatal(h)
	}
}

func TestConcurrentImportsKeepOneKeyLive(t *testing.T) {
	s, _ := newService(t)
	ctx := context.Background()
	var wgr sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for i := range 8 {
		wgr.Go(func() {
			if _, err := s.ImportWireGuard(ctx, "E"+strconv.Itoa(i), wg(testKey)); err == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		})
	}
	wgr.Wait()
	if ok != 1 {
		t.Fatal("same key imported", ok)
	}
}

func TestDNSLogMergesDevicesNewestFirst(t *testing.T) {
	s, _ := newService(t)
	for i := range 30 {
		dev := "d" + strconv.Itoa(i%3)
		s.RecordDNS(dev, traffic.DNSQuery{Name: "h.example.com", Blocked: map[bool]string{true: "ads"}[i%2 == 0]})
	}
	all := s.DNSLog("", false, 0, 1000)
	if len(all) != 30 {
		t.Fatal(len(all))
	}
	for i := 1; i < len(all); i++ {
		if all[i-1].ID <= all[i].ID {
			t.Fatal("not newest first")
		}
	}
	page := s.DNSLog("", true, all[10].ID, 3)
	if len(page) != 3 || page[0].ID != all[1].ID {
		t.Fatal(page)
	}
	for _, e := range page {
		if !e.Blocked || e.ID <= all[10].ID {
			t.Fatal(e)
		}
	}
	if l := s.DNSLog("d1", false, 0, 50); len(l) != 10 || l[0].Device != "d1" {
		t.Fatal(len(l))
	}
}

func TestZoneIsCachedUntilChanged(t *testing.T) {
	s, _ := newService(t)
	var mu sync.Mutex
	calls := 0
	s.SetZone(func(context.Context) *time.Location {
		mu.Lock()
		calls++
		mu.Unlock()
		return time.UTC
	})
	for range 100 {
		s.RecordDNS("d1", traffic.DNSQuery{Name: "h.example.com"})
	}
	if calls != 1 {
		t.Fatal("zone looked up per event", calls)
	}
	s.ZoneChanged()
	s.RecordDNS("d1", traffic.DNSQuery{Name: "h.example.com"})
	if calls != 2 {
		t.Fatal("zone change ignored", calls)
	}
}

func TestFailedFlushKeepsCounts(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(ctx, st.Q, func() time.Time { return time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC) })
	if err != nil {
		t.Fatal(err)
	}
	s.RecordDNS("d1", traffic.DNSQuery{Name: "h.example.com", Ms: 3})
	s.RecordFlow("d1", traffic.Flow{Exit: "direct", Rule: "r1", ReqSize: 5})
	s.Add("d1", "wg-1", 7)
	_ = st.Close()
	if err := s.Flush(ctx); err == nil {
		t.Fatal("flush on a closed store succeeded")
	}
	s.np.mu.Lock()
	defer s.np.mu.Unlock()
	if len(s.np.dns) != 1 || len(s.np.hours) != 1 || len(s.np.net) != 2 || len(s.np.rules) != 1 {
		t.Fatal("counts dropped on a failed flush", len(s.np.dns), len(s.np.hours), len(s.np.net), len(s.np.rules))
	}
	if s.np.net[netKey{day: "2026-12-05", device: "d1", exit: "wg-1"}].bytes != 7 {
		t.Fatal("bytes lost")
	}
}
