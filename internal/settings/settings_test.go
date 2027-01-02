package settings

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/store"
)

func TestSettings(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	s := New(st.Q, time.Now, Builtin)
	if s.Get(ctx, "appearance.look") != "system" {
		t.Fatal("default")
	}
	var seen string
	s.Subscribe(func(k, v string) { seen = k + "=" + v })
	if err := s.Set(ctx, "appearance.look", "grape"); err != nil || seen != "appearance.look=grape" {
		t.Fatalf("set: %v %q", err, seen)
	}
	tests := []struct{ key, val string }{
		{"appearance.look", "pink"},
		{"panel.openOn", "devices"},
		{"panel.pinned", "mail,home"},
		{"a11y.visualAlerts", "yes"},
		{"server.timeZone", "Mars/Olympus"},
		{"server.timeZone", "Local"},
		{"server.timeZone", "../../etc/passwd"},
		{"server.timeZone", "/etc/localtime"},
		{"security.sessionDays", "365"},
		{"region.languages", "ru_RU"},
		{"region.languages", "ru-RU,ru-RU"},
		{"region.languages", "not a culture!"},
		{"region.country", "Lithuania"},
		{"region.country", "lt"},
		{"network.speedTestDownload", ""},
		{"network.speedTestDownload", "ftp://speed.example.com/x"},
		{"network.speedTestUpload", "https://user:pw@speed.example.com/up"},
		{"network.speedTestUpload", "speed.example.com/up"},
	}
	for _, tt := range tests {
		if err := s.Set(ctx, tt.key, tt.val); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s=%s: %v", tt.key, tt.val, err)
		}
	}
	if err := s.Set(ctx, "server.timeZone", "Asia/Tokyo"); err != nil || s.Location(ctx).String() != "Asia/Tokyo" {
		t.Fatalf("zone: %v", err)
	}
	if err := s.Reset(ctx, "server.timeZone"); err != nil || s.Zone(ctx) != hostZone() || s.Location(ctx).String() != hostZone() || seen != "server.timeZone=" {
		t.Fatalf("zone reset: %v %q", err, seen)
	}
	for k, v := range map[string]string{"network.speedTestUpload": "", "network.speedTestDownload": "http://192.0.2.10:8080/down"} {
		if err := s.Set(ctx, k, v); err != nil || s.Get(ctx, k) != v {
			t.Fatalf("%s: %v", k, err)
		}
	}
	for _, v := range []string{"", "pages", "wallet,mail"} {
		if err := s.Set(ctx, "panel.pinned", v); err != nil || s.Get(ctx, "panel.pinned") != v {
			t.Fatalf("panel.pinned %q: %v", v, err)
		}
	}
	if err := s.Set(ctx, "nope", "1"); !errors.Is(err, ErrUnknown) {
		t.Fatal(err)
	}
	s2 := New(st.Q, time.Now, Builtin)
	if s2.Get(ctx, "appearance.look") != "grape" {
		t.Fatal("not persisted")
	}
	_ = s2.Reset(ctx, "appearance.look")
	if s2.Get(ctx, "appearance.look") != "system" {
		t.Fatal("reset")
	}
}

func TestForget(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	s := New(st.Q, time.Now, Builtin)
	if err := s.Set(ctx, "server.name", "Lab"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB.ExecContext(ctx, "DELETE FROM settings"); err != nil {
		t.Fatal(err)
	}
	if s.Get(ctx, "server.name") != "Lab" {
		t.Fatal("cache expected")
	}
	s.Forget()
	if s.Get(ctx, "server.name") != "Popcan" {
		t.Fatal("cache kept after Forget")
	}
	withSecret := New(st.Q, time.Now, append(slices.Clone(Builtin), Def{Key: "test.secret", Kind: String, Secret: true}))
	if keys := withSecret.SecretKeys(); !slices.Equal(keys, []string{"test.secret"}) {
		t.Fatalf("secret keys %v", keys)
	}
}

func TestProtectionsAreOwnerOnly(t *testing.T) {
	keys := []string{"agent.rules", "agents.work", "agents.read", "agents.phone", "agents.signIn", "agents.send", "agents.smsDay", "agents.mailDay", "agents.spend", "agents.payLimit", "agents.payDayLimit", "agents.payCurrency", "agents.delete", "apps.grantAll", "apps.grantSpecial", "apps.grantExclude", "limits.parallel"}
	for _, k := range keys {
		i := slices.IndexFunc(Builtin, func(d Def) bool { return d.Key == k })
		if i < 0 || !Builtin[i].Owner {
			t.Errorf("%s can be changed by an API token", k)
		}
	}
}

func TestAgentsAskFirstByDefault(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	s := New(st.Q, time.Now, Builtin)
	for k, want := range map[string]string{
		"agents.work": "true", "agents.phone": "yes", "agent.httpFetch": "true", "agent.httpAllow": "*", "agent.httpDeny": "",
		"agents.read": "codes", "agents.signIn": "ask", "agents.send": "ask", "agents.spend": "ask", "agents.delete": "ask",
	} {
		if got := s.Get(ctx, k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
	if err := s.Set(ctx, "agents.phone", "look"); err != nil || s.Get(ctx, "agents.phone") != "look" {
		t.Fatal("a saved value must win over the default", err)
	}
	for _, k := range []string{"agents.payLimit", "agents.payDayLimit"} {
		for _, v := range []string{"", "0", "-1"} {
			if err := s.Set(ctx, k, v); err == nil {
				t.Errorf("%s took %q", k, v)
			}
		}
	}
	for _, v := range []string{"", "eur", "EURO", "E1R"} {
		if err := s.Set(ctx, "agents.payCurrency", v); err == nil {
			t.Error("currency", v)
		}
	}
}

func TestFailedReadIsNotRemembered(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := New(st.Q, time.Now, Builtin).Set(ctx, "panel.shortcuts", "false"); err != nil {
		t.Fatal(err)
	}
	s := New(st.Q, time.Now, Builtin)
	gone, cancel := context.WithCancel(ctx)
	cancel()
	_ = s.Get(gone, "panel.shortcuts")
	if s.Bool(ctx, "panel.shortcuts") {
		t.Fatal("a cancelled read switched the link back on")
	}
}

func TestDefaultsAreValid(t *testing.T) {
	for _, d := range Builtin {
		if err := d.Validate(d.Default); err != nil {
			t.Errorf("%s: default %q refused", d.Key, d.Default)
		}
	}
}
