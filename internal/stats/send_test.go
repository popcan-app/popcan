package stats_test

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/contracts/contractstest"
	"github.com/popcan-app/contracts/id"
	"github.com/popcan-app/contracts/ingest"
	"github.com/popcan-app/contracts/sign"

	"github.com/popcan-app/popcan/internal/stats"
)

const day = 24 * time.Hour

// wire is the link to the fake edge, without the network.
type wire struct {
	mu   sync.Mutex
	edge *contractstest.Edge
	me   *id.Identity
	// former are the IDs the server had before and still can sign with, owes is what the service says of them.
	former map[string]*id.Identity
	owes   func(string) bool
	// down fails before a request arrives, deaf loses its answer.
	down, deaf bool
	tried      int
}

var errDown = errors.New("no network")

func (w *wire) PopID(context.Context) (string, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.me == nil {
		return "", false
	}
	return w.me.ID(), true
}

// change gives the server another ID, or none, as the keeper of the ID does.
func (w *wire) change(to *id.Identity) {
	w.mu.Lock()
	if w.me != nil {
		w.former[w.me.ID()] = w.me
	}
	w.me = to
	w.mu.Unlock()
	_ = w.Settle(context.Background())
}

func (w *wire) Settle(context.Context) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	for popID := range w.former {
		if w.me != nil && w.me.ID() == popID || !w.owes(popID) {
			delete(w.former, popID)
		}
	}
	return nil
}

func (w *wire) signer(popID string) *id.Identity {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.me != nil && w.me.ID() == popID {
		return w.me
	}
	return w.former[popID]
}

func (w *wire) do(ctx context.Context, by *id.Identity, path string, body []byte, signed func(*http.Request, sign.Signer)) (ingest.Answer, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.tried++
	if w.down {
		return ingest.Answer{}, errDown
	}
	r := httptest.NewRequestWithContext(ctx, http.MethodPost, path, strings.NewReader(string(body)))
	signed(r, by)
	rec := httptest.NewRecorder()
	w.edge.ServeHTTP(rec, r)
	if w.deaf {
		return ingest.Answer{}, errDown
	}
	return ingest.DecodeAnswer(rec.Code, rec.Body.Bytes())
}

func (w *wire) SendBatch(ctx context.Context, popID string, body []byte, at time.Time) (ingest.Answer, error) {
	return w.do(ctx, w.signer(popID), ingest.PathBatches, body, func(r *http.Request, s sign.Signer) { sign.SignRequest(r, s, body, at) })
}

func (w *wire) EraseStatistics(ctx context.Context, popID string, at time.Time) (ingest.Answer, error) {
	by := w.signer(popID)
	if by == nil {
		return ingest.Answer{}, stats.ErrNoID
	}
	return w.do(ctx, by, ingest.PathStatisticsDelete(popID), nil, func(r *http.Request, s sign.Signer) { _ = ingest.SignErasure(r, s, at) })
}

type rig struct {
	t *testing.T
	*stats.Service
	wire *wire
	// now is the clock of the server, off how far popcan.app is ahead of it.
	now time.Time
	off time.Duration
	o   stats.Options
	at  string
}

func rigged(t *testing.T) *rig {
	t.Helper()
	r := &rig{t: t, now: contractstest.Epoch(), at: filepath.Join(t.TempDir(), stats.File)}
	me := identity(t, 1)
	r.wire = &wire{me: me, former: map[string]*id.Identity{}, edge: contractstest.NewEdge(contractstest.Config{Now: func() time.Time { return r.now.Add(r.off) }})}
	r.o = stats.Options{
		Now: func() time.Time { return r.now }, Link: r.wire,
		About: func(context.Context) ingest.Server { return ingest.Server{Version: "1.0.0", Arch: ingest.ArchARM64} },
		Model: func(_ context.Context, name string) (string, bool) {
			name, ok := strings.CutPrefix(name, "listed-")
			return "m-" + name, ok
		},
	}
	r.Service = open(t, r.at, r.o)
	r.wire.owes = func(popID string) bool { return r.Owes(context.Background(), popID) }
	return r
}

func identity(t *testing.T, n int) *id.Identity {
	t.Helper()
	me, err := contractstest.Identity(n)
	if err != nil {
		t.Fatal(err)
	}
	return me
}

func (r *rig) restart() {
	r.t.Helper()
	if err := r.Close(); err != nil {
		r.t.Fatal(err)
	}
	r.Service = open(r.t, r.at, r.o)
}

func (r *rig) turn() {
	r.t.Helper()
	if err := r.Turn(r.t.Context()); err != nil {
		r.t.Fatal(err)
	}
}

// pass lets time go by, an hour a step.
func (r *rig) pass(d time.Duration) {
	r.t.Helper()
	for end := r.now.Add(d); r.now.Before(end); {
		r.now = r.now.Add(min(time.Hour, end.Sub(r.now)))
		r.turn()
	}
}

func (r *rig) batches() []ingest.Batch {
	var out []ingest.Batch
	for _, b := range r.wire.edge.Batches() {
		out = append(out, b.Batch)
	}
	return out
}

func (r *rig) sum(date, key string) int64 {
	n := int64(0)
	for _, b := range r.batches() {
		for _, d := range b.Days {
			if d.Date == date {
				n += d.Counters[key] + d.Models[key]
			}
		}
	}
	return n
}

func (r *rig) status() stats.StatsStatus {
	r.t.Helper()
	st, err := r.Status(r.t.Context())
	if err != nil {
		r.t.Fatal(err)
	}
	return st
}

func (r *rig) sent() []stats.StatsBatch {
	r.t.Helper()
	x, err := r.Sent(r.t.Context())
	if err != nil {
		r.t.Fatal(err)
	}
	return x.Items
}

const first, second = "2026-12-05", "2026-12-06"

func TestNothingLeavesInTheFirstDayAndThenOneBatchADay(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	r.Mark(stats.AgentDay)
	r.Opened("achievements", true)
	r.pass(day - time.Second)
	if r.wire.tried != 0 {
		t.Fatal("something was sent in the first 24 hours")
	}
	r.SendSoon()
	r.pass(time.Second)
	if n := len(r.batches()); n != 1 {
		t.Fatalf("%d batches when the page of achievements waited", n)
	}
	for range 10 {
		r.Mark(stats.AgentDay)
		r.pass(day)
	}
	r.pass(day)
	n := len(r.batches())
	if n < 9 || n > 12 {
		t.Fatalf("%d batches in eleven days", n)
	}
	seen := map[string]bool{}
	for i, b := range r.batches() {
		if b.Seq != int64(i+1) || b.Instance != r.batches()[0].Instance {
			t.Fatalf("%+v", b)
		}
		for _, d := range b.Days {
			if d.Counters[ingest.KeyAgentDay] == 1 && seen[d.Date] {
				t.Fatalf("%s says yes twice", d.Date)
			}
			seen[d.Date] = seen[d.Date] || d.Counters[ingest.KeyAgentDay] == 1
		}
	}
	if len(seen) < 9 {
		t.Fatalf("%v", seen)
	}
}

func TestADailyBatchHoldsOnlyDaysThatAreOver(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	for range 4 {
		r.Add(stats.TasksRuns, 1)
		r.pass(day)
	}
	for _, b := range r.wire.edge.Batches() {
		for _, d := range b.Batch.Days {
			if d.Date >= b.SignedAt.UTC().Format(time.DateOnly) {
				t.Fatalf("%s went out at %s", d.Date, b.SignedAt)
			}
		}
	}
}

func TestSecondBatchOfADayBringsTheDifferenceOfRoundedTotals(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	r.now = r.now.Add(day)
	date := r.now.Format(time.DateOnly)
	send := func(n int) {
		t.Helper()
		r.SendSoon()
		r.turn()
		if got := len(r.batches()); got != n {
			t.Fatalf("%d batches, want %d", got, n)
		}
		r.now = r.now.Add(61 * time.Minute)
	}
	r.Add(stats.TasksRuns, 7)
	r.Add(stats.PhoneReadyMinutes, 119)
	r.Highest(stats.PhoneApps, 11)
	r.Mark(stats.UsedCall)
	r.Tokens("claude", "listed-a", 15_000)
	send(1)
	r.Add(stats.TasksRuns, 2)
	send(1)
	r.Add(stats.TasksRuns, 2)
	r.Add(stats.PhoneReadyMinutes, 1)
	r.Highest(stats.PhoneApps, 16)
	r.Mark(stats.UsedCall)
	r.Tokens("claude", "listed-a", 6_000)
	send(2)
	got := r.batches()
	want := []ingest.Day{
		{
			Date:     date,
			Counters: map[string]int64{ingest.KeyTasksRuns: 10, ingest.KeyPhoneReadyMinutes: 60, ingest.KeyUsedCalls: 1, "agent.tokens.claude": 20_000},
			Models:   map[string]int64{"m-a": 20_000}, Gauges: map[string]int64{ingest.KeyPhoneApps: 15},
		},
		{
			Date:     date,
			Counters: map[string]int64{ingest.KeyTasksRuns: 10, ingest.KeyPhoneReadyMinutes: 60, "agent.tokens.claude": 10_000},
			Models:   map[string]int64{"m-a": 10_000}, Gauges: map[string]int64{ingest.KeyPhoneApps: 20},
		},
	}
	for i := range want {
		same(t, got[i].Days[len(got[i].Days)-1], want[i])
	}
}

func same(t *testing.T, got, want ingest.Day) {
	t.Helper()
	if got.Date != want.Date || !maps.Equal(got.Counters, want.Counters) || !maps.Equal(got.Models, want.Models) || !maps.Equal(got.Gauges, want.Gauges) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
}

func TestEveryLimitOfTheContractHolds(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	for i := range 2000 {
		r.Add(stats.PhoneReadyMinutes, 1)
		r.Add(stats.BackupsRestored, 1)
		r.Add(stats.SkillsRunsOK, 10)
		r.Add(stats.RepairsDone, 1)
		r.Mark(stats.UsedMCP)
		r.Highest(stats.MachinesCount, int64(i))
		r.Tokens("codex", "own-"+strconv.Itoa(i), 400_000_000)
	}
	r.Add(stats.SkillsRuns, 12)
	r.pass(2 * day)
	d := r.batches()[0].Days[0]
	same(t, d, ingest.Day{
		Date: first,
		Counters: map[string]int64{
			ingest.KeyPhoneReadyMinutes: 1440, ingest.KeyBackupsRestored: 4, ingest.KeySkillsRuns: 12, ingest.KeySkillsRunsOK: 12,
			ingest.KeyRepairsDone: 100, ingest.KeyUsedMCP: 1, "agent.tokens.codex": ingest.MaxTokens,
		},
		Models: map[string]int64{ingest.Other: ingest.MaxTokens}, Gauges: map[string]int64{ingest.KeyMachinesCount: 16},
	})
}

func TestADayNamesSevenModelsAndTheRestTogether(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	r.now = r.now.Add(day)
	date := r.now.Format(time.DateOnly)
	for i := range 9 {
		r.Tokens("claude", "listed-"+strconv.Itoa(i), int64(i+1)*10_000)
	}
	r.Tokens("compatible", "my-secret-model", 10_000)
	r.SendSoon()
	r.turn()
	r.now = r.now.Add(2 * time.Hour)
	r.Tokens("claude", "listed-0", 900_000)
	r.Tokens("claude", "listed-new", 900_000)
	r.SendSoon()
	r.turn()
	names := map[string]bool{}
	for _, b := range r.batches() {
		for _, d := range b.Days {
			for name := range d.Models {
				names[name] = true
			}
		}
	}
	if len(names) != ingest.MaxModels || !names[ingest.Other] || names["m-0"] || names["m-new"] || !names["m-8"] {
		t.Fatalf("%v", names)
	}
	if got := r.sum(date, ingest.Other); got != 1_840_000 {
		t.Fatalf("other is %d", got)
	}
}

func TestTheSameBatchGoesOutAgainUntilItIsTaken(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	r.Add(stats.TasksRuns, 3)
	r.wire.deaf = true
	r.pass(2*day + 2*time.Hour)
	if r.wire.tried < 2 || len(r.batches()) != 1 || len(r.sent()) != 0 {
		t.Fatalf("%d tries, %d batches", r.wire.tried, len(r.batches()))
	}
	r.restart()
	r.wire.deaf = false
	r.pass(8 * time.Hour)
	if n := len(r.sent()); n != 1 || r.sent()[0].Seq != 1 {
		t.Fatalf("%+v", r.sent())
	}
	if got := string(r.wire.edge.Batches()[0].Body); got != r.sent()[0].Body {
		t.Fatalf("shown  %s\nsent   %s", r.sent()[0].Body, got)
	}
	if got := r.sum(first, ingest.KeyTasksRuns); got != 10 {
		t.Fatal(got)
	}
}

func TestPopcanAppSaysWhenToComeAgain(t *testing.T) {
	t.Parallel()
	for _, kind := range []ingest.ErrorKind{ingest.KindRateLimited, ingest.KindUnavailable} {
		r := rigged(t)
		r.Mark(stats.UsedSMS)
		r.now = r.now.Add(day)
		r.wire.edge.FailNext(kind, 3*time.Hour, 1)
		r.SendSoon()
		r.turn()
		r.restart()
		r.now = r.now.Add(3*time.Hour - time.Second)
		r.SendSoon()
		r.turn()
		if r.wire.tried != 1 {
			t.Fatalf("%s: asked again too early", kind)
		}
		r.now = r.now.Add(time.Second)
		r.turn()
		if len(r.batches()) != 1 || r.batches()[0].Seq != 1 {
			t.Fatalf("%s: %+v", kind, r.batches())
		}
	}
}

func TestAWrongClockWaits(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	r.Mark(stats.UsedSMS)
	r.off = 3 * time.Hour
	r.pass(3 * day)
	if len(r.batches()) != 0 || r.wire.tried == 0 || r.wire.tried > 50 {
		t.Fatalf("%d tries", r.wire.tried)
	}
	r.off = 0
	r.pass(2 * time.Hour)
	if r.sum(first, ingest.KeyUsedSMS) != 1 {
		t.Fatalf("%+v", r.batches())
	}
}

func TestAnIDThatIsGoneEndsSending(t *testing.T) {
	t.Parallel()
	for name, end := range map[string]func(*rig){
		"deleted": func(r *rig) { r.wire.edge.Delete(r.wire.me.ID()) },
		"merged":  func(r *rig) { r.wire.edge.Merge(r.wire.me.ID(), identity(r.t, 2).ID()) },
	} {
		t.Run(name, func(t *testing.T) {
			r := rigged(t)
			r.Mark(stats.SetupPower)
			r.pass(2 * day)
			before := r.batches()[0].Instance
			end(r)
			r.Mark(stats.UsedSMS)
			r.pass(5 * day)
			if tried := r.wire.tried; tried > 5 || len(r.batches()) > 3 {
				t.Fatalf("%d tries", tried)
			}
			tried := r.wire.tried
			r.restart()
			r.pass(3 * day)
			if r.wire.tried != tried {
				t.Fatal("asked again")
			}
			r.wire.me = identity(t, 3)
			r.turn()
			n := len(r.batches())
			r.Mark(stats.SetupPower)
			r.pass(3 * day)
			for _, b := range r.wire.edge.Batches()[n:] {
				if b.ID != r.wire.me.ID() || b.Batch.Instance == before || b.Batch.Days[0].Date < "2026-12-14" {
					t.Fatalf("%+v", b.Batch)
				}
			}
			if len(r.batches()) == n {
				t.Fatal("nothing goes out under the new ID")
			}
		})
	}
}

func TestAnotherIDBeforeTheFirstBatchKeepsTheCounts(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	r.Mark(stats.SetupPower)
	r.turn()
	r.wire.me = identity(t, 2)
	r.pass(2 * day)
	if r.sum(first, ingest.KeySetupPower) != 1 {
		t.Fatalf("%+v", r.batches())
	}
}

func TestABatchPopcanAppCannotReadIsDropped(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	r.Mark(stats.UsedSMS)
	r.now = r.now.Add(day)
	r.wire.edge.FailNext(ingest.KindShape, 0, 1)
	r.SendSoon()
	r.turn()
	r.Mark(stats.UsedCall)
	r.pass(3 * day)
	if r.sum(first, ingest.KeyUsedSMS) != 0 || r.sum(second, ingest.KeyUsedCalls) != 1 || r.batches()[0].Seq != 2 {
		t.Fatalf("%+v", r.batches())
	}
}

func TestALongTimeWithoutANetwork(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	r.wire.down = true
	for range 120 {
		r.Add(stats.TasksRuns, 1)
		r.pass(day)
	}
	r.wire.down = false
	r.pass(2 * day)
	days := map[string]int{}
	for _, b := range r.batches() {
		if len(b.Days) > ingest.MaxDays {
			t.Fatalf("%d days in a batch", len(b.Days))
		}
		for i, d := range b.Days {
			if i > 0 && b.Days[i-1].Date >= d.Date {
				t.Fatal("the days are not in order")
			}
			days[d.Date]++
		}
	}
	if len(days) < 88 || len(days) > 92 {
		t.Fatalf("%d days", len(days))
	}
	for date, n := range days {
		if n != 1 {
			t.Fatalf("%s went out %d times", date, n)
		}
	}
}

func TestOffMeansOff(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	r.now = r.now.Add(day)
	r.Add(stats.TasksRuns, 3)
	r.SendSoon()
	r.turn()
	r.Add(stats.TasksRuns, 30)
	r.Mark(stats.UsedCall)
	if err := r.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := r.Switch(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	r.Mark(stats.UsedSMS)
	r.SendSoon()
	tried := r.wire.tried
	r.restart()
	r.Mark(stats.UsedSMS)
	r.pass(2 * time.Hour)
	if r.wire.tried != tried || r.status().On || r.status().Off != stats.OffOwner {
		t.Fatalf("%+v", r.status())
	}
	if len(r.sent()) != 1 {
		t.Fatal("what was sent is not shown any more")
	}
	if err := r.Switch(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	r.Add(stats.TasksRuns, 9)
	r.pass(3 * day)
	if r.sum(second, ingest.KeyTasksRuns) != 20 || r.sum(second, ingest.KeyUsedSMS)+r.sum(second, ingest.KeyUsedCalls) != 0 {
		t.Fatalf("%+v", r.batches())
	}
}

func TestWhoeverStartsTheServerTurnsCountingOff(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	r.Mark(stats.UsedCall)
	r.o.Off = stats.OffServer
	r.restart()
	r.Mark(stats.UsedSMS)
	r.pass(3 * day)
	if r.wire.tried != 0 {
		t.Fatal("sent")
	}
	r.o.Off = ""
	r.restart()
	r.pass(3 * day)
	if r.sum(first, ingest.KeyUsedCalls)+r.sum(first, ingest.KeyUsedSMS) != 0 {
		t.Fatalf("%+v", r.batches())
	}
}

type choice struct{ off bool }

func (c *choice) Off(context.Context) (bool, error) { return c.off, nil }
func (c *choice) SetOff(_ context.Context, off bool) error {
	c.off = off
	return nil
}

func TestAServerFromABackupKeepsTheOwnersNo(t *testing.T) {
	t.Parallel()
	kept := &choice{}
	r := rigged(t)
	r.o.Choice = kept
	r.restart()
	if err := r.Switch(t.Context(), false); err != nil || !kept.off {
		t.Fatal(err)
	}
	r.at = filepath.Join(t.TempDir(), stats.File)
	r.restart()
	if st := r.status(); st.On || st.Off != stats.OffOwner {
		t.Fatalf("%+v", st)
	}
	r.Mark(stats.UsedCall)
	r.pass(3 * day)
	if r.wire.tried != 0 {
		t.Fatal("sent")
	}
	if err := r.Switch(t.Context(), true); err != nil || kept.off || !r.status().On {
		t.Fatal(err)
	}
}

func TestErasing(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	r.now = r.now.Add(day)
	date := r.now.Format(time.DateOnly)
	r.Mark(stats.UsedSMS)
	r.SendSoon()
	r.turn()
	instance := r.batches()[0].Instance
	r.Mark(stats.UsedCall)
	if err := r.Erase(t.Context()); err != nil {
		t.Fatal(err)
	}
	if st := r.status(); st.Erasing || st.ErasedAt != r.now.Unix() || st.SentAt != 0 || !st.On {
		t.Fatalf("%+v", st)
	}
	if len(r.batches()) != 0 || len(r.sent()) != 0 {
		t.Fatal("something is left")
	}
	r.now = r.now.Add(-30 * time.Minute)
	r.off = 30 * time.Minute
	r.restart()
	r.Mark(stats.UsedMCP)
	r.SendSoon()
	r.turn()
	r.off = 0
	r.now = r.now.Add(2 * time.Hour)
	r.SendSoon()
	r.turn()
	got := r.wire.edge.Batches()
	if len(got) == 0 {
		t.Fatal("nothing arrives after the deletion")
	}
	for _, b := range got {
		if b.SignedAt.Unix() <= r.status().ErasedAt || b.Batch.Instance != instance || b.Batch.Seq < 2 {
			t.Fatalf("%+v", b)
		}
	}
	if r.sum(date, ingest.KeyUsedMCP) != 1 || r.sum(date, ingest.KeyUsedCalls)+r.sum(date, ingest.KeyUsedSMS) != 0 {
		t.Fatalf("%+v", r.batches())
	}
}

func TestADeletionCoversWhatWasSignedBeforeTheClockWasSetBack(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	r.now = r.now.Add(day)
	r.Mark(stats.UsedSMS)
	r.SendSoon()
	r.turn()
	r.now = r.now.Add(-5 * time.Minute)
	r.off = 5 * time.Minute
	if err := r.Erase(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(r.batches()) != 0 {
		t.Fatal("a batch outlived the deletion")
	}
}

func TestADeletionWaitsForPopcanAppAlsoWhileStatisticsAreOff(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	r.now = r.now.Add(day)
	r.Mark(stats.UsedSMS)
	r.SendSoon()
	r.turn()
	r.wire.down = true
	if err := r.Erase(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := r.Switch(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	if !r.status().Erasing {
		t.Fatal("not waiting")
	}
	r.restart()
	r.wire.down = false
	r.pass(8 * time.Hour)
	if st := r.status(); st.Erasing || st.ErasedAt == 0 || len(r.batches()) != 0 {
		t.Fatalf("%+v", st)
	}
	requests := len(r.wire.edge.Requests())
	r.pass(3 * day)
	if len(r.wire.edge.Requests()) != requests || requests != 1 {
		t.Fatal("asked again")
	}
}

func TestADeletionNeedsAnID(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	r.wire.me = nil
	if err := r.Erase(t.Context()); !errors.Is(err, stats.ErrNoID) {
		t.Fatal(err)
	}
	r.o.Off = stats.OffLink
	r.restart()
	if err := r.Erase(t.Context()); !errors.Is(err, stats.ErrOff) {
		t.Fatal(err)
	}
}

func TestAClockThatWasNeverSetDoesNotEndTheFirstDay(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	r.at = filepath.Join(t.TempDir(), stats.File)
	right := r.now
	r.now = time.Unix(1000, 0)
	r.restart()
	r.Mark(stats.UsedCall)
	r.turn()
	r.now = right
	r.SendSoon()
	r.pass(day - time.Minute)
	if r.wire.tried != 0 {
		t.Fatal("sent within a day of the setup")
	}
	r.pass(2 * day)
	for _, b := range r.batches() {
		for _, d := range b.Days {
			if d.Date < first {
				t.Fatalf("%+v", d)
			}
		}
	}
}

func TestOnlyTheLastBatchesAreKept(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	for range stats.Kept + 10 {
		r.Mark(stats.UsedCall)
		r.pass(day)
	}
	got := r.sent()
	if len(got) != stats.Kept || got[0].Seq != int64(len(r.batches())) {
		t.Fatalf("%d kept", len(got))
	}
	taken := r.wire.edge.Batches()
	for i, b := range got {
		if string(taken[len(taken)-1-i].Body) != b.Body {
			t.Fatalf("batch %d is not what was sent", b.Seq)
		}
		if !json.Valid([]byte(b.Body)) {
			t.Fatal(b.Body)
		}
	}
}

func TestAnOlderCopyBecomesAnotherInstallation(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	r.Mark(stats.UsedCall)
	r.pass(2 * day)
	before := r.batches()[0].Instance
	r.Mark(stats.UsedSMS)
	if err := r.Renew(t.Context()); err != nil {
		t.Fatal(err)
	}
	r.Mark(stats.UsedCall)
	r.pass(2 * day)
	last := r.batches()[len(r.batches())-1]
	if last.Instance == before || last.Days[0].Counters[ingest.KeyUsedSMS] != 0 {
		t.Fatalf("%+v", last)
	}
}

func TestAFileThatCannotBeWrittenLosesNothingAtOnce(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	r.Add(stats.TasksRuns, 3)
	gone, stop := context.WithCancel(t.Context())
	stop()
	if err := r.Flush(gone); err == nil {
		t.Fatal("written without a context")
	}
	r.Add(stats.TasksRuns, 8)
	r.pass(2 * day)
	if got := r.sum(first, ingest.KeyTasksRuns); got != 20 {
		t.Fatal(got)
	}
}

func TestCountingFromEverywhereAtOnce(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 200 {
				r.Add(stats.SkillsRuns, 1)
				r.Tokens("claude", "listed-a", 100)
				r.Mark(stats.SetupPower)
				_ = r.Flush(t.Context())
			}
		})
	}
	wg.Wait()
	r.pass(2 * day)
	if r.sum(first, ingest.KeySkillsRuns) != 1600 || r.sum(first, "m-a") != 160_000 || r.sum(first, ingest.KeySetupPower) != 1 {
		t.Fatalf("%+v", r.batches())
	}
}

func TestRebooted(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	for i, x := range []struct {
		boot string
		want bool
	}{{"a", false}, {"a", false}, {"b", true}, {"", false}, {"b", false}} {
		if got, err := r.Rebooted(t.Context(), x.boot); err != nil || got != x.want {
			t.Fatalf("%d: %v %v", i, got, err)
		}
	}
}

// slow is a link whose request hangs until it is given up.
type slow struct {
	*wire
	began chan struct{}
}

func (s slow) SendBatch(ctx context.Context, _ string, _ []byte, _ time.Time) (ingest.Answer, error) {
	close(s.began)
	<-ctx.Done()
	return ingest.Answer{}, ctx.Err()
}

func TestOffEndsABatchThatIsOnItsWay(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	link := slow{r.wire, make(chan struct{})}
	r.o.Link = link
	r.restart()
	r.now = r.now.Add(day)
	r.Mark(stats.UsedSMS)
	r.SendSoon()
	turned := make(chan error, 1)
	go func() { turned <- r.Turn(t.Context()) }()
	<-link.began
	if err := r.Switch(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	if err := <-turned; err != nil {
		t.Fatal(err)
	}
	r.o.Link = r.wire
	r.restart()
	r.pass(2 * day)
	if r.wire.tried != 0 {
		t.Fatal("sent while off")
	}
	if len(r.sent()) != 1 {
		t.Fatal("a batch that may have arrived is not shown")
	}
}

func TestOffShowsWhatMayHaveArrived(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name       string
		deaf, busy bool
		shown      int
	}{{name: "no answer", deaf: true, shown: 1}, {name: "refused", busy: true}} {
		r := rigged(t)
		r.now = r.now.Add(day)
		r.Mark(stats.UsedSMS)
		r.wire.deaf = c.deaf
		if c.busy {
			r.wire.edge.FailNext(ingest.KindUnavailable, time.Hour, 1)
		}
		r.SendSoon()
		r.turn()
		if err := r.Switch(t.Context(), false); err != nil {
			t.Fatal(err)
		}
		tried := r.wire.tried
		r.wire.deaf = false
		r.pass(2 * day)
		if len(r.sent()) != c.shown || r.wire.tried != tried || tried != 1 {
			t.Fatalf("%s: %+v, %d tries", c.name, r.sent(), r.wire.tried)
		}
		if err := r.Switch(t.Context(), true); err != nil {
			t.Fatal(err)
		}
		r.Mark(stats.UsedCall)
		r.pass(2 * day)
		if got := r.batches(); got[len(got)-1].Seq != 2 {
			t.Fatalf("%s: seq %d", c.name, got[len(got)-1].Seq)
		}
	}
}

func TestAClockSetForwardDoesNotShortenTheFirstDay(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	var passed time.Duration
	r.o.Passed = func() time.Duration { return passed }
	r.at = filepath.Join(t.TempDir(), stats.File)
	r.restart()
	r.Mark(stats.UsedSMS)
	r.turn()
	step := func(d time.Duration) {
		for end := passed + d; passed < end; r.turn() {
			passed += time.Hour
			r.now = r.now.Add(time.Hour)
			r.SendSoon()
		}
	}
	step(2 * time.Hour)
	r.now = r.now.Add(10 * day)
	step(21 * time.Hour)
	if r.wire.tried != 0 {
		t.Fatal("sent within a day of the setup")
	}
	step(2 * time.Hour)
	if len(r.batches()) != 1 {
		t.Fatalf("%d batches", len(r.batches()))
	}
	r.now = r.now.Add(-10 * day)
	r.turn()
	r.now = r.now.Add(10 * day)
	r.Mark(stats.UsedCall)
	step(3 * time.Hour)
	seqs := r.batches()
	for i, b := range seqs {
		if b.Seq != int64(i+1) {
			t.Fatalf("batch %d has the number %d", i, b.Seq)
		}
	}
}
