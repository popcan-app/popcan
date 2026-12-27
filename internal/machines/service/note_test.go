package service

import (
	"context"
	"crypto/rand"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/machines/machinetest"
	"github.com/popcan-app/popcan/internal/machines/role"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

// shelf is a backup place two servers share.
type shelf struct {
	mu    sync.Mutex
	notes map[string][]byte
	gone  bool
	apart bool
}

func (b *shelf) give() []NotePlace {
	return []NotePlace{{
		Apart: b.apart,
		Read: func(_ context.Context, name string) ([]byte, error) {
			b.mu.Lock()
			defer b.mu.Unlock()
			if b.gone {
				return nil, errors.New("away")
			}
			return b.notes[name], nil
		},
		Write: func(_ context.Context, name string, raw []byte) error {
			b.mu.Lock()
			defer b.mu.Unlock()
			b.notes[name] = raw
			return nil
		},
	}}
}

func (b *shelf) put(name string, raw []byte) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.notes[name] = raw
}

func (b *shelf) read(p *popcan) (wire.MainNote, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	key := p.me().key
	return key.OpenNote(b.notes[key.NoteName()])
}

func newShelf() *shelf { return &shelf{notes: map[string][]byte{}, apart: true} }

func at(b *shelf, home string) func(*Options) {
	return func(o *Options) {
		o.Notes, o.HTTP = b.give, nil
		o.Home = func(context.Context) string { return home }
	}
}

const (
	oldHome = "http://192.0.2.10:8080"
	newHome = "http://192.0.2.20:8080"
	farHome = "http://192.0.2.30:8080"
)

func TestALostServerAtANewAddressReadsWhoTookOver(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n, clock, b := machinetest.NewNet(1), machinetest.NewClock(), newShelf()
	p := begin(t, n, mainAt, t.TempDir(), clock, at(b, oldHome))
	m := joined(t, n, p)
	_ = m.end()
	lost, copied := p.again(), p.backup()
	p.dark.Store(true)
	_ = p.Close()

	lonely := newShelf()
	first := built(t, n, thirdAt, lost, clock, at(lonely, oldHome))
	if _, err := first.up(ctx); err != nil {
		t.Fatal(err)
	}
	if err := first.readNotes(ctx, true); err != nil {
		t.Fatal(err)
	}
	first.noteAddresses(ctx)
	before := first.me()
	_ = first.Close()
	if note, err := lonely.read(first); err != nil || note.Term != before.term || !slices.Contains(note.Panels, oldHome) {
		t.Fatalf("it leaves nothing of itself: %+v %v", note, err)
	}

	clock.Advance(2 * time.Second)
	q := begin(t, n, otherAt, copied, clock, at(b, newHome))
	if _, err := q.TakeOver(ctx, true, false); err != nil {
		t.Fatal(err)
	}
	clock.Advance(noteEvery)
	q.Kick()
	until(t, "the new server leaves a note", func() bool { note, err := b.read(q); return err == nil && note.Term == q.me().term })

	back := built(t, n, thirdAt, lost, clock, at(b, farHome))
	defer func() { _ = back.Close() }()
	from := time.Now()
	if replaced, err := back.Meet(ctx, time.Minute); !replaced || err != nil || time.Since(from) > 20*time.Second {
		t.Fatalf("%v %v after %s", replaced, err, time.Since(from))
	}
	if r, err := role.Read(back.o.Dir); err != nil || r.State != role.Replaced || r.Term != q.me().term || r.Panel != q.panel.URL {
		t.Errorf("%+v %v", r, err)
	}
}

func TestAMainServerThatRunsReadsWhoTookOverWithinAMinute(t *testing.T) {
	t.Parallel()
	n, clock, b := machinetest.NewNet(1), machinetest.NewClock(), newShelf()
	p := begin(t, n, mainAt, t.TempDir(), clock, at(b, oldHome))
	if _, err := p.List(t.Context()); err != nil {
		t.Fatal(err)
	}
	until(t, "its own note is there", func() bool { _, err := b.read(p); return err == nil })
	me := p.me()
	raw, err := me.key.SealNote(wire.MainNote{Term: me.key.Prove(me.term.Number+5, "m_bbbbbbbbbbbbbbbb"), Panels: []string{newHome}})
	if err != nil {
		t.Fatal(err)
	}
	b.put(me.key.NoteName(), raw)
	clock.Advance(noteEvery)
	p.Kick()
	until(t, "it stands aside", p.newer.Load)
}

func TestANoteNobodyMadeNowDoesNothing(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n, clock, b := machinetest.NewNet(1), machinetest.NewClock(), newShelf()
	p := begin(t, n, mainAt, t.TempDir(), clock, at(b, oldHome))
	if _, err := p.List(ctx); err != nil {
		t.Fatal(err)
	}
	me := p.me()
	other, err := wire.NewPrivateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	const machine = "m_bbbbbbbbbbbbbbbb"
	seal := func(k wire.PrivateKey, n wire.MainNote) []byte {
		raw, err := k.SealNote(n)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	later := me.term.Number + 9
	for why, raw := range map[string][]byte{
		"another Popcan": seal(other, wire.MainNote{Term: other.Prove(later, machine), Panels: []string{newHome}}),
		"a made-up term": seal(me.key, wire.MainNote{Term: other.Prove(later, machine), Panels: []string{newHome}}),
		"an older term":  seal(me.key, wire.MainNote{Term: me.key.Prove(me.term.Number-9, machine), Panels: []string{newHome}}),
		"no note":        []byte("hello"),
	} {
		b.put(me.key.NoteName(), raw)
		if err := p.readNotes(ctx, true); err != nil || p.newer.Load() {
			t.Fatalf("%s: %v %v", why, err, p.newer.Load())
		}
		if note, err := b.read(p); err != nil || note.Term != me.term {
			t.Errorf("%s stays: %+v %v", why, note, err)
		}
	}
}

func TestTheNewServerFindsWhereTheLostOneIsNow(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n, clock, b := machinetest.NewNet(1), machinetest.NewClock(), newShelf()
	p := begin(t, n, mainAt, t.TempDir(), clock, at(newShelf(), oldHome))
	_ = joined(t, n, p)
	clock.Advance(2 * time.Second)
	q := begin(t, n, otherAt, p.backup(), clock, at(b, newHome))
	if _, err := q.TakeOver(ctx, true, false); err != nil {
		t.Fatal(err)
	}
	me := p.me()
	raw, err := me.key.SealNote(wire.MainNote{Term: me.term, Panels: []string{farHome, newHome}})
	if err != nil {
		t.Fatal(err)
	}
	b.put(me.key.NoteName(), raw)
	if err := q.readNotes(ctx, true); err != nil {
		t.Fatal(err)
	}
	s, _ := q.took()
	if got := q.lostAt(ctx, s); !slices.Contains(got, farHome) || slices.Contains(got, newHome) {
		t.Errorf("%q", got)
	}
}

// TestWhoIsAskedWhetherAnotherServerTookOver has the rule: a helper that is only off changes nothing about this server.
func TestWhoIsAskedWhetherAnotherServerTookOver(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	p := begin(t, n, mainAt, t.TempDir(), clock, at(newShelf(), oldHome))
	m := joined(t, n, p)
	p.noteAddresses(ctx)
	dir := p.again()
	_ = m.end()
	p.dark.Store(true)
	for why, tc := range map[string]struct {
		home        string
		gone, apart bool
		asks        bool
	}{
		"its only helper is off":                          {home: oldHome, gone: true, apart: true},
		"it has a new address and nobody answers":         {home: farHome, gone: true, apart: true, asks: true},
		"it has a new address and a shared place answers": {home: farHome, apart: true},
		"it has a new address and only a disk of its own": {home: farHome, asks: true},
		"nobody knows its address":                        {gone: true, apart: true},
	} {
		b := newShelf()
		b.gone, b.apart = tc.gone, tc.apart
		q := built(t, n, thirdAt, dir, clock, at(b, tc.home))
		q.alone = 0
		most := 500 * time.Millisecond
		if tc.apart && !tc.gone {
			most = time.Minute
		}
		if replaced, err := q.Meet(ctx, most); replaced || err != nil {
			t.Fatal(why, replaced, err)
		}
		if asks, err := q.Doubts(ctx); err != nil || asks != tc.asks {
			t.Errorf("%s: %v %v", why, asks, err)
		}
		_ = q.Close()
	}
}

func TestTheNumberOfThePhoneIsKeptBesideTheDatabase(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n, clock, b := machinetest.NewNet(1), machinetest.NewClock(), newShelf()
	p := built(t, n, mainAt, t.TempDir(), clock, at(b, oldHome))
	defer func() { _ = p.Close() }()
	phone := func(placement int64) {
		t.Helper()
		if _, err := p.st.DB.ExecContext(ctx, "UPDATE devices SET data_id = 'd1', placement = ?", placement); err != nil {
			t.Fatal(err)
		}
		if err := p.readPlace(ctx); err != nil {
			t.Fatal(err)
		}
	}
	phone(4)
	phone(2)
	if got := p.PhoneHighest("d1"); got != 4 {
		t.Errorf("an old database brought it down to %d", got)
	}
	if _, err := p.up(ctx); err != nil {
		t.Fatal(err)
	}
	if err := p.readNotes(ctx, true); err != nil {
		t.Fatal(err)
	}
	if note, err := b.read(p); err != nil || note.Phone != (wire.PhoneNumber{Data: "d1", Number: 4}) {
		t.Errorf("%+v %v", note, err)
	}
	me := p.me()
	raw, err := me.key.SealNote(wire.MainNote{Term: me.term, Phone: wire.PhoneNumber{Data: "d1", Number: 7}})
	if err != nil {
		t.Fatal(err)
	}
	b.put(me.key.NoteName(), raw)
	if err := p.readNotes(ctx, false); err != nil || p.PhoneHighest("d1") != 7 || p.PhoneHighest("d2") != 0 {
		t.Errorf("%d %d %v", p.PhoneHighest("d1"), p.PhoneHighest("d2"), err)
	}
}
