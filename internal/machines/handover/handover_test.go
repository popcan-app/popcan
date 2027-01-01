package handover

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/machinetest"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

func rows(t *testing.T, st *store.Store, query string) []string {
	t.Helper()
	r, err := st.DB.QueryContext(t.Context(), query)
	if err != nil {
		t.Fatal(query, err)
	}
	defer func() { _ = r.Close() }()
	var out []string
	for r.Next() {
		var a, b string
		if err := r.Scan(&a, &b); err != nil {
			t.Fatal(err)
		}
		out = append(out, a+"="+b)
	}
	if err := r.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestTheRowsTurnRoundOnce(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	main, attic, old := machinetest.NewKey(t).Public(), machinetest.NewKey(t).Public(), machinetest.NewKey(t).Public()
	const app = "INSERT INTO server_apps (id, title, machine, state, since, created_at) VALUES ('%s', 'x', '%s', '%s', 1, 1)"
	const way = "INSERT INTO ways_back (job, thing, kind, machine, placement, left_at, delete_at) VALUES ('%s', 'phone', 'move', '%s', 1, 1, 1)"
	const machine = "INSERT INTO machines (id, name, public_key, address, joined_at) VALUES ('%s', '%s', '%s', '%s', 1)"
	const away = "INSERT INTO server_apps_away (id, app, title, machine, plan, was, copy, copied_at, put_at, kept) VALUES ('%s', 'x', 'x', '%s', 'p', 'running', 'bk_1', 1, 1, '{}')"
	const disk = "INSERT INTO disks (id, name, machine, state_at, seen_at, added_at) VALUES ('%s', 'Big', '%s', 1, 1, 1)"
	const order = "INSERT INTO disk_orders (number, machine, word, actor, at) VALUES (%s, '%s', 'erase', 'owner', 1)"
	const plan = "INSERT INTO backup_plans (thing, preset, cron) VALUES ('%s', '%s', '')"
	for _, q := range []string{
		fmt.Sprintf(machine, "m_home", "Home", main, wire.Main), fmt.Sprintf(machine, "m_attic", "Attic", attic, "10.77.0.2"), fmt.Sprintf(machine, "m_shed", "Shed", "k", "10.77.0.3"),
		"INSERT INTO devices (id, name, kind, sidecar_token, created_at, updated_at, data_id) VALUES ('phone', 'Phone', 'phone', 't', 1, 1, 'd1')",
		"INSERT INTO machine_self (id, machine, key_secret) VALUES (1, 'm_home', 's1')",
		"INSERT INTO phone_fills (machine, entry, target, asked_at) VALUES ('m_attic', 'e', 'x', 1), ('m_shed', 'e', 'x', 1)",
		"INSERT INTO machine_codes (id, public_key, address, created_at, expires_at) VALUES ('c', 'k', 'a', 1, 2)",
		fmt.Sprintf(app, "here", "", "running"), fmt.Sprintf(app, "there", "m_attic", "running"), fmt.Sprintf(app, "third", "m_shed", "running"), fmt.Sprintf(app, "draft", "", "draft"),
		fmt.Sprintf(away, "aw_1", ""), fmt.Sprintf(away, "aw_2", "m_attic"), fmt.Sprintf(away, "aw_3", "m_shed"),
		fmt.Sprintf(disk, "d1", ""), fmt.Sprintf(disk, "d2", "m_attic"), fmt.Sprintf(disk, "d3", "m_shed"),
		fmt.Sprintf(order, "1", ""), fmt.Sprintf(order, "2", "m_attic"), fmt.Sprintf(order, "3", "m_shed"),
		fmt.Sprintf(plan, "app:files-main-", "full"), fmt.Sprintf(plan, "app:files-attic-", "light"), fmt.Sprintf(plan, "app:files-shed-", "off"), fmt.Sprintf(plan, "popcan", "light"),
		fmt.Sprintf(way, "a", ""), fmt.Sprintf(way, "b", "m_attic"), fmt.Sprintf(way, "c", "m_shed"),
	} {
		if _, err := st.DB.ExecContext(ctx, q); err != nil {
			t.Fatal(q, err)
		}
	}
	now := time.Unix(1_800_000_000, 0)
	turned := Turned{Was: "m_home", To: "m_attic", Key: old, Main: main, Address: "10.77.0.2", Name: "Home", Since: now, ClearAt: now.Add(KeepsFor)}
	for range 2 {
		if err := Turn(ctx, st, turned); err != nil {
			t.Fatal(err)
		}
		for query, want := range map[string][]string{
			"SELECT id, machine FROM server_apps ORDER BY id":       {"draft=", "here=m_home", "there=", "third=m_shed"},
			"SELECT id, machine FROM server_apps_away ORDER BY id":  {"aw_1=m_home", "aw_2=", "aw_3=m_shed"},
			"SELECT id, machine FROM disks ORDER BY id":             {"d1=m_home", "d2=", "d3=m_shed"},
			"SELECT number, machine FROM disk_orders ORDER BY 1":    {"1=m_home", "2=", "3=m_shed"},
			"SELECT thing, preset FROM backup_plans ORDER BY thing": {"app:files-home-=full", "app:files-main-=light", "app:files-shed-=off", "popcan=light"},
			"SELECT id, machine FROM devices":                       {"phone=m_home"},
			"SELECT job, machine FROM ways_back ORDER BY job":       {"a=m_home", "b=", "c=m_shed"},
			"SELECT id, public_key FROM machines ORDER BY id":       {"m_attic=" + main.String(), "m_home=" + old.String(), "m_shed=k"},
			"SELECT id, address FROM machines ORDER BY id":          {"m_attic=10.77.0.1", "m_home=10.77.0.2", "m_shed=10.77.0.3"},
			"SELECT machine, key_secret FROM machine_self":          {"m_attic=s1"},
			"SELECT machine, entry FROM phone_fills":                {"m_shed=e"},
			"SELECT id, address FROM machine_codes":                 nil,
			"SELECT was, way FROM machine_main WHERE told_at=0":     {"m_home=move"},
		} {
			if got := rows(t, st, query); !slices.Equal(got, want) {
				t.Errorf("%s: %v, want %v", query, got, want)
			}
		}
	}
	s, err := New(Options{Store: st}).State(ctx)
	if err != nil || s.Before == nil || s.Before.Machine != "m_home" || s.Before.ClearAt != turned.ClearAt.Unix() {
		t.Fatalf("%+v %v", s, err)
	}
	if err := Turn(ctx, st, Turned{Was: "m_home", To: "m_shed", Key: old, Main: main, Address: "10.77.0.3"}); !errors.Is(err, machines.ErrState) {
		t.Fatalf("a machine that is not the main one gave the role away: %v", err)
	}
	back := Turned{Was: "m_attic", To: "m_home", Key: attic, Main: main, Address: "10.77.0.2", Name: "Attic", Since: now}
	if err := Turn(ctx, st, back); err != nil {
		t.Fatal(err)
	}
	if got := rows(t, st, "SELECT id, machine FROM server_apps ORDER BY id"); !slices.Equal(got, []string{"draft=", "here=", "there=m_attic", "third=m_shed"}) {
		t.Errorf("the way back: %v", got)
	}
}

type oneTarget struct{ Ground }

func (oneTarget) MainTargets(context.Context, int64, bool) ([]machines.MainTarget, error) {
	return []machines.MainTarget{{Machine: "m_attic"}}, nil
}

func (oneTarget) MainAt(context.Context, string) (Orders, error) { return nil, machines.ErrState }

func TestABackupInTheWayOfAMoveIsNamed(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	for busy, want := range map[error]string{machines.ErrCopying: "copying", machines.ErrState: "busy"} {
		m := New(Options{Store: st, Ground: oneTarget{}, Data: t.TempDir(), Dir: t.TempDir(), Quiet: func(context.Context) error { return busy }})
		if err := m.freeze(ctx, &db.ServerJob{}, &Data{}); err == nil || !strings.Contains(fmt.Sprintf("%+v", err), want) {
			t.Errorf("%v: %v", busy, err)
		}
		s, err := m.State(ctx)
		if err != nil || len(s.Targets) != 1 {
			t.Fatalf("%+v %v", s, err)
		}
		if says := slices.ContainsFunc(s.Targets[0].Problems, func(p machines.Problem) bool { return p.Hard && p.Code == machines.ProblemCopying }); says != errors.Is(busy, machines.ErrCopying) {
			t.Errorf("%v: %+v", busy, s.Targets[0].Problems)
		}
	}
}
