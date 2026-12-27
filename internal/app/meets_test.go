package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/role"
	"github.com/popcan-app/popcan/internal/machines/service"
	"github.com/popcan-app/popcan/internal/store"
)

func TestOnlyAServerWithOthersWaitsBeforeItBegins(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	l, err := (&net.ListenConfig{}).Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{DataDir: t.TempDir(), Listen: l.Addr().String()}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	quick := func(why string) {
		t.Helper()
		from := time.Now()
		if err := meets(ctx, cfg, store.NopLogger(), time.Minute); err != nil || time.Since(from) > 5*time.Second {
			t.Fatalf("%s: %v after %s", why, err, time.Since(from))
		}
	}
	quick("a new server")
	if _, err := os.Stat(cfg.DatabasePath()); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("it made a database")
	}
	a, err := Build(ctx, cfg, cfg.DatabasePath(), store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]string{"devices.provider": "fake", machines.Setting: "true", "server.origin": "http://" + cfg.Listen} {
		if err := a.Settings.Set(ctx, k, v); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := a.machines.service.NewCode(ctx); err != nil {
		t.Fatal(err)
	}
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	quick("a server alone")

	st, err := store.Open(ctx, cfg.DatabasePath())
	if err != nil {
		t.Fatal(err)
	}
	set := func(q string) {
		t.Helper()
		if _, err := st.DB.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	set("INSERT INTO machines (id, name, address, public_key, joined_at) VALUES ('m_aaaaaaaaaaaaaaaa', 'Attic', '10.98.0.9', '" + strings.Repeat("A", 43) + "=', 1)")
	set("UPDATE settings SET value = 'false' WHERE key = '" + machines.Setting + "'")
	if err := st.Flush(); err != nil {
		t.Fatal(err)
	}
	quick("the part is off")
	set("UPDATE settings SET value = 'true' WHERE key = '" + machines.Setting + "'")
	if err := errors.Join(st.Flush(), st.Close()); err != nil {
		t.Fatal(err)
	}

	during, stop := context.WithCancel(ctx)
	defer stop()
	over := make(chan error, 1)
	go func() { over <- meets(during, cfg, store.NopLogger(), 3*time.Second) }()
	get := func(path string) (int, string) {
		for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			res, err := http.Get("http://" + cfg.Listen + path)
			if err != nil {
				continue
			}
			b, _ := io.ReadAll(res.Body)
			_ = res.Body.Close()
			return res.StatusCode, string(b)
		}
		t.Fatal("nobody answers meanwhile")
		return 0, ""
	}
	if code, b := get("/"); code != http.StatusServiceUnavailable || !strings.Contains(b, "Popcan is starting") {
		t.Errorf("%d %s", code, b)
	}
	var said machines.MainAside
	if code, b := get(machines.AsidePath); code != http.StatusOK || json.Unmarshal([]byte(b), &said) != nil || said.State != "main" {
		t.Errorf("%d %s", code, b)
	}
	if err := <-over; err != nil {
		t.Error(err)
	}
	if r, err := role.Read(machineDir(cfg)); err != nil || !r.Orders() {
		t.Errorf("%+v %v", r, err)
	}
}

// TestAServerAtANewAddressAsksItsOwner has a main server whose only helper does not answer. At its old address it begins.
func TestAServerAtANewAddressAsksItsOwner(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	cfg := config.Config{DataDir: t.TempDir(), Listen: freeAddress(t)}
	const old = "http://192.0.2.10:8080"
	a, err := Build(ctx, cfg, cfg.DatabasePath(), store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]string{"devices.provider": "fake", machines.Setting: "true", "server.origin": old} {
		if err := a.Settings.Set(ctx, k, v); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := a.machines.service.NewCode(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Store.DB.ExecContext(ctx, "INSERT INTO machines (id, name, address, public_key, joined_at) VALUES ('m_aaaaaaaaaaaaaaaa', 'Attic', '10.98.0.9', '"+strings.Repeat("A", 43)+"=', 1)"); err != nil {
		t.Fatal(err)
	}
	_, err = a.Store.Q.MachineSelfAddressesSet(ctx, `["`+old+`"]`)
	if err := errors.Join(err, a.Store.Flush(), a.Close()); err != nil {
		t.Fatal(err)
	}
	at := func(home string) func(*service.Options) {
		return func(o *service.Options) { o.Home = func(context.Context) string { return home } }
	}
	if err := meets(ctx, cfg, store.NopLogger(), time.Second, at(old)); err != nil {
		t.Fatal(err)
	}
	over := make(chan error, 1)
	go func() {
		over <- meets(ctx, cfg, store.NopLogger(), time.Second, at("http://192.0.2.20:8080"))
	}()
	page := func(words ...string) {
		t.Helper()
		b := ""
		for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			res, err := http.Get("http://" + cfg.Listen)
			if err != nil {
				continue
			}
			raw, _ := io.ReadAll(res.Body)
			_ = res.Body.Close()
			b = string(raw)
			if !slices.ContainsFunc(words, func(x string) bool { return !strings.Contains(b, x) }) {
				return
			}
		}
		t.Fatalf("the page never says %q: %s", words, b)
	}
	page("Popcan is starting", "Attic", "seconds at most")
	page("Did another server take over?", "Attic does not answer", takeBackCommand, "run this on that server: popcan-address http://192.0.2.20:8080")
	select {
	case err := <-over:
		t.Fatal("it begins without the owner's word:", err)
	case <-time.After(time.Second):
	}
	if err := TakeBack(cfg, io.Discard); err != nil {
		t.Fatal(err)
	}
	if err := <-over; err != nil {
		t.Fatal(err)
	}
	if err := TakeBack(cfg, io.Discard); err == nil {
		t.Error("the word stays")
	}
}

func freeAddress(t *testing.T) string {
	t.Helper()
	l, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	return l.Addr().String()
}

func TestThePageNamesTheCommandForSeveralServers(t *testing.T) {
	t.Parallel()
	p := meetsPage{names: []string{"Attic", "Cellar", "Shed"}, home: "http://192.0.2.20:8080"}
	p.asks.Store(true)
	said := p.said(time.Now())
	if !strings.Contains(said.Text, "Attic, Cellar and Shed do not answer") || !strings.Contains(said.Join, "on one of them: popcan-address http://192.0.2.20:8080") {
		t.Errorf("%+v", said)
	}
}
