package app

import (
	"context"
	"net"
	"net/http"
	"slices"
	"strconv"
	"testing"

	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/helper"
	"github.com/popcan-app/popcan/internal/machines/role"
	"github.com/popcan-app/popcan/internal/store"
)

func (s *wholeServer) standsAt(t *testing.T, n int) {
	t.Helper()
	_, port, err := net.SplitHostPort(s.cfg.Listen)
	if err != nil {
		t.Fatal(err)
	}
	s.at = "http://192.0.2." + strconv.Itoa(n) + ":" + port
}

// TestALostServerNobodyGaveAnAddressIsTold has no address in the settings, as in every home at first. The lost server comes
// back at the address its router gave it, and stops as soon as the new one finds it there.
func TestALostServerNobodyGaveAnAddressIsTold(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		helps, comes, forgot bool
	}{
		"its machine is there":                      {helps: true, comes: true},
		"its machine alone knows where it was":      {helps: true, comes: true, forgot: true},
		"its machine is lost too":                   {helps: true},
		"nobody is left who knows where it was":     {helps: true, forgot: true},
		"it never had another machine":              {},
		"it was alone and nobody knows where it is": {forgot: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, home := newWholes(t)
			defer w.end()
			ctx, begin, until, ask := w.ctx, w.begin, w.until, w.ask
			shed, cellar := w.server(), w.server()
			home.standsAt(t, 40)
			cellar.standsAt(t, 41)
			db := func(s *wholeServer, q string) {
				t.Helper()
				st, err := store.Open(ctx, s.cfg.DatabasePath())
				if err != nil {
					t.Fatal(err)
				}
				defer func() { _ = st.Close() }()
				if _, err := st.DB.ExecContext(ctx, q); err != nil {
					t.Fatal(err)
				}
				if err := st.Flush(); err != nil {
					t.Fatal(err)
				}
			}
			db(home, "DELETE FROM settings WHERE key = 'server.origin'")
			homeEnds := begin(home.run)
			until("the panel", func() bool { return home.app.Load() != nil })
			shedEnds := func() {}
			if tc.helps {
				w.joins(home, shed)
				shedEnds = begin(func(ctx context.Context) { _ = shed.help(ctx) })
				until("the machine works", func() bool {
					var list []machines.Server
					ask(home, http.MethodGet, "/machines", nil, &list)
					return slices.ContainsFunc(list, func(m machines.Server) bool { return !m.Main && m.State == machines.Works })
				})
			}
			if got := ask(home, http.MethodPost, "/device/start", nil, nil); got >= http.StatusBadRequest {
				t.Fatal(got)
			}
			until("the phone runs", home.phoneRuns)
			until("it writes down where it is", func() bool {
				at, err := home.app.Load().Store.Q.MachineSelfAddresses(ctx)
				return err == nil && at == `["`+home.at+`"]`
			})
			backUp(t, home.app.Load(), cellar.cfg.DataDir)
			if tc.forgot {
				db(cellar, "UPDATE machine_self SET addresses = '[]'")
			}
			homeEnds()
			shedEnds()
			if tc.comes {
				if err := helper.Address(machineDir(shed.cfg), cellar.at, 20001); err != nil {
					t.Fatal(err)
				}
				begin(func(ctx context.Context) { _ = shed.help(ctx) })
			}
			cellar.restored.Store(true)
			begin(cellar.run)
			until("the new server", func() bool { return cellar.app.Load() != nil })
			var taking machines.MainTaking
			look := func() machines.MainTaking {
				taking = machines.MainTaking{}
				ask(cellar, http.MethodGet, "/main-server/taking", nil, &taking)
				return taking
			}
			if tc.helps {
				until("it asks", func() bool {
					return look().State == "asks" && (!tc.comes || taking.Machines[0].State == "here")
				})
				if got := ask(cellar, http.MethodPost, "/main-server/taking", map[string]bool{"off": true}, nil); got != http.StatusOK {
					t.Fatal(got)
				}
				if !tc.comes {
					if got := ask(cellar, http.MethodPost, "/main-server/taking/leave", nil, nil); got != http.StatusOK {
						t.Fatal(got)
					}
				}
			}
			knows := !tc.forgot || tc.comes
			until("it has taken over", func() bool { return look().State == map[bool]string{true: "taken", false: "left"}[tc.comes] })
			if want := []string{home.at}; knows && !slices.Equal(taking.Lost, want) || !knows && len(taking.Lost) != 0 {
				t.Fatalf("the lost server is looked for at %q", taking.Lost)
			}
			if !knows {
				return
			}
			begin(home.run)
			until("the lost server hears of it", func() bool { return home.state() == role.Replaced && look().Heard })
			until("its phone is off", func() bool { return !home.phoneRuns() && home.app.Load() == nil })
			if cellar.state() != role.Main || cellar.app.Load() == nil {
				t.Error("the new server gave up")
			}
		})
	}
}
