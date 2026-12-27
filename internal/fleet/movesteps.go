package fleet

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/phonefit"
	"github.com/popcan-app/popcan/internal/serverapps/carry"
	"github.com/popcan-app/popcan/internal/sidecar"
	"github.com/popcan-app/popcan/internal/store/db"
)

// moveWaits is a step that is tried again: nothing is undone while it waits.
type moveWaits struct{ code string }

func (w moveWaits) Error() string { return "fleet: the move waits: " + w.code }

// moveFails is a step that cannot be done, so what was begun is undone.
type moveFails struct {
	code string
	err  error
	// off says that it fails on the owner's word that the other side is turned off.
	off bool
}

func (f moveFails) Error() string {
	if f.err == nil {
		return "fleet: the move cannot go on: " + f.code
	}
	return "fleet: the move cannot go on: " + f.code + ": " + f.err.Error()
}

func (f moveFails) Unwrap() error { return f.err }

// trip is one attempt at a move with both sides at hand.
type trip struct {
	*Mover
	id       string
	kind     machines.PhoneMoveKind
	at       machines.PhoneStep
	d        moveData
	from, to devices.Provider
	// asked says that a machine said to be off was asked once more just now, heard is when the other side spoke last.
	asked bool
	heard time.Time
}

// ours says that the phone is where this move has it. After a restore of Popcan the job can be one of long ago.
func (t *trip) ours(ctx context.Context) (bool, error) {
	at, err := t.o.Store.Q.PhonePlaced(ctx, PhoneID)
	want := t.d.From
	if t.d.Switched {
		want = t.d.To
	}
	return at.Machine == want.Machine && at.Placement == want.Placement, err
}

func (t *trip) save(ctx context.Context) error { return t.note(ctx, t.id, t.at, t.d) }

func (m *Mover) work(ctx context.Context, j db.ServerJob, d moveData) error {
	t := &trip{Mover: m, id: j.ID, kind: machines.PhoneMoveKind(j.Kind), at: machines.PhoneStep(j.Step), d: d}
	t.inTime()
	steps := machines.PhoneMoveSteps[t.kind]
	i := slices.Index(steps, t.at)
	if i < 0 {
		return m.end(ctx, j.ID, statusFailed, codeInterrupted)
	}
	if ours, err := t.ours(ctx); err != nil {
		return err
	} else if !ours {
		m.letGo()
		return m.end(ctx, j.ID, statusFailed, codeInterrupted)
	}
	if d.Halted {
		if err := m.hold(); err != nil {
			return t.rest(ctx, codeBusy)
		}
	}
	var frees []func() error
	defer func() {
		for _, f := range frees {
			_ = f()
		}
	}()
	for _, side := range []struct {
		slot carry.Slot
		p    *devices.Provider
	}{{d.From, &t.from}, {d.To, &t.to}} {
		p, free, err := m.o.Ground.PhoneAt(ctx, side.slot.Machine, side.slot.Placement)
		if errors.Is(err, machines.ErrNotFound) {
			p, free, err = gone{}, func() error { return nil }, nil
		}
		if err != nil {
			return err
		}
		*side.p = p
		frees = append(frees, free)
	}
	for ; i < len(steps) && t.d.Back == ""; i++ {
		if t.at = steps[i]; t.at == machines.StepFit && t.d.Cross == "" {
			continue
		}
		if !t.d.Halted && !m.o.On(ctx) {
			return nil
		}
		if err := t.save(ctx); err != nil {
			return err
		}
		m.hook(t.at, "before")
		if err := ctx.Err(); err != nil {
			return err
		}
		err := t.try(ctx)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, errOver) {
			return nil
		}
		if errors.Is(err, errNotKept) {
			return err
		}
		if waits, ok := errors.AsType[moveWaits](err); ok {
			stopped, serr := t.stopping(ctx)
			switch {
			case serr != nil:
				return serr
			case stopped:
				err = moveFails{code: codeStopped}
			case t.tooLong():
				err = moveFails{code: waits.code}
			default:
				return t.rest(ctx, waits.code)
			}
		}
		if err != nil {
			t.d.Back = string(t.at)
			off := false
			if fails, ok := errors.AsType[moveFails](err); ok {
				t.d.Back, off = fails.code, fails.off
			} else if errors.Is(err, machines.ErrNotBuilt) || errors.Is(err, errors.ErrUnsupported) {
				t.d.Back = codeNotBuilt
			}
			if t.d.Switched {
				// Only what is left at the old side can fail now, and the look after old phones takes care of that.
				m.o.Log.Warn("a move of the phone left something behind", "step", string(t.at), "error", err)
				t.d.Back = ""
				continue
			}
			m.o.Log.Warn("a move of the phone failed and is undone", "step", string(t.at), "error", err)
			t.d.Waits, t.d.Off = "", off
			if err := t.save(ctx); err != nil {
				return err
			}
			break
		}
		t.d.Waits = ""
		if t.at == machines.StepSwitch && t.kind == machines.PhoneReclaims && t.d.Off {
			t.hush(ctx, t.d.From)
		}
	}
	if t.d.Back != "" {
		return t.undo(ctx)
	}
	m.letGo()
	return m.end(ctx, t.id, statusDone, "")
}

func (t *trip) rest(ctx context.Context, code string) error {
	t.d.Waits = code
	return t.save(ctx)
}

func (t *trip) stopping(ctx context.Context) (bool, error) {
	j, err := t.o.Store.Q.ServerJobGet(ctx, t.id)
	return j.Stopping == 1 && !t.d.Switched, err
}

// try does one step under a context that Stop ends.
func (t *trip) try(ctx context.Context) error {
	if stopped, err := t.stopping(ctx); err != nil {
		return err
	} else if stopped {
		return moveFails{code: codeStopped}
	}
	cut, cancel := context.WithCancel(ctx)
	defer cancel()
	if !t.d.Switched {
		t.mu.Lock()
		t.cut = cancel
		t.mu.Unlock()
		defer func() {
			t.mu.Lock()
			t.cut = nil
			t.mu.Unlock()
		}()
		// A Stop between the look above and here found nothing to cut.
		if stopped, err := t.stopping(ctx); err != nil || stopped {
			return errors.Join(err, moveFails{code: codeStopped})
		}
	}
	if t.fresh || t.at != machines.StepCheck {
		if err := t.gate(cut); err != nil {
			return err
		}
	}
	err := t.step(cut)
	if err != nil && cut.Err() != nil && ctx.Err() == nil {
		return moveFails{code: codeStopped, err: err}
	}
	if _, fails := errors.AsType[moveFails](err); !fails && waits(err) {
		return moveWaits{codeAway}
	}
	return err
}

// inTime keeps the ends of the copy near although the clock was set back.
func (t *trip) inTime() {
	now := t.o.Now()
	t.d.WarmBy, t.d.LastBy = min(t.d.WarmBy, now.Add(moveWarm).Unix()), min(t.d.LastBy, now.Add(moveLast).Unix())
}

// ask is a question to a machine that may be turned off. The owner's word ends it, and once that is there it is short and
// repeated: a line that is coming up takes no question at first.
func (t *trip) ask(ctx context.Context, do func(context.Context) error) error {
	most := time.Duration(math.MaxInt64)
	if t.d.Off {
		most = offNow
		ctx = wire.Anew(ctx)
	}
	within, cancel := context.WithTimeout(ctx, most)
	defer cancel()
	t.mu.Lock()
	said := t.said
	t.asking = cancel
	t.mu.Unlock()
	defer func() {
		t.mu.Lock()
		t.asking = nil
		t.mu.Unlock()
	}()
	if said {
		return wire.ErrAway
	}
	err := do(within)
	for t.d.Off && waits(err) && within.Err() == nil {
		select {
		case <-within.Done():
		case <-time.After(t.poll):
			err = do(within)
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if _, answered := errors.AsType[moveWaits](err); err != nil && !answered && within.Err() != nil {
		return wire.ErrAway
	}
	return err
}

// dark says that a machine gave no answer about its phone, for which the owner's word can stand.
func dark(err error) bool {
	return waits(err) || errors.Is(err, machines.ErrNotFound) || errors.Is(err, wire.ErrClosed)
}

// tooLong says that a phone that is off for its move waited long enough for the other side.
func (t *trip) tooLong() bool {
	return t.kind != machines.PhoneReclaims && !t.d.Switched && t.d.LastBy > 0 && !t.o.Now().Before(time.Unix(t.d.LastBy, 0).Add(moveLast))
}

func (t *trip) step(ctx context.Context) error {
	switch t.at {
	case machines.StepCheck:
		if t.kind == machines.PhoneReclaims {
			return t.checkLost(ctx)
		}
		if t.kind == machines.PhoneTakes {
			return t.checkTaken(ctx)
		}
		return t.check(ctx)
	case machines.StepPull:
		return t.pull(ctx)
	case machines.StepPrepare:
		if t.kind == machines.PhoneReclaims {
			return t.prepareOld(ctx)
		}
		return t.prepare(ctx)
	case machines.StepWarm:
		return t.warm(ctx)
	case machines.StepStop:
		return t.stop(ctx)
	case machines.StepLast:
		return t.last(ctx)
	case machines.StepCompare:
		return t.compare(ctx)
	case machines.StepFit:
		return t.fit(ctx)
	case machines.StepTrial, machines.StepStart:
		return t.trial(ctx)
	case machines.StepSwitch:
		return t.change(ctx)
	case machines.StepConfirm:
		return t.confirm(ctx)
	case machines.StepSweep:
		return t.sweep(ctx)
	}
	return machines.ErrNotBuilt
}

func (t *trip) check(ctx context.Context) error {
	if t.o.Carry == nil {
		return machines.ErrNotBuilt
	}
	r, err := t.o.Fleet.row(ctx)
	if err != nil {
		return err
	}
	if r.DataID != t.d.Data {
		return moveFails{code: codeGone}
	}
	if r.Maintenance != "" {
		return moveWaits{codeBusy}
	}
	// To find that out during the copy would cost the other side, which may be the last whole phone.
	if err := refuseHalf(ctx, t.from); err != nil {
		return err
	}
	list, err := t.targets(ctx)
	if err != nil {
		return err
	}
	to, err := t.o.Ground.IDOf(ctx, t.d.To.Machine)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(list, func(x machines.PhoneTarget) bool { return x.Machine == to })
	if i < 0 {
		return moveFails{code: codeGone}
	}
	for _, p := range list[i].Problems {
		if p.Code == machines.ProblemMove {
			return machines.ErrNotBuilt
		}
		if p.Hard {
			return moveFails{code: string(p.Code)}
		}
	}
	if lost(list) {
		return moveWaits{codeAway}
	}
	if !list[i].Crosses {
		return nil
	}
	if _, ok := devices.As[devices.DataFitter](t.to); !ok {
		return moveFails{code: string(machines.ProblemProcessor)}
	}
	t.d.Cross = list[i].Arch
	return nil
}

func (t *trip) pull(ctx context.Context) error {
	p := devices.Fill(t.to)
	there, err := p.HasImage(ctx)
	if err != nil || there {
		return err
	}
	return p.FetchImage(ctx, func(devices.Fetched) {})
}

func (t *trip) prepare(ctx context.Context) error {
	has, err := t.to.DataID(ctx, PhoneID)
	switch {
	case err == nil && (has != t.d.Data || !t.d.Made && t.d.Way == ""):
		// The same phone that no move left there may hold what is nowhere else.
		return moveFails{code: codeTaken}
	case err == nil && !t.d.Made:
		t.d.Based = true
	case err != nil && !errors.Is(err, devices.ErrNotFound):
		return err
	}
	t.d.Made = true
	if err := t.save(ctx); err != nil {
		return err
	}
	// From here on the old copy is written over, so it is no way back any more.
	if t.d.Way != "" {
		if _, err := t.o.Store.Q.WayBackDelete(ctx, t.d.Way); err != nil {
			return err
		}
	}
	at, err := t.to.Get(ctx, PhoneID)
	if err == nil {
		if at.State != devices.Stopped {
			err = t.to.Stop(ctx, PhoneID)
		}
		return errors.Join(err, t.level(ctx))
	}
	if !errors.Is(err, devices.ErrNotFound) {
		return err
	}
	r, err := t.o.Fleet.row(ctx)
	if err != nil {
		return err
	}
	_, err = t.to.Create(ctx, specOf(r, t.d.Data))
	if errors.Is(err, devices.ErrExists) {
		return moveFails{code: codeTaken, err: err}
	}
	if err != nil {
		return err
	}
	return t.level(ctx)
}

// level puts the other side on the image of now. One that was kept, or that lay there, may be older than the one the
// data was used with, and Android does not go back.
func (t *trip) level(ctx context.Context) error {
	here, err := t.from.Get(ctx, PhoneID)
	if err != nil && !errors.Is(err, devices.ErrNotFound) {
		return err
	}
	if t.d.Image != "" && sameImage(here.ImageID, t.d.Image) {
		return nil
	}
	p := devices.Fill(t.to)
	ch, err := p.PullImage(ctx, PhoneID, func(devices.Fetched) {})
	if err == nil && ch.Changed {
		_, err = p.UpdateImage(ctx, PhoneID, "")
	}
	if err != nil {
		if waits(err) || ctx.Err() != nil {
			return err
		}
		if there, gerr := t.to.Get(ctx, PhoneID); gerr != nil || here.ImageID == "" || !sameImage(there.ImageID, here.ImageID) {
			return moveFails{code: string(machines.StepPull), err: err}
		}
	}
	t.d.Image = here.ImageID
	return nil
}

func specOf(r db.Device, data string) devices.Spec {
	ident := map[string]string{}
	_ = json.Unmarshal([]byte(r.Identity), &ident)
	return devices.Spec{
		ID: PhoneID, Name: r.Name, Kind: devices.Phone, Identity: ident, SidecarToken: r.SidecarToken, DataID: data,
		Resources: devices.Resources{CPUMillis: int(r.CpuMillis), MemoryMiB: int(r.MemoryMib)},
	}
}

func (t *trip) job() carry.Job {
	return carry.Job{ID: t.id, From: t.d.From, To: t.d.To, Deep: moveDeep, Over: t.d.Based}
}

// moveDeep has the databases of Android and its apps, relative to the data.
var moveDeep = []string{"system", "system_ce", "system_de", "misc", "misc_ce", "misc_de", "data", "user", "user_de"}

// with opens both sides, and notes what went over however f ends.
func (t *trip) with(ctx context.Context, f func(carry.Carrying) error) error {
	c, err := t.o.Carry.Open(ctx, t.job())
	if err != nil {
		return err
	}
	t.mu.Lock()
	t.copying = c
	t.mu.Unlock()
	err = f(c)
	t.mu.Lock()
	t.copying = nil
	t.mu.Unlock()
	t.d.Moved += c.Moved()
	return errors.Join(err, c.Close())
}

// copied gives a line that was cut its time until by. What will not get better is no cut line, and it does not wait for it.
func (t *trip) copied(err error, by int64) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, errNotKept), errors.Is(err, errors.ErrUnsupported), errors.Is(err, devices.ErrNotFound), errors.Is(err, devices.ErrInvalid), errors.Is(err, machines.ErrNotFound):
		return err
	case errors.Is(err, devices.ErrUnfinished):
		return moveFails{code: codeUnfinished, err: err}
	case errors.Is(err, carry.ErrRoom), errors.Is(err, devices.ErrDiskFull):
		return moveFails{code: codeDisk, err: err}
	case errors.Is(err, carry.ErrBroken):
		return moveFails{code: codeBroken, err: err}
	case errors.Is(err, carry.ErrDiffers):
		return moveFails{code: codeDiffers, err: err}
	case errors.Is(err, carry.ErrRefused):
		return moveFails{code: string(t.at), err: err}
	case t.o.Now().Unix() < by:
		return moveWaits{codeLine}
	}
	return moveFails{code: codeLine, err: err}
}

func (t *trip) warm(ctx context.Context) error {
	if t.d.Cross != "" && !t.d.Saved {
		if err := t.files(ctx); err != nil {
			return err
		}
	}
	if t.d.WarmBy == 0 {
		t.d.WarmBy = t.o.Now().Add(moveWarm).Unix()
	}
	if err := t.save(ctx); err != nil {
		return err
	}
	ctx, cancel := context.WithDeadline(ctx, time.Unix(t.d.WarmBy, 0))
	defer cancel()
	began, before := time.Now(), t.d.Moved
	err := t.with(ctx, func(c carry.Carrying) error {
		if t.d.Since == 0 {
			from, to, err := c.Sizes(ctx)
			if err != nil {
				return err
			}
			t.d.Since, t.d.All = from.Now, from.Disk
			if to.Free > 0 && from.Disk+copySpare > to.Disk+to.Free {
				return carry.ErrRoom
			}
			if err := t.save(ctx); err != nil {
				return err
			}
		}
		return c.Warm(ctx)
	})
	t.d.Warmed, t.d.WarmFor = t.d.Warmed+t.d.Moved-before, t.d.WarmFor+time.Since(began).Milliseconds()
	return t.copied(err, t.d.WarmBy)
}

// files come to the phone before the copy, so they go over with its data. Those the other side has from before are put
// aside there, since the copy writes over them.
func (t *trip) files(ctx context.Context) error {
	apps, err := t.look(ctx, t.from, t.d.Cross)
	if err != nil {
		return err
	}
	found := map[string]machines.PhoneApp{}
	if t.o.Swaps != nil {
		if found, err = t.o.Swaps.Find(ctx, t.d.Cross, apps); err != nil {
			return moveFails{code: codeApps, err: err}
		}
	}
	if t.d.Based {
		if err := t.aside(ctx, apps, found); err != nil {
			return err
		}
	}
	apps = slices.DeleteFunc(apps, func(a phonefit.App) bool {
		_, ok := found[a.Package]
		return a.Fate != phonefit.Off || !ok || slices.Contains(t.d.Kept, a.Package)
	})
	if len(apps) > 0 && !t.o.Fleet.Ready() {
		return moveFails{code: codeApps, err: ErrNotRunning}
	}
	if len(apps) > 0 {
		if t.d.Files, err = t.o.Swaps.Bring(ctx, t.d.Cross, apps); err != nil {
			return moveFails{code: codeApps, err: err}
		}
	}
	t.d.Saved = true
	return nil
}

func (t *trip) aside(ctx context.Context, apps []phonefit.App, found map[string]machines.PhoneApp) error {
	old, err := t.look(ctx, t.to, t.d.Cross)
	if err != nil {
		if waits(err) || ctx.Err() != nil {
			return err
		}
		t.o.Log.Warn("the apps the other side had before are not known", "error", err)
		return nil
	}
	kept := keeps(apps, old, found)
	if len(kept) == 0 {
		return nil
	}
	f, _ := devices.As[devices.DataFitter](t.to)
	if _, err := f.FitData(ctx, PhoneID, phonefit.Job{Save: true, Arch: t.d.Cross, Kept: kept}); err != nil {
		if waits(err) || ctx.Err() != nil {
			return err
		}
		t.o.Log.Warn("the files the other side had before are not kept", "error", err)
		return nil
	}
	t.d.Kept = kept
	return nil
}

// keeps are the apps whose file for the other processor lies at the old side, in the same version and by the same signer.
// A file of the owner comes first.
func keeps(apps, old []phonefit.App, found map[string]machines.PhoneApp) []string {
	var out []string
	for _, a := range apps {
		if a.Fate == phonefit.Off && found[a.Package].Fate != machines.AppFile && len(out) < phonefit.MaxSwaps && slices.ContainsFunc(old, func(b phonefit.App) bool {
			return b.Package == a.Package && b.Code == a.Code && b.Fate == phonefit.Runs && len(a.Signers) > 0 && slices.Equal(a.Signers, b.Signers)
		}) {
			out = append(out, a.Package)
		}
	}
	return out
}

func (m *Mover) look(ctx context.Context, p devices.Provider, arch string) ([]phonefit.App, error) {
	f, ok := devices.As[devices.DataFitter](p)
	if !ok {
		return nil, moveFails{code: string(machines.ProblemProcessor)}
	}
	r, err := f.FitData(ctx, PhoneID, phonefit.Job{Look: true, Arch: arch})
	return r.Apps, err
}

func (t *trip) stop(ctx context.Context) error {
	if !t.d.Halted && t.kind == machines.PhoneMoves {
		if err := t.level(ctx); err != nil {
			return err
		}
	}
	if err := t.hold(); err != nil {
		return moveWaits{codeBusy}
	}
	r, err := t.o.Fleet.row(ctx)
	if err == nil && r.DataID != t.d.Data {
		err = moveFails{code: codeGone}
	}
	if err == nil && r.Maintenance != "" {
		err = moveWaits{codeBusy}
	}
	if err != nil {
		if !t.d.Halted {
			t.letGo()
		}
		return err
	}
	t.d.Halted = true
	if t.kind == machines.PhoneTakes && t.d.LastBy == 0 {
		t.d.LastBy = t.o.Now().Unix()
	}
	if err := t.save(ctx); err != nil {
		return err
	}
	if err := t.o.Fleet.halt(ctx); err != nil {
		return err
	}
	return t.isOff(ctx, t.from)
}

// isOff takes only the word of the machine itself.
func (t *trip) isOff(ctx context.Context, p devices.Provider) error {
	d, err := p.Get(ctx, PhoneID)
	if errors.Is(err, devices.ErrNotFound) {
		return nil
	}
	if err == nil && d.State != devices.Stopped && d.State != devices.Failed {
		return moveWaits{codeAway}
	}
	return err
}

func (t *trip) last(ctx context.Context) error {
	if err := t.isOff(ctx, t.from); err != nil {
		return err
	}
	if t.d.LastBy == 0 {
		t.d.LastBy = t.o.Now().Add(moveLast).Unix()
		if err := t.save(ctx); err != nil {
			return err
		}
	}
	ctx, cancel := context.WithDeadline(ctx, time.Unix(t.d.LastBy, 0))
	defer cancel()
	return t.copied(t.with(ctx, func(c carry.Carrying) error {
		r, err := c.Last(ctx, t.d.Since)
		if err == nil && r.Bytes > 0 {
			t.d.All = r.Bytes
		}
		return err
	}), t.d.LastBy)
}

func (t *trip) compare(ctx context.Context) error {
	by, cancel := context.WithDeadline(ctx, time.Unix(t.d.LastBy, 0))
	defer cancel()
	err := t.with(by, func(c carry.Carrying) error {
		_, err := c.Compare(by)
		return err
	})
	if err := t.copied(err, t.d.LastBy); err != nil {
		return err
	}
	// The containers have to let go of the data before a phone starts on it.
	if err := t.o.Carry.End(ctx, t.job()); err != nil || t.d.Cross != "" {
		return err
	}
	return t.complete(ctx)
}

func (t *trip) fit(ctx context.Context) error {
	f, ok := devices.As[devices.DataFitter](t.to)
	if !ok {
		return moveFails{code: string(machines.ProblemProcessor)}
	}
	if err := t.isOff(ctx, t.to); err != nil {
		return err
	}
	// A repeat after an answer that was lost finds everything done.
	_, err := f.FitData(ctx, PhoneID, phonefit.Job{Arch: t.d.Cross, Swaps: t.d.Files, Kept: t.d.Kept})
	if err != nil {
		return err
	}
	return t.complete(ctx)
}

// trial starts the phone at the other side while the old one is off. Whatever happens to the line or to this server, it
// stops there by itself unless confirm comes.
func (t *trip) trial(ctx context.Context) error {
	if t.kind != machines.PhoneReclaims {
		if err := t.isOff(ctx, t.from); err != nil {
			return err
		}
	}
	if t.d.Off && !t.asked {
		if err := t.sure(ctx); err != nil {
			return err
		}
	}
	t.d.Tried = true
	if err := t.save(ctx); err != nil {
		return err
	}
	ctx, done := t.guard(ctx)
	err := t.begin(ctx)
	if fails, ok := errors.AsType[moveFails](context.Cause(ctx)); ok {
		err = fails
	}
	done()
	return err
}

// sure asks the machine that was said to be off right before that decides something.
func (t *trip) sure(ctx context.Context) error {
	silent := t.to
	if t.kind == machines.PhoneReclaims {
		silent = t.from
	}
	err := t.ask(ctx, func(ctx context.Context) error {
		_, err := silent.Get(ctx, PhoneID)
		return err
	})
	if ctx.Err() != nil {
		return ctx.Err()
	}
	t.asked = dark(err)
	switch {
	case !t.asked && t.checked != t.id:
		return moveWaits{codeAway}
	case t.kind == machines.PhoneReclaims && !t.asked:
		return moveFails{code: codeReturned}
	case t.kind != machines.PhoneReclaims && t.asked:
		return moveFails{code: string(t.at), off: true}
	}
	t.d.Off = t.asked
	return nil
}

func (t *trip) begin(ctx context.Context) error {
	if err := t.to.Stop(ctx, PhoneID); err != nil {
		return err
	}
	r, err := t.o.Fleet.row(ctx)
	if err != nil {
		return err
	}
	if w, ok := devices.As[devices.TokenWriter](t.to); ok {
		if err := w.WriteToken(ctx, PhoneID, r.SidecarToken); err != nil {
			return err
		}
	}
	if p, ok := devices.As[devices.Trier](t.to); ok {
		err = p.StartOnTrial(ctx, PhoneID, t.o.Trial)
	} else {
		err = machines.ErrNotBuilt
	}
	if err == nil {
		err = t.well(ctx, r)
	}
	return err
}

// errEnded is a phone that was started and is off, as after a power cut of its machine. Nobody starts it there again.
var errEnded = fmt.Errorf("%w: its trial is over", ErrNotRunning)

// well waits until the phone at the other side answers as the one that was stopped, and after a change of the processor
// also until what "ready" does not say: that Play services are there and a window of the browser stays open.
func (t *trip) well(ctx context.Context, r db.Device) error {
	limit, cancel := context.WithTimeout(ctx, t.up)
	defer cancel()
	tick := time.NewTicker(t.poll)
	defer tick.Stop()
	t.mu.Lock()
	t.asking = cancel
	t.mu.Unlock()
	defer func() {
		t.mu.Lock()
		t.asking = nil
		t.mu.Unlock()
	}()
	t.heard = time.Now()
	ends := 0
	for {
		err := t.greets(limit, r)
		if err == nil || ctx.Err() != nil {
			return err
		}
		if t.word() {
			return moveWaits{codeOff}
		}
		if err := t.question(ctx); err != nil {
			return err
		}
		if ends++; !errors.Is(err, errEnded) {
			ends = 0
		}
		if ends == moveEnds {
			return moveFails{code: string(t.at), err: err}
		}
		select {
		case <-limit.Done():
			if t.word() {
				return moveWaits{codeOff}
			}
			return moveFails{code: string(t.at), err: err}
		case <-tick.C:
		}
	}
}

func (m *Mover) word() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.said
}

// question asks the owner to turn the other side off once it was silent for a while, and takes that back when it speaks.
func (t *trip) question(ctx context.Context) error {
	code := ""
	if t.kind != machines.PhoneReclaims && time.Since(t.heard) >= t.silence {
		code = codeOff
	}
	if code == t.d.Waits {
		return nil
	}
	return t.rest(ctx, code)
}

func (t *trip) greets(long context.Context, r db.Device) error {
	ctx, stop := context.WithTimeout(long, offAsk)
	defer stop()
	d, err := t.to.Get(ctx, PhoneID)
	if !waits(err) && ctx.Err() == nil {
		t.heard = time.Now()
	}
	if err != nil {
		return err
	}
	if d.State == devices.Stopped || d.State == devices.Failed {
		return errEnded
	}
	if d.State != devices.Running || d.Endpoint == "" {
		return ErrNotRunning
	}
	cl, err := sidecar.NewClient(d.Endpoint, r.SidecarToken, dialer(t.to))
	if err != nil {
		return err
	}
	if uid := peerOf(r); uid != nil {
		cl = cl.WithPeer(*uid)
	}
	c, err := cl.Dial(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = c.Close() }()
	if !c.Hello().IsReady() {
		return ErrNotRunning
	}
	if t.d.Cross == "" {
		return nil
	}
	slow, end := context.WithTimeout(long, livelyAsk)
	defer end()
	return lively(slow, c, t.poll)
}

func lively(ctx context.Context, c *deviceapi.Client, pause time.Duration) error {
	if c.Hello().Has(deviceapi.FeatureServices) {
		if s, err := c.ServicesState(ctx); err != nil {
			return err
		} else if s.MicroG && s.Versions[deviceapi.PackageGoogleServices] == "" {
			return ErrNotRunning
		}
	}
	if !c.Hello().Has("browser") {
		return nil
	}
	w, err := c.OpenBrowser(ctx, 0, "about:blank", true, "")
	if err != nil {
		return err
	}
	defer func() { _ = c.CloseBrowser(context.WithoutCancel(ctx), 0) }()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(pause):
	}
	open, err := c.Browsers(ctx)
	if err == nil && !slices.ContainsFunc(open, func(x deviceapi.BrowserWindow) bool { return x.TaskID == w.TaskID }) {
		err = ErrNotRunning
	}
	return err
}

// change is the one moment at which the phone is somewhere else.
func (t *trip) change(ctx context.Context) error {
	if t.d.Switched {
		return t.secure()
	}
	d := t.d
	d.Switched, d.Waits = true, ""
	now := t.o.Now()
	// It is done or not done, also when Stop comes at this moment.
	err := t.o.Store.Tx(context.WithoutCancel(ctx), func(q *db.Queries) error {
		if j, err := q.ServerJobGet(ctx, t.id); err != nil {
			return err
		} else if j.Stopping == 1 {
			return moveFails{code: codeStopped}
		}
		n, err := q.PhoneMove(ctx, db.PhoneMoveParams{Machine: d.To.Machine, Placement: d.To.Placement, ID: PhoneID, Was: d.From.Placement})
		if err != nil {
			return err
		}
		if n != 1 {
			return moveFails{code: codeGone}
		}
		ways, err := q.WaysBackOf(ctx, MoveThing)
		if err != nil {
			return err
		}
		for _, w := range ways {
			if w.Machine == d.To.Machine {
				if _, err := q.WayBackDelete(ctx, w.Job); err != nil {
					return err
				}
			}
		}
		// The data at a lost machine is no way back: it is newer, and nobody can reach it.
		if t.kind != machines.PhoneReclaims {
			if err := q.WayBackPut(ctx, db.WayBackPutParams{
				Job: t.id, Thing: MoveThing, Kind: "move", Machine: d.From.Machine, Placement: d.From.Placement, LeftAt: now.Unix(), DeleteAt: now.Add(moveKeeps).Unix(),
			}); err != nil {
				return err
			}
		}
		if d.To.Machine != "" {
			if err := q.PhoneFillsForget(ctx, d.To.Machine); err != nil {
				return err
			}
		}
		n, err = q.ServerJobStep(ctx, db.ServerJobStepParams{Step: string(t.at), Data: d.encode(), ID: t.id})
		return errors.Join(err, noWay(n))
	})
	if err != nil {
		return err
	}
	t.d = d
	if err := t.secure(); err != nil {
		return err
	}
	return t.arrive(ctx)
}

// arrive makes everything else follow the phone. It is repeated by confirm, for a server that ended right after change.
func (t *trip) arrive(ctx context.Context) error {
	if err := t.o.Ground.PhoneMoved(ctx); err != nil {
		return moveWaits{codeAway}
	}
	t.o.Fleet.arrivedElsewhere()
	return nil
}

func (t *trip) confirm(ctx context.Context) error {
	if err := t.arrive(ctx); err != nil {
		return err
	}
	// Before the trial ends well, so that no phone goes on that its machine does not know as the one in use.
	if err := inUse(ctx, t.to, t.d.To.Placement); err != nil && !errors.Is(err, machines.ErrNotFound) {
		return errors.Join(err, moveWaits{codeAway})
	}
	if p, ok := devices.As[devices.Trier](t.to); ok {
		// ErrState is a trial that is over: the phone stopped there, and starts again below as at any other time.
		if err := p.ConfirmTrial(ctx, PhoneID); err != nil && !errors.Is(err, devices.ErrState) && !errors.Is(err, devices.ErrNotFound) {
			return errors.Join(err, moveWaits{codeAway})
		}
	}
	return nil
}

func (t *trip) sweep(ctx context.Context) error {
	if t.kind == machines.PhoneReclaims {
		if err := t.confirm(ctx); err != nil {
			return err
		}
	}
	r, err := t.o.Fleet.row(ctx)
	if err != nil {
		return err
	}
	if r.State == desiredRunning {
		err = t.o.Fleet.power(ctx)
	} else {
		err = t.o.Fleet.halt(ctx)
	}
	if err != nil {
		t.o.Log.Warn("the phone is not as it is wanted after its move", "device", PhoneID, "error", err)
		t.o.Fleet.resumed.Store(false)
	}
	t.letGo()
	if err != nil {
		t.o.Fleet.wakeUp()
	}
	t.o.Moved(context.WithoutCancel(ctx), t.d.Cross != "")
	if len(t.d.Files) > 0 && t.o.Swaps != nil {
		err = errors.Join(err, t.o.Swaps.Clear(ctx, false))
	}
	if t.o.Carry != nil && t.kind == machines.PhoneMoves {
		err = errors.Join(err, t.o.Carry.End(ctx, t.job()))
	}
	if err != nil {
		return moveFails{code: string(t.at), err: err}
	}
	return nil
}
