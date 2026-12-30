package stats

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/popcan-app/contracts/ingest"

	"github.com/popcan-app/popcan/internal/stats/statsdb"
)

// maxNamed leaves one of the names of a day to ingest.Other.
const maxNamed = ingest.MaxModels - 1

var errNothing = errors.New("stats: nothing to send")

// prepare writes the next batch, with its number and what it holds noted as sent, in one step: it goes out as it is until
// popcan.app took it. withToday is for whoever waits for a reward; otherwise a day goes out once it is over.
func (s *Service) prepare(ctx context.Context, withToday bool) error {
	now := s.o.Now().UTC()
	last := now
	if !withToday {
		last = now.AddDate(0, 0, -1)
	}
	about := s.about(ctx)
	return s.tx(ctx, func(q *statsdb.Queries) error {
		rows, err := q.Totals(ctx, statsdb.TotalsParams{First: dayOf(now.AddDate(0, 0, -ingest.MaxPastDays)), Last: dayOf(last)})
		if err != nil {
			return err
		}
		st, err := q.State(ctx)
		if err != nil {
			return err
		}
		b := ingest.Batch{V: ingest.Version, Instance: st.Instance, Seq: st.Seq + 1, Server: about}
		for len(rows) > 0 && len(b.Days) < ingest.MaxDays {
			end := slices.IndexFunc(rows, func(r statsdb.StatsTotal) bool { return r.Day != rows[0].Day })
			if end < 0 {
				end = len(rows)
			}
			d, sent := s.since(rows[:end])
			rows = rows[end:]
			if len(sent) == 0 {
				continue
			}
			b.Days = append(b.Days, d)
			for _, p := range sent {
				if err := q.PutSent(ctx, p); err != nil {
					return err
				}
			}
		}
		if len(b.Days) == 0 {
			return errNothing
		}
		if err := errors.Join(b.Validate(), b.ValidateDates(now)); err != nil {
			return err
		}
		body, err := json.Marshal(b)
		if err != nil {
			return err
		}
		st.Seq = b.Seq
		return errors.Join(save(ctx, q, st), q.PutBatch(ctx, statsdb.PutBatchParams{Seq: b.Seq, Body: body, MadeAt: now.Unix()}))
	})
}

// since is what a day brings since the last batch: the difference of two rounded totals, and of a gauge its highest value.
func (s *Service) since(rows []statsdb.StatsTotal) (ingest.Day, []statsdb.PutSentParams) {
	date := rows[0].Day
	now := ingest.Day{Date: date, Counters: map[string]int64{}, Gauges: map[string]int64{}, Models: modelsOf(rows)}
	before := map[cell]int64{}
	for _, r := range rows {
		before[cell{date, r.Kind, r.Name}] = r.Sent
		k, known := s.keys[r.Name]
		switch {
		case r.Kind == kindCounter && known && k.Kind != ingest.Gauge:
			now.Counters[r.Name] = k.Round(r.Total)
		case r.Kind == kindGauge && known && k.Kind == ingest.Gauge:
			now.Gauges[r.Name] = k.Round(r.Total)
		}
	}
	ingest.Clip(&now)
	out := ingest.Day{Date: date, Counters: map[string]int64{}, Gauges: map[string]int64{}, Models: map[string]int64{}}
	var sent []statsdb.PutSentParams
	step := func(kind string, from, to map[string]int64) {
		for _, name := range slices.Sorted(maps.Keys(from)) {
			was, had := before[cell{date, kind, name}]
			if !had && kind == kindGauge {
				was = -1
			}
			v := from[name]
			if v <= was {
				continue
			}
			to[name] = v
			if kind != kindGauge {
				to[name] = v - was
			}
			sent = append(sent, statsdb.PutSentParams{Day: date, Kind: kind, Name: name, Sent: v})
		}
	}
	step(kindCounter, now.Counters, out.Counters)
	step(kindModel, now.Models, out.Models)
	step(kindGauge, now.Gauges, out.Gauges)
	return out, sent
}

// modelsOf names at most maxNamed models of a day and adds up the rest. A model that was named once that day stays, so
// that all batches of the day together keep to the limit.
func modelsOf(rows []statsdb.StatsTotal) map[string]int64 {
	other := int64(0)
	var named []statsdb.StatsTotal
	for _, r := range rows {
		switch {
		case r.Kind != kindModel:
		case r.Name == ingest.Other:
			other += r.Total
		default:
			named = append(named, r)
		}
	}
	slices.SortStableFunc(named, func(a, b statsdb.StatsTotal) int {
		if a.Sent > 0 != (b.Sent > 0) {
			return cmp.Compare(b.Sent, a.Sent)
		}
		return cmp.Or(cmp.Compare(b.Total, a.Total), cmp.Compare(a.Name, b.Name))
	})
	out := map[string]int64{}
	for i, r := range named {
		if i < maxNamed {
			out[r.Name] = ingest.RoundTokens(r.Total)
			continue
		}
		other += r.Total
	}
	if other > 0 {
		out[ingest.Other] = ingest.RoundTokens(other)
	}
	return out
}

// about is what a batch says of the server. What does not have the form of the contract is left out.
func (s *Service) about(ctx context.Context) ingest.Server {
	var a ingest.Server
	if s.o.About != nil {
		a = s.o.About(ctx)
	}
	ok := func(x ingest.Server) bool {
		day := ingest.Day{Date: "2026-01-01"}
		return ingest.Batch{V: ingest.Version, Instance: "in_00000000", Seq: 1, Server: x, Days: []ingest.Day{day}}.Validate() == nil
	}
	sound := ingest.Server{Version: unknownVersion, Arch: ingest.ArchAMD64, Kind: ingest.MachineUnknown}
	if x := (ingest.Server{Version: a.Version, Arch: sound.Arch, Kind: sound.Kind}); !ok(x) {
		a.Version = unknownVersion
	}
	if !slices.Contains(ingest.Machines(), a.Kind) {
		a.Kind = ingest.MachineUnknown
	}
	slices.Sort(a.Apps)
	a.Apps = slices.Compact(a.Apps)
	a.Apps = slices.DeleteFunc(a.Apps, func(app string) bool {
		x := sound
		x.Apps = []string{app}
		return !ok(x)
	})
	if len(a.Apps) > ingest.MaxApps {
		a.Apps = nil
	}
	return a
}

const unknownVersion = "unknown"

func save(ctx context.Context, q *statsdb.Queries, st statsdb.StatsState) error {
	return q.SaveState(ctx, statsdb.SaveStateParams{
		Instance: st.Instance, Seq: st.Seq, Enabled: st.Enabled, BeganAt: st.BeganAt, NextAt: st.NextAt, EraseAskedAt: st.EraseAskedAt,
		ErasedAt: st.ErasedAt, SignedAt: st.SignedAt, HoldUntil: st.HoldUntil, PopID: st.PopID, StoppedFor: st.StoppedFor, Boot: st.Boot,
	})
}

func startOfDay(t time.Time) time.Time { return t.UTC().Truncate(24 * time.Hour) }
