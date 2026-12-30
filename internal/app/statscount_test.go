package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/contracts/contractstest"
	"github.com/popcan-app/contracts/ingest"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/backup/enginetest"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/packs/first"
	"github.com/popcan-app/popcan/internal/repair"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/stats"
	"github.com/popcan-app/popcan/internal/store"
)

type batchBox struct {
	mu   sync.Mutex
	got  [][]byte
	gone bool
}

func (b *batchBox) PopID(context.Context) (string, bool) { return "somebody", true }

func (b *batchBox) SendBatch(_ context.Context, _ string, body []byte, at time.Time) (ingest.Answer, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.gone {
		return ingest.Answer{}, errors.New("no way out")
	}
	b.got = append(b.got, bytes.Clone(body))
	return ingest.Answer{Status: http.StatusAccepted, Accepted: true, ServerTime: at}, nil
}

func (b *batchBox) EraseStatistics(_ context.Context, _ string, at time.Time) (ingest.Answer, error) {
	return ingest.Answer{Status: http.StatusAccepted, Accepted: true, ServerTime: at}, nil
}

// sentNow is everything that was counted, as it would leave after the first day.
func (b *batchBox) Settle(context.Context) error { return nil }

func sentNow(t *testing.T, a *App, box *batchBox) []ingest.Batch {
	t.Helper()
	ctx := t.Context()
	if err := a.Stats.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	conn, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	file := a.Config.Path(stats.File)
	for _, q := range []string{
		"ATTACH DATABASE '" + file + "' AS s",
		"UPDATE s.stats_state SET began_at = began_at - 200000",
		"DETACH DATABASE s",
	} {
		if _, err := conn.DB.ExecContext(ctx, q); err != nil {
			t.Fatal(q, err)
		}
	}
	a.Stats.SendSoon()
	if err := a.Stats.Turn(ctx); err != nil {
		t.Fatal(err)
	}
	box.mu.Lock()
	defer box.mu.Unlock()
	out := []ingest.Batch{}
	for _, body := range box.got {
		b, dropped, err := ingest.Decode(body)
		if err != nil || len(dropped) > 0 {
			t.Fatalf("%s: %v %v", body, dropped, err)
		}
		if err := b.ValidateDates(time.Now()); err != nil {
			t.Fatal(err)
		}
		out = append(out, b)
	}
	return out
}

func values(all []ingest.Batch) map[string]int64 {
	out := map[string]int64{}
	for _, b := range all {
		for _, d := range b.Days {
			for k, n := range d.Counters {
				out[k] += n
			}
			for k, n := range d.Gauges {
				out[k] = max(out[k], n)
			}
		}
	}
	return out
}

const canary = "canary"

// fillEverything puts a row into every table with a recognisable text in every column that takes one.
func fillEverything(t *testing.T, a *App) {
	t.Helper()
	ctx := t.Context()
	conn, err := a.Store.DB.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	exec := func(q string, args ...any) error {
		_, err := conn.ExecContext(ctx, q, args...)
		return err
	}
	if err := errors.Join(exec("PRAGMA foreign_keys = OFF"), exec("PRAGMA ignore_check_constraints = ON")); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = errors.Join(exec("PRAGMA ignore_check_constraints = OFF"), exec("PRAGMA foreign_keys = ON"))
	}()
	list := func(q string, args ...any) []string {
		r, err := conn.QueryContext(ctx, q, args...)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		out := []string{}
		for r.Next() {
			var s string
			if err := r.Scan(&s); err != nil {
				t.Fatal(err)
			}
			out = append(out, s)
		}
		if err := r.Err(); err != nil {
			t.Fatal(err)
		}
		return out
	}
	tables := list("SELECT name FROM sqlite_schema WHERE type = 'table' AND sql NOT LIKE 'CREATE VIRTUAL%' AND name NOT LIKE 'sqlite_%' AND name NOT LIKE '%\\_fts%' ESCAPE '\\' AND name != 'goose_db_version'")
	missed := []string{}
	for _, table := range tables {
		cols := list("SELECT name || ' ' || type FROM pragma_table_info(?)", table)
		names, marks, args := []string{}, []string{}, []any{}
		for i, c := range cols {
			name, kind, _ := strings.Cut(c, " ")
			names, marks = append(names, name), append(marks, "?")
			switch {
			case kind == "INTEGER" || kind == "REAL":
				args = append(args, 987600+i)
			case name == "state" || name == "status":
				args = append(args, "done")
			case kind == "BLOB":
				args = append(args, []byte(canary+" "+table))
			default:
				args = append(args, fmt.Sprintf("%s-%s-%s Ann Example <ann@private.example> +15550142 198.51.100.7 sk-ant-secret", canary, table, name))
			}
		}
		if err := exec("INSERT INTO "+table+" ("+strings.Join(names, ", ")+") VALUES ("+strings.Join(marks, ", ")+") ON CONFLICT DO NOTHING", args...); err != nil {
			missed = append(missed, table+": "+err.Error())
		}
	}
	if len(tables) < 100 || len(missed) > 0 {
		t.Fatalf("%d tables, not filled: %v", len(tables), missed)
	}
}

func TestNoPrivateWordIsEverInABatch(t *testing.T) {
	t.Parallel()
	box := &batchBox{}
	e := newSignInEnv(t, func(a *App) { a.batches = box })
	a, ctx := e.a, t.Context()
	for k, v := range map[string]string{"server.name": canary + " home", "server.origin": "https://" + canary + ".private.example"} {
		if err := a.Settings.Set(ctx, k, v); err != nil {
			t.Fatal(k, err)
		}
	}
	if _, err := a.Agents.Agent.Create(ctx, canary+" my illness", agent.SourceChat, ""); err != nil {
		t.Fatal(err)
	}
	fillEverything(t, a)
	do(t, a, "UPDATE backup_items SET thing = 'popcan', finished_at = 9999999999999", "UPDATE tel_messages SET blocked_reason = '', at = 9999999999", "UPDATE tel_calls SET blocked_reason = '', at = 9999999999")
	a.serverSide.apps = fixedApps{list: []serverapps.ServerApp{{ID: canary + "-diary", State: serverapps.Running, Title: canary}, {ID: "immich", State: serverapps.Running, Checked: serverapps.CheckedChanged, Title: canary}}}

	a.Stats.Tokens(canary, "http://"+canary+".private.example/v1", 123_456)
	a.Stats.Tokens("claude", canary+"-7b", 50_000)
	a.Stats.PhoneFault(canary)
	a.Stats.AgentFault(canary)
	a.Stats.Opened(canary, true)
	a.Stats.Opened("vault", false)
	for _, op := range []string{"setup-step", "settings-put", "inbox-reply", "net-rules-put", "stash-item-create"} {
		a.countRequest(ctx, api.Event{Principal: auth.Principal{Kind: "owner", Person: canary}, Operation: op, Target: canary, Status: http.StatusOK})
	}
	a.countRun(runs.SkillRun{Skill: canary, StartedAt: 1, Status: runs.StatusDone})
	a.countRepair(repair.Repair{Ref: canary, Status: repair.StatusFixed})
	e.until("the phone answers", a.Fleet.Ready)
	a.lookForStats(ctx, time.Now())

	all := sentNow(t, a, box)
	got := values(all)
	for _, want := range []string{"chats.started", "agent.tokens.other", "agent.tokens.claude", "section.vault", "backups.made", "used.sms", "used.calls", "server_apps.count", "skills.runs", "inbox.replies", "phone.apps"} {
		if got[want] == 0 {
			t.Errorf("%s was not counted, so its way is not looked at: %v", want, got)
		}
	}
	known := []string{ingest.Other}
	for _, k := range ingest.Keys() {
		known = append(known, k.Name)
	}
	known = append(known, ingest.Machines()...)
	known = append(known, ingest.ArchAMD64, ingest.ArchARM64, "immich", Version, "unknown", "v", "instance", "seq", "server", "version", "arch", "kind", "apps", "days", "date", "counters", "models", "gauges")
	free := regexp.MustCompile(`^(in_[a-z0-9]{8,32}|\d{4}-\d{2}-\d{2})$`)
	box.mu.Lock()
	defer box.mu.Unlock()
	for _, body := range box.got {
		if text := strings.ToLower(string(body)); strings.Contains(text, canary) || strings.Contains(text, "example") {
			t.Errorf("a private word: %s", body)
		}
		var v any
		if err := json.Unmarshal(body, &v); err != nil {
			t.Fatal(err)
		}
		for _, w := range wordsIn(v) {
			if !slices.Contains(known, w) && !free.MatchString(w) {
				t.Errorf("%q is on no closed list", w)
			}
		}
	}
}

func wordsIn(v any) []string {
	switch v := v.(type) {
	case string:
		return []string{v}
	case []any:
		out := []string{}
		for _, x := range v {
			out = append(out, wordsIn(x)...)
		}
		return out
	case map[string]any:
		out := []string{}
		for k, x := range v {
			out = append(append(out, k), wordsIn(x)...)
		}
		return out
	}
	return nil
}

type fixedApps struct {
	serverapps.Service
	list []serverapps.ServerApp
}

func (f fixedApps) List(context.Context) ([]serverapps.ServerApp, error) {
	return slices.Clone(f.list), nil
}

func TestEachRequestOfTheOwnerCountsWhatItMeans(t *testing.T) {
	t.Parallel()
	box := &batchBox{}
	e := newSignInEnv(t, func(a *App) { a.batches = box })
	a, ctx := e.a, t.Context()
	owner, other := auth.Principal{Kind: "owner"}, auth.Principal{Kind: auth.KindMember}
	tell := func(p auth.Principal, op, target string, status int) {
		a.countRequest(ctx, api.Event{Principal: p, Operation: op, Target: target, Status: status})
	}
	for step := range setupFlags {
		tell(other, "setup-step", step, http.StatusOK)
		tell(owner, "setup-step", step, http.StatusForbidden)
	}
	tell(owner, "settings-put", "appearance.theme", http.StatusOK)
	tell(owner, "net-rules-put", "", http.StatusOK)
	a.countChat(agent.SourceTask)
	e.until("the phone answers", a.Fleet.Ready)
	a.lookAtPhone(ctx, time.Now())
	got := values(sentNow(t, a, box))
	for k := range got {
		if strings.HasPrefix(k, "setup.step.") && k != ingest.KeySetupPower || k == ingest.KeyLookChanged || k == ingest.KeyNetRules || k == ingest.KeyChatsStarted {
			t.Errorf("%s was counted", k)
		}
	}
	if got[ingest.KeySetupPower] != 1 {
		t.Errorf("the phone answered: %v", got)
	}

	for step := range setupFlags {
		tell(owner, "setup-step", step, http.StatusOK)
	}
	tell(owner, "settings-put", "appearance.look", http.StatusNoContent)
	a.countChat(agent.SourceChat)
	a.countSizes(ctx)
	a.countSwap(true)
	a.countSwap(false)
	a.phoneRestored(ctx, "snap", nil)
	a.phoneRestored(ctx, "snap", errors.New("half"))
	b, err := a.Stats.Status(ctx)
	if err != nil || !b.On {
		t.Fatal(b, err)
	}
	if err := a.Stats.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	totals := totalsOf(t, a)
	for _, want := range []string{
		ingest.KeySetupAccess, ingest.KeySetupServices, ingest.KeySetupBackups, ingest.KeySetupAgent, ingest.KeySetupAllow, ingest.KeySetupStash,
		ingest.KeyLookChanged, ingest.KeyChatsStarted, ingest.KeyPhoneUpdates, ingest.KeyPhoneRollbacks, ingest.KeyBackupsRestored, ingest.KeyMachinesCount,
	} {
		if totals[want] != 1 {
			t.Errorf("%s: %d", want, totals[want])
		}
	}
}

func totalsOf(t *testing.T, a *App) map[string]int64 {
	t.Helper()
	conn, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.DB.ExecContext(t.Context(), "ATTACH DATABASE '"+a.Config.Path(stats.File)+"' AS s"); err != nil {
		t.Fatal(err)
	}
	r, err := conn.DB.QueryContext(t.Context(), "SELECT name, sum(total) FROM s.stats_totals GROUP BY name")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	out := map[string]int64{}
	for r.Next() {
		var name string
		var n int64
		if err := r.Scan(&name, &n); err != nil {
			t.Fatal(err)
		}
		out[name] = n
	}
	if err := r.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestTheListsOfTheContractAreThoseOfPopcan(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile("../../web/src/shell/sections.ts")
	if err != nil {
		t.Fatal(err)
	}
	_, after, _ := strings.Cut(string(b), "export type SectionId =\n")
	part, _, ok := strings.Cut(after, "\n\n")
	var sections []string
	for _, m := range regexp.MustCompile(`\| "([a-z]+)"`).FindAllStringSubmatch(part, -1) {
		// Nobody counts who looks for help, and the contract does not know Storage yet.
		if m[1] != "help" && m[1] != "storage" {
			sections = append(sections, m[1])
		}
	}
	want := ingest.Sections()
	slices.Sort(sections)
	slices.Sort(want)
	if !ok || !slices.Equal(sections, want) {
		t.Errorf("the panel has %v, the contract %v", sections, want)
	}
	if !slices.Equal(agent.ConnectCodes, ingest.AgentFaults()) {
		t.Errorf("%v, the contract has %v", agent.ConnectCodes, ingest.AgentFaults())
	}
	packs, err := shelf.FromPacks(first.Packs())
	if err != nil {
		t.Fatal(err)
	}
	var tested []serverapps.ServerApp
	for _, x := range packs {
		tested = append(tested, serverapps.ServerApp{ID: x.App.Name, Checked: serverapps.CheckedAsIs})
	}
	names := namesOfApps(append(tested, serverapps.ServerApp{ID: "own"}, serverapps.ServerApp{ID: "own2"}))
	if len(tested)+1 > ingest.MaxApps || len(names) != len(tested)+1 || !slices.Contains(names, ingest.Other) || slices.Contains(names, "own") {
		t.Errorf("a batch has room for %d names, there are %v", ingest.MaxApps, names)
	}
	batch := contractstest.Batch(1, "2026-12-30")
	batch.Server.Apps = names
	if err := batch.Validate(); err != nil {
		t.Error(err)
	}
}

func TestTheKindOfMachineIsAWordOfTheInstaller(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for text, want := range map[string]string{
		"LISTEN=:8080\nMACHINE=mac\n": "mac", "MACHINE='pc'\n": "pc", "MACHINE=server": "server",
		"MACHINE=\n": "unknown", "MACHINES_PORT=20001\n": "unknown", "MACHINE=Ann's MacBook\n": "unknown", "#MACHINE=mac\n": "unknown",
	} {
		file := filepath.Join(dir, "conf")
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := machineKind(file); got != want {
			t.Errorf("%q: %s", text, got)
		}
	}
	if got := machineKind(filepath.Join(dir, "none")); got != "unknown" {
		t.Error(got)
	}
}

func TestAPhoneThatIsUpCountsItsMinutes(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	a, ctx, now := e.a, t.Context(), time.Now()
	e.until("the phone answers", a.Fleet.Ready)
	for i := range 3 {
		a.lookAtPhone(ctx, now.Add(time.Duration(i)*time.Minute))
	}
	if err := a.Stats.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if got := totalsOf(t, a); got[ingest.KeyPhoneReadyMinutes] != 3 || got[ingest.KeyPhoneComebacks] != 0 || got["fail.phone.exited"] != 0 {
		t.Errorf("%v", got)
	}
}

func TestAPhoneThatDoesNotComeUpIsCountedByItsReason(t *testing.T) {
	t.Parallel()
	a := builtAt(t, t.TempDir())
	ctx, now := t.Context(), time.Now()
	if err := a.Fleet.Start(ctx); err == nil && a.Fleet.Ready() {
		t.Skip("this machine has a phone")
	}
	for i := range 40 {
		a.lookAtPhone(ctx, now.Add(time.Duration(i)*time.Minute))
	}
	if err := a.Stats.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	f, err := a.Fleet.Fault(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := totalsOf(t, a); f.Code != "" && got["fail.phone."+f.Code] == 0 || got[ingest.KeyPhoneReadyMinutes] != 0 {
		t.Errorf("%q: %v", f.Code, got)
	}
}

func TestAServerThatTakesItsRoleBackIsAnotherInstallation(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	cfg := config.Config{DataDir: t.TempDir()}
	anewStatistics(cfg)
	if _, err := os.Stat(cfg.Path(stats.File)); err == nil {
		t.Fatal("a file came out of nothing")
	}
	instance := func() string {
		conn, err := store.Open(ctx, ":memory:")
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		var s string
		if _, err := conn.DB.ExecContext(ctx, "ATTACH DATABASE '"+cfg.Path(stats.File)+"' AS s"); err != nil {
			t.Fatal(err)
		}
		if err := conn.DB.QueryRowContext(ctx, "SELECT instance FROM s.stats_state").Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	s, err := stats.Open(ctx, cfg.Path(stats.File), stats.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	was := instance()
	anewStatistics(cfg)
	if instance() == was {
		t.Fatal("both servers would send as one")
	}
	if err := os.WriteFile(cfg.Path(stats.File), []byte(strings.Repeat("broken ", 200)), 0o600); err != nil {
		t.Fatal(err)
	}
	anewStatistics(cfg)
	if _, err := os.Stat(cfg.Path(stats.File)); err == nil {
		t.Fatal("a file that cannot be renewed stays")
	}
}

func TestNothingWaitsForStatistics(t *testing.T) {
	t.Parallel()
	box := &batchBox{gone: true}
	e := newSignInEnv(t, func(a *App) { a.batches = box })
	a, ctx := e.a, t.Context()
	if err := a.Stats.Close(); err != nil {
		t.Fatal(err)
	}
	a.Stats.Mark(stats.AgentDay)
	a.lookForStats(ctx, time.Now())
	if _, err := a.Agents.Agent.Create(ctx, "Hello", agent.SourceChat, ""); err != nil {
		t.Fatal(err)
	}
	a.beginID(ctx)
	e.until("the phone answers", a.Fleet.Ready)
	if n, err := a.ownSkills(ctx); err != nil || n != 0 {
		t.Fatalf("%d skills beside the examples %v", n, err)
	}
	if _, err := a.Agents.Skills.Save(ctx, "own", map[string]string{"index.ts": "export const x = 1\n"}, "x", "Owner"); err == nil {
		if n, err := a.ownSkills(ctx); err != nil || n != 1 {
			t.Fatalf("%d skills %v", n, err)
		}
	}
}

func TestAServerThatBeganFromABackupSaysSoOnce(t *testing.T) {
	t.Parallel()
	ctx, dir := t.Context(), t.TempDir()
	apitest.SetUp(t, builtAt(t, dir).Store)
	for _, tt := range []struct {
		name        string
		came        bool
		opts        []Option
		moved, back int64
	}{
		{"another start", false, nil, 0, 0},
		{"a restore on the same server", false, []Option{WithRestored(1)}, 0, 1},
		{"an upload that was not restored", true, nil, 0, 1},
		{"a backup of another server", true, []Option{WithRestored(1)}, 1, 2},
		{"the start after it", false, nil, 1, 2},
	} {
		a, err := Build(ctx, config.Config{DataDir: dir, Listen: ":0"}, filepath.Join(dir, "popcan.db"), store.NopLogger(), append(tt.opts, WithBackupEngine(enginetest.NewFake()))...)
		if err != nil {
			t.Fatal(err)
		}
		if tt.came {
			a.movedTo("http://localhost:8080/setup")
			if err := a.Close(); err != nil {
				t.Fatal(err)
			}
			if a, err = Build(ctx, a.Config, filepath.Join(dir, "popcan.db"), store.NopLogger(), append(tt.opts, WithBackupEngine(enginetest.NewFake()))...); err != nil {
				t.Fatal(err)
			}
		}
		run, stop := context.WithCancel(ctx)
		stop()
		a.runStats(run)
		if err := a.Close(); err != nil {
			t.Fatal(err)
		}
		if got := totalsOf(t, a); got[ingest.KeyBackupsMovedIn] != tt.moved || got[ingest.KeyBackupsRestored] != tt.back {
			t.Errorf("%s: %v", tt.name, got)
		}
	}
}
