package helper

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

// runs is an engine that only remembers what it was asked for. With begun it goes on until it is ended.
type runs struct {
	engine.Engine
	begun chan struct{}
	err   error

	mu   sync.Mutex
	area engine.Area
	from string
	to   string
}

func (r *runs) run(ctx context.Context, a engine.Area, from, to string) error {
	r.mu.Lock()
	r.area, r.from, r.to = a, from, to
	r.mu.Unlock()
	if r.begun != nil {
		r.begun <- struct{}{}
		<-ctx.Done()
		return engine.ErrInterrupted
	}
	return r.err
}

func (r *runs) Backup(ctx context.Context, a engine.Area, src engine.Source, tags []string, said func(engine.Progress)) (engine.Snapshot, error) {
	said(engine.Progress{Bytes: 1, TotalBytes: 2})
	return engine.Snapshot{ID: strings.Repeat("a", 64), Tags: tags, At: src.At, Files: 3, Size: 4, Unread: 5}, r.run(ctx, a, src.Volume, "")
}

func (r *runs) Restore(ctx context.Context, a engine.Area, snapshot, _ string, to engine.Target, _ func(engine.Progress)) error {
	return r.run(ctx, a, snapshot, to.Volume)
}

func withRun(t *testing.T, p place) any {
	a, ok := withCopy(t, p).(wire.Phone)
	if !ok {
		t.Fatal("no copy")
	}
	return aRun(a.Snapshot)
}

func aRun(snapshot string) wire.Phone {
	return phone(wire.Phone{Snapshot: snapshot, Backup: &wire.Backup{
		Run: ids.New(wire.RunID), Password: strings.Repeat("p", 40), Hint: strings.Repeat("b", 64), Tags: []string{"popcan.format:3"},
		At: time.Unix(1_800_000_000, 0).UTC(), Snapshot: strings.Repeat("c", 64),
	}})
}

func engined(t *testing.T, r *runs) (place, *Helper) {
	t.Helper()
	p := bonded(t)
	p.o.Backups = func(Dial) engine.Engine { return r }
	copied(t, p)
	return p, p.start(t)
}

func TestACopyGoesToTheBackupsOfTheMainMachine(t *testing.T) {
	t.Parallel()
	r := &runs{err: engine.ErrPartly}
	p, h := engined(t, r)
	args := withRun(t, p)
	a, _ := args.(wire.Phone)
	got, err := wire.Hear[wire.Saved](done(t, h, order(t, wire.PhoneSave, args)).Answer)
	if err != nil || got != (wire.Saved{Snapshot: strings.Repeat("a", 64), Files: 3, Size: 4, Unread: 5}) {
		t.Fatalf("%+v %v", got, err)
	}
	volume := p.phone.SnapshotVolume("phone", a.Snapshot)
	if r.from != volume || r.area.Reach.URL != "rest:http://10.77.0.1:7420/"+a.Backup.Run+"/" || r.area.Hint != a.Backup.Hint || r.area.Key.Open() != a.Backup.Password || r.area.Check() != nil {
		t.Errorf("%+v from %q", r.area, r.from)
	}
	r.err = nil
	done(t, h, order(t, wire.PhoneBring, args))
	if r.from != a.Backup.Snapshot || r.to != volume {
		t.Errorf("%q to %q", r.from, r.to)
	}
}

func TestARunOnTheBackupsNeedsACopyThatIsThere(t *testing.T) {
	t.Parallel()
	r := &runs{}
	p, h := engined(t, r)
	a, _ := withRun(t, p).(wire.Phone)
	a.Snapshot = "sunknown"
	if _, err := wire.Hear[wire.Saved](ended(t, h, order(t, wire.PhoneSave, a)).Answer); !errors.Is(err, devices.ErrNotFound) || r.from != "" {
		t.Error(err, r.from)
	}
	for _, bad := range []func(*wire.Backup){
		func(b *wire.Backup) { b.Run = "../popcan" }, func(b *wire.Backup) { b.Password = "short" }, func(b *wire.Backup) { b.Hint = "" },
		func(b *wire.Backup) { b.Tags = []string{"a,b"} }, func(b *wire.Backup) { b.At = time.Time{} },
	} {
		a, _ := withRun(t, p).(wire.Phone)
		bad(a.Backup)
		b, err := json.Marshal(a)
		if err != nil {
			t.Fatal(err)
		}
		o := order(t, wire.PhoneStart, phone(wire.Phone{}))
		o.Kind, o.Args = wire.PhoneSave, b
		if o.Check() == nil {
			t.Errorf("%+v is an order", a.Backup)
		}
	}
}

func TestARunEndsBeforeItsCopyGoes(t *testing.T) {
	t.Parallel()
	for _, last := range []wire.Kind{wire.PhoneCopyRemove, wire.PhoneDelete, wire.PhoneSave} {
		t.Run(string(last), func(t *testing.T) {
			t.Parallel()
			r := &runs{begun: make(chan struct{}, 2)}
			p, h := engined(t, r)
			args := withRun(t, p)
			first := order(t, wire.PhoneSave, args)
			if _, err := h.Take(first); err != nil {
				t.Fatal(err)
			}
			<-r.begun
			next := order(t, last, args)
			if _, err := h.Take(next); err != nil {
				t.Fatal(err)
			}
			got, err := h.Report(t.Context(), first.ID, wire.MaxWait)
			if err != nil || got.State == wire.Running {
				t.Fatalf("%+v %v", got, err)
			}
			if last == wire.PhoneSave {
				<-r.begun
				return
			}
			if got, err := h.Report(t.Context(), next.ID, wire.MaxWait); err != nil || got.State != wire.Done || got.Answer.Refusal != nil {
				t.Fatalf("%+v %v", got, err)
			}
		})
	}
}
