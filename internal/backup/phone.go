package backup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/places"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	tagPeer  = "popcan.peer:"
	tagImage = "popcan.image:"
	tagLabel = "popcan.label:"

	noPeer = -1

	// passingKeep is how long a copy before an update and the way back of a system update stay.
	passingKeep = 7 * 24 * time.Hour
	tidyEvery   = time.Hour
	copyPrefix  = "backup-"
	restAnew    = "phone anew"
)

// PhoneData is where the data of the phone lies while it is off.
type PhoneData struct {
	Volume string
	Peer   *uint32
	Image  string
	// Arch is the processor of the phone's machine in the words of Go, empty while it is not known.
	Arch string
}

// PhoneVolume is a copy of the phone's data in a volume of its own.
type PhoneVolume struct {
	Ref     string
	Created time.Time
	// Update marks the copy an update of the phone's system made for its way back.
	Update bool
}

type Phone interface {
	// Size is how much the data of the phone takes.
	Size(ctx context.Context) (int64, error)
	// Read runs f with the phone off. It answers fleet.ErrNotRunning when f is done and the phone is not back yet.
	Read(ctx context.Context, f func(PhoneData) error) error
	// Make makes the phone without starting it. It answers an error while its Android is not here yet.
	Make(ctx context.Context) error
	// Want says that the phone is to be on as soon as it may be.
	Want(ctx context.Context) error
	// Empty makes a volume for a copy that is put back later.
	Empty(ctx context.Context, name string, peer *uint32) (ref, volume string, err error)
	// Restore puts a copy back. first gets the data that goes, with the phone off, and its error leaves the phone as it was;
	// nil for a phone on another machine. fleet.ErrHalf leaves the rest to the phone, which tells RestoreEnded.
	Restore(ctx context.Context, ref string, first func(PhoneData) error) error
	// OrderRestore leaves a restore the last server did not end to the phone, which tells RestoreEnded.
	OrderRestore(ctx context.Context, ref string) error
	Drop(ctx context.Context, ref string) error
	Volumes(ctx context.Context) ([]PhoneVolume, error)
}

type BackupItem struct {
	ID       string        `json:"id"`
	Trigger  string        `json:"trigger" enum:"manual,before-update,weekly,before-restore"`
	Status   string        `json:"status" enum:"running,done,failed,deleting"`
	Created  int64         `json:"created"`
	Finished int64         `json:"finished,omitempty"`
	Size     int64         `json:"size" doc:"Bytes of the phone's data"`
	Added    int64         `json:"added" doc:"Bytes the backups grew by"`
	Error    BackupTrouble `json:"error,omitempty"`
	Label    string        `json:"label,omitempty" doc:"What the backup was made for: app:<package>"`
	Unread   int           `json:"unread,omitempty" doc:"Files that could not be read and are missing in it"`
	Pinned   bool          `json:"pinned"`
	Places   []BackupSpot  `json:"places" doc:"Where it lies or should lie, this server first"`
}

type BackupListResult struct {
	Items []BackupItem `json:"items"`
	Next  string       `json:"next,omitempty"`
}

type BackupWayBack struct {
	ID      string `json:"id" doc:"For backups-restore"`
	Created int64  `json:"created"`
	Until   int64  `json:"until" doc:"When it goes, unless another update takes its place before"`
}

type BackupStatus struct {
	Running      bool                `json:"running" doc:"Work on a backup goes on, Popcan's own included"`
	Waiting      bool                `json:"waiting,omitempty" doc:"A backup of the phone by hand begins once the work going on is over. The phone stays on until then"`
	First        bool                `json:"first,omitempty" doc:"There is no backup of the phone yet, and one is made as soon as the phone runs and nobody uses it"`
	DevicesReady bool                `json:"devicesReady"`
	PhoneThere   bool                `json:"phoneThere,omitempty" doc:"The phone runs on another server, so it is off only for the first part of a backup"`
	PhoneCopy    int64               `json:"phoneCopy,omitempty" doc:"When the newest whole backup of the phone was made; absent when there is none"`
	PhoneCount   int                 `json:"phoneCount" doc:"Backups of the phone"`
	PhoneBytes   int64               `json:"phoneBytes" doc:"What all of them take on this server together"`
	PhoneDue     int64               `json:"phoneDue,omitempty" doc:"From when on the next weekly backup may be made; absent when there is none yet or none is planned"`
	Weekly       *BackupWeeklyTry    `json:"weekly,omitempty" doc:"How service time ended with the weekly backup last time"`
	Free         int64               `json:"free,omitempty" doc:"Free bytes on the disk of the backups"`
	PhoneNeeded  int64               `json:"phoneNeeded,omitempty" doc:"About how many free bytes the next backup of the phone needs; absent before the first"`
	PhoneAnew    bool                `json:"phoneAnew,omitempty" doc:"The backups of the phone here are damaged and cannot be mended. New ones begin as soon as the phone can be stopped"`
	WayBack      *BackupWayBack      `json:"wayBack,omitempty" doc:"The phone from before the last update of its system"`
	Arriving     bool                `json:"arriving,omitempty" doc:"The phone came with a move and is brought back as soon as its Android and enough room are here. Until then the phone does not start, unless backups-arriving-empty says so"`
	Restoring    *BackupRestoreState `json:"restoring,omitempty"`
	LastRestore  *BackupRestore      `json:"lastRestore,omitempty"`
}

type BackupRestoreState struct {
	ID string `json:"id"`
}

type BackupRestore struct {
	ID          string        `json:"id"`
	Error       BackupTrouble `json:"error,omitempty" doc:"interrupted: Popcan ended meanwhile or gave up after several tries"`
	Half        bool          `json:"half,omitempty" doc:"The phone's data is not whole, so it stays off until a backup is back"`
	Copy        string        `json:"copy,omitempty" doc:"The backup of the phone as it was before"`
	CopySkipped BackupTrouble `json:"copySkipped,omitempty" doc:"Why there is no such backup"`
	Finished    int64         `json:"finished,omitempty"`
}

type phoneState struct {
	phone    Phone
	weekly   func(ctx context.Context) *BackupWeeklyTry
	failed   func(ctx context.Context, id string, why BackupTrouble)
	progress *BackupRestoreState
	last     *lastRestore
	// order is the restore that did not end yet. handed says that the phone goes on with it by itself.
	order  *lastRestore
	handed bool
	tidied time.Time
	// waiting is the backup by hand that begins when the work going on is over.
	waiting string
	// listed are the volumes of the last look, for the panel while the phone's machine says nothing.
	listed []PhoneVolume
}

// SetPhone says how the phone is reached. The restore the last server began is taken up with ResumePhone.
func (p *Popcan) SetPhone(x Phone) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ph.phone = x
}

// SetWeekly tells how service time ended with the weekly backup of the phone.
func (p *Popcan) SetWeekly(f func(context.Context) *BackupWeeklyTry) { p.ph.weekly = f }

func (p *Popcan) OnPhoneFailure(f func(ctx context.Context, id string, why BackupTrouble)) {
	p.ph.failed = f
}

func (p *Popcan) phone() Phone {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.ph.phone
}

func phoneTags(id, trigger, label string, d PhoneData) []string {
	out := []string{tagFormat, tagWhy + trigger, tagID + id}
	if d.Arch != "" {
		out = append(out, tagArch+d.Arch)
	}
	if d.Peer != nil {
		out = append(out, tagPeer+strconv.FormatUint(uint64(*d.Peer), 10))
	}
	if d.Image != "" {
		out = append(out, tagImage+d.Image)
	}
	if label != "" {
		out = append(out, tagLabel+label)
	}
	return out
}

// phoneItem is the row of a backup of the phone, from what its tags say.
func phoneItem(id string, x engine.Snapshot) db.BackupItemPutParams {
	it := db.BackupItemPutParams{
		ID: id, Thing: ThingPhone, Trigger: triggerManual, Status: itemDone, CreatedAt: max(x.At.UnixMilli(), 0), FinishedAt: max(x.At.UnixMilli(), 0),
		Size: max(x.Size, 0), Added: max(x.Added, 0), Unread: int64(max(x.Unread, 0)), Parts: "[]", Contents: "[]", Peer: noPeer,
	}
	for _, t := range x.Tags {
		if v, ok := strings.CutPrefix(t, tagWhy); ok && slices.Contains([]string{triggerUpdate, triggerWeekly, triggerRestore}, v) {
			it.Trigger = v
		} else if v, ok := strings.CutPrefix(t, tagPeer); ok {
			if n, err := strconv.ParseUint(v, 10, 32); err == nil {
				it.Peer = int64(n)
			}
		} else if v, ok := strings.CutPrefix(t, tagImage); ok && len(v) < 200 {
			it.Image = v
		} else if v, ok := strings.CutPrefix(t, tagLabel); ok && ValidLabel(v) {
			it.Label = v
		}
	}
	return it
}

func toItem(x OwnBackup) BackupItem {
	return BackupItem{
		ID: x.ID, Trigger: x.Trigger, Status: x.Status, Created: x.Created, Finished: x.Finished, Size: x.Size, Added: x.Added, Error: x.Error,
		Label: x.Label, Unread: x.Unread, Pinned: x.Pinned, Places: x.Places,
	}
}

func (p *Popcan) GetPhone(ctx context.Context, id string) (BackupItem, error) {
	if !ids.Valid(id, idPrefix) {
		return BackupItem{}, ErrNotFound
	}
	if r, err := p.q.BackupItemGet(ctx, id); err != nil || r.Thing != ThingPhone {
		return BackupItem{}, ErrNotFound
	}
	x, err := p.Get(ctx, id)
	return toItem(x), err
}

func (p *Popcan) ListPhone(ctx context.Context, cursor string, limit int) (BackupListResult, error) {
	l, err := p.listOf(ctx, ThingPhone, cursor, limit)
	out := BackupListResult{Items: make([]BackupItem, 0, len(l.Items)), Next: l.Next}
	for _, x := range l.Items {
		out.Items = append(out.Items, toItem(x))
	}
	return out, err
}

func (p *Popcan) PinPhone(ctx context.Context, id string, pinned bool) (BackupItem, error) {
	if _, err := p.GetPhone(ctx, id); err != nil {
		return BackupItem{}, err
	}
	x, err := p.Pin(ctx, id, pinned)
	return toItem(x), err
}

func (p *Popcan) DeletePhone(ctx context.Context, id string) error {
	if _, err := p.GetPhone(ctx, id); err != nil {
		return err
	}
	_, err := p.Delete(ctx, id)
	return err
}

// StartPhone backs the phone up in the background and answers the backup that began.
func (p *Popcan) StartPhone(ctx context.Context) (BackupItem, error) {
	if p.half() {
		return BackupItem{}, fleet.ErrHalf
	}
	if err := p.s.turn(ctx); errors.Is(err, ErrBusy) {
		return p.queuePhone(ctx)
	} else if err != nil {
		return BackupItem{}, err
	}
	err, id := ErrInvalid, ""
	if p.phone() != nil {
		if err = p.able(ctx); err == nil {
			id, err = p.record(ctx, ThingPhone, triggerManual, "")
		}
	}
	if err != nil {
		p.end()
		return BackupItem{}, err
	}
	p.doing(ctx, BackupWork{Kind: "backup", Thing: ThingPhone, Backup: id})
	it, err := p.GetPhone(ctx, id)
	p.background(func(ctx context.Context) { _ = p.makePhone(ctx, id, triggerManual, "") })
	return it, err
}

// queuePhone lists a backup of the phone that begins once the work going on is over. One that is being made, or waits
// already, is the answer to another wish. While something is put back the answer stays ErrBusy.
func (p *Popcan) queuePhone(ctx context.Context) (BackupItem, error) {
	if p.phone() == nil {
		return BackupItem{}, ErrInvalid
	}
	p.asking.Lock()
	defer p.asking.Unlock()
	p.mu.Lock()
	id, work, back := p.ph.waiting, p.work, p.restoring != nil || p.ph.progress != nil || p.ph.order != nil
	p.mu.Unlock()
	switch {
	case id != "":
	case back || work != nil && slices.Contains([]string{"restore", "move", "start-over"}, work.Kind):
		return BackupItem{}, ErrBusy
	case work != nil && work.Kind == "backup" && work.Thing == ThingPhone && work.Backup != "":
		id = work.Backup
	}
	if id != "" {
		return p.GetPhone(ctx, id)
	}
	id, err := p.record(ctx, ThingPhone, triggerManual, "")
	if err != nil {
		return BackupItem{}, err
	}
	p.waitsPhone(id)
	it, err := p.GetPhone(ctx, id)
	p.s.spawn(func() {
		ctx := p.s.life
		err := p.turnOfApp(ctx)
		p.waitsPhone("")
		if err != nil {
			p.phoneFailed(ctx, id, err)
			return
		}
		defer p.kick()
		defer p.end()
		if p.half() {
			p.phoneFailed(ctx, id, fleet.ErrHalf)
			return
		}
		_ = p.makePhone(ctx, id, triggerManual, "")
	})
	return it, err
}

func (p *Popcan) waitsPhone(id string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ph.waiting = id
}

// CreatePhone backs the phone up before an update of what label names.
func (p *Popcan) CreatePhone(ctx context.Context, label string) (BackupItem, error) {
	if !ValidLabel(label) {
		return BackupItem{}, ErrInvalid
	}
	return p.phoneNow(ctx, triggerUpdate, label)
}

// WeeklyDue says that a weekly backup of the phone is planned and the last one is six days old.
func (p *Popcan) WeeklyDue(ctx context.Context) (bool, error) {
	plan, err := p.PhonePlan(ctx)
	if err != nil || plan.Preset == presetOff {
		return false, err
	}
	if p.phoneAnew(ctx) {
		return true, nil
	}
	at, err := p.lastWeekly(ctx)
	return p.s.now().Sub(at) >= weeklyEvery, err
}

// phoneAnew says that the area of the phone here is only read any more and none with a backup has taken its place, so
// that every copy here is an earlier one. Without a plan the next backup by hand makes the new area.
func (p *Popcan) phoneAnew(ctx context.Context) bool {
	all, err := p.q.BackupAreasAll(ctx, ThingPhone)
	if err != nil {
		return false
	}
	old := false
	for _, a := range all {
		if a.Place != places.Here {
			continue
		}
		if a.Old == areaOld {
			old = true
			continue
		}
		spots, err := p.q.BackupSpotsIn(ctx, a.ID)
		if err != nil || a.Old == 0 && slices.ContainsFunc(spots, func(s db.BackupSpot) bool { return s.State == spotDone }) {
			return false
		}
	}
	if !old {
		return false
	}
	plan, err := p.PhonePlan(ctx)
	return err == nil && plan.Preset != presetOff
}

// PhoneAnew says that the phone should be backed up as soon as it can be stopped, not only when a week is over. A try
// that failed rests first.
func (p *Popcan) PhoneAnew(ctx context.Context) bool {
	return p.phoneAnew(ctx) && !p.resting(restAnew)
}

func (p *Popcan) lastWeekly(ctx context.Context) (time.Time, error) {
	rows, err := p.q.BackupItemsDone(ctx, db.BackupItemsDoneParams{Thing: ThingPhone, Limit: maxRows})
	if err != nil {
		return time.Time{}, err
	}
	whole, _, err := p.lies(ctx, rows)
	for _, r := range rows {
		if r.Trigger == triggerWeekly && whole[r.ID] {
			return time.UnixMilli(r.CreatedAt), err
		}
	}
	return time.Time{}, err
}

func (p *Popcan) CreateWeekly(ctx context.Context) (BackupItem, error) {
	it, err := p.phoneNow(ctx, triggerWeekly, "")
	if it.Status == itemDone {
		p.rested(restAnew, nil)
	} else if !errors.Is(err, ErrBusy) {
		p.rested(restAnew, err)
	}
	return it, err
}

// phoneNow answers a finished backup also beside an error, when the phone did not come back in time.
func (p *Popcan) phoneNow(ctx context.Context, trigger, label string) (BackupItem, error) {
	if p.half() {
		return BackupItem{}, fleet.ErrHalf
	}
	if err := p.s.turn(ctx); err != nil {
		return BackupItem{}, err
	}
	defer p.kick()
	defer p.end()
	if p.phone() == nil {
		return BackupItem{}, ErrInvalid
	}
	id, err := p.record(ctx, ThingPhone, trigger, label)
	if err != nil {
		return BackupItem{}, err
	}
	late := p.makePhone(ctx, id, trigger, label)
	if late != nil && !errors.Is(late, fleet.ErrNotRunning) {
		return BackupItem{}, late
	}
	it, err := p.GetPhone(context.WithoutCancel(ctx), id)
	return it, errors.Join(late, err)
}

// phoneNeeds is how much room a backup of the phone takes: all of its data the first time, then about what the last
// ones added.
func (p *Popcan) phoneNeeds(ctx context.Context, size int64) (int64, error) {
	rows, err := p.q.BackupItemsDone(ctx, db.BackupItemsDoneParams{Thing: ThingPhone, Limit: 3})
	if err != nil || len(rows) == 0 {
		return fleet.CopyNeeds(size), err
	}
	grows := size / 10
	for _, r := range rows[:max(len(rows)-1, 1)] {
		grows = max(grows, r.Added)
	}
	return min(fleet.CopyNeeds(size), fleet.CopyNeeds(grows)), nil
}

func (p *Popcan) phoneRoom(ctx context.Context, more int64) error {
	size, err := p.phone().Size(ctx)
	if err != nil {
		return ctx.Err()
	}
	need, err := p.phoneNeeds(ctx, size)
	if free := p.s.freeBytes(); err == nil && free > 0 && free < need+more {
		return fleet.ErrNoSpace
	}
	return err
}

// PhoneRoom answers fleet.ErrNoSpace when there is no room for a backup of the phone.
func (p *Popcan) PhoneRoom(ctx context.Context) error {
	if p.phone() == nil {
		return ErrInvalid
	}
	return p.phoneRoom(ctx, 0)
}

// makePhone fills a recorded backup of the phone, always on this server first. Everything that can fail before is done
// while the phone still runs. fleet.ErrNotRunning says that the backup is whole and only the phone is not back.
func (p *Popcan) makePhone(ctx context.Context, id, trigger, label string) error {
	said := p.doing(ctx, BackupWork{Kind: "backup", Thing: ThingPhone, Backup: id})
	err := p.able(ctx)
	if err == nil {
		err = p.phoneRoom(ctx, 0)
	}
	if err == nil {
		err = p.savePhone(ctx, id, trigger, label, p.phone().Read, said)
	}
	return p.phoneMade(ctx, id, err)
}

func (p *Popcan) phoneMade(ctx context.Context, id string, err error) error {
	if err != nil && !errors.Is(err, fleet.ErrNotRunning) {
		p.phoneFailed(ctx, id, err)
		return err
	}
	if p.o.Finished != nil {
		p.o.Finished(context.WithoutCancel(ctx), id)
	}
	return errors.Join(err, p.keepPhone(context.WithoutCancel(ctx)))
}

func (p *Popcan) phoneFailed(ctx context.Context, id string, err error) {
	why := TroubleOf(err)
	if ctx.Err() != nil || p.s.life.Err() != nil {
		why = TroubleInterrupted
	}
	ctx = context.WithoutCancel(ctx)
	if _, err := p.q.BackupItemEnd(ctx, db.BackupItemEndParams{Status: itemFailed, FinishedAt: p.s.now().UnixMilli(), Error: string(why), ID: id}); err != nil {
		p.o.Log.WarnContext(ctx, "a failed backup is not in the list", "backup", id, "err", err)
	}
	if p.ph.failed != nil && why != TroubleInterrupted {
		p.ph.failed(ctx, id, why)
	}
}

func (p *Popcan) savePhone(ctx context.Context, id, trigger, label string, read func(context.Context, func(PhoneData) error) error, said func(engine.Progress)) error {
	row, err := p.areaIn(ctx, ThingPhone, places.Here)
	if err != nil {
		return err
	}
	it, err := p.q.BackupItemGet(ctx, id)
	if err != nil {
		return err
	}
	var got engine.Snapshot
	var tags []string
	var late error
	if err := p.with(ctx, &row, true, func(a engine.Area) error {
		var failed error
		err := read(ctx, func(d PhoneData) error {
			tags = phoneTags(id, trigger, label, d)
			got, failed = p.eng.Backup(ctx, a, engine.Source{Volume: d.Volume}, tags, said)
			p.step("phone read")
			return nil
		})
		if failed == nil && got.ID == "" {
			if failed = err; p.there(ctx) {
				failed = errors.Join(engine.ErrElsewhere, err)
			}
		}
		late = err
		if failed == nil || errors.Is(failed, engine.ErrPartly) {
			fitted(&row)
			p.measure(ctx, &row, a)
		}
		return failed
	}); err != nil && !errors.Is(err, engine.ErrPartly) {
		return err
	}
	ctx = context.WithoutCancel(ctx)
	got.Tags = tags
	done := phoneItem(id, got)
	done.Trigger, done.CreatedAt, done.FinishedAt = trigger, it.CreatedAt, p.s.now().UnixMilli()
	if err := p.tx(ctx, func(q *db.Queries) error {
		return errors.Join(q.BackupItemPut(ctx, done), q.BackupSpotPut(ctx, db.BackupSpotPutParams{BackupID: id, AreaID: row.ID, Snapshot: got.ID, State: spotDone, At: done.FinishedAt}))
	}); err != nil {
		return err
	}
	p.step("phone listed")
	plan, err := p.PhonePlan(ctx)
	if err != nil {
		return err
	}
	for _, place := range plan.Places {
		if at, ok, err := p.areaOf(ctx, ThingPhone, place); place != places.Here && err == nil && ok {
			if err := p.q.BackupSpotPut(ctx, db.BackupSpotPutParams{BackupID: id, AreaID: at.ID, State: spotWaiting}); err != nil {
				return err
			}
		}
	}
	if late != nil {
		p.o.Log.WarnContext(ctx, "the phone is backed up but not back yet", "backup", id, "err", late)
		return errors.Join(fleet.ErrNotRunning, late)
	}
	return nil
}

// keepPhone marks what no rule keeps. One made by hand stays until the owner deletes it.
func (p *Popcan) keepPhone(ctx context.Context) error {
	plan, err := p.PhonePlan(ctx)
	if err != nil {
		return err
	}
	rows, err := p.q.BackupItemsDone(ctx, db.BackupItemsDoneParams{Thing: ThingPhone, Limit: maxRows})
	if err != nil {
		return err
	}
	whole, free, err := p.lies(ctx, rows)
	if err != nil {
		return err
	}
	now, last := p.s.now(), lastGood(plan, rows, whole)
	var goes, weekly []string
	var times []time.Time
	for _, r := range rows {
		at := time.UnixMilli(r.CreatedAt)
		switch {
		case r.Pinned != 0 || at.After(now) || !free[r.ID] || r.ID == last:
		case r.Trigger == triggerUpdate || r.Trigger == triggerRestore:
			if now.Sub(at) >= passingKeep {
				goes = append(goes, r.ID)
			}
		case r.Trigger == triggerWeekly && whole[r.ID] && plan.Preset != presetOff:
			weekly, times = append(weekly, r.ID), append(times, at.In(now.Location()))
		}
	}
	for i, stays := range keepers(times, plan.Rules.Keep) {
		if !stays {
			goes = append(goes, weekly[i])
		}
	}
	for _, id := range goes {
		if _, err := p.q.BackupItemGo(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

func (p *Popcan) PhoneStatus(ctx context.Context) BackupStatus {
	st := BackupStatus{Free: p.s.freeBytes()}
	if n, err := p.q.BackupItemsCount(ctx, ThingPhone); err == nil {
		st.PhoneCount, st.PhoneCopy = int(n.N), n.Newest/1000
	}
	if all, err := p.q.BackupAreasAll(ctx, ThingPhone); err == nil {
		for _, a := range all {
			if a.Place == places.Here {
				st.PhoneBytes += a.Bytes
			}
		}
	}
	if last, err := p.q.BackupItemsDone(ctx, db.BackupItemsDoneParams{Thing: ThingPhone, Limit: 1}); err == nil && len(last) == 1 {
		st.PhoneNeeded, _ = p.phoneNeeds(ctx, last[0].Size)
	}
	if plan, err := p.PhonePlan(ctx); err == nil && plan.Preset != presetOff {
		if at, err := p.lastWeekly(ctx); err == nil && !at.IsZero() {
			st.PhoneDue = at.Add(weeklyEvery).Unix()
		}
	}
	if p.ph.weekly != nil {
		st.Weekly = p.ph.weekly(ctx)
	}
	st.Running, st.Arriving = p.s.Running(), p.arriving() != ""
	st.PhoneAnew, st.First = p.phoneAnew(ctx), p.PhoneFirst(ctx)
	if x := p.phone(); x != nil {
		st.DevicesReady, st.PhoneThere = true, p.there(ctx)
		p.mu.Lock()
		needed := ""
		if p.ph.last != nil {
			needed = p.ph.last.Ref
		}
		p.mu.Unlock()
		if list, err := p.volumesNow(ctx, x, st.PhoneThere); err == nil {
			for _, v := range list {
				if v.Update && (p.s.now().Sub(v.Created) < passingKeep || v.Ref == needed) && (st.WayBack == nil || v.Created.Unix() > st.WayBack.Created) {
					st.WayBack = &BackupWayBack{ID: v.Ref, Created: v.Created.Unix(), Until: max(v.Created.Add(passingKeep).Unix(), p.s.now().Unix())}
				}
			}
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	st.Waiting = p.ph.waiting != ""
	if p.ph.progress != nil {
		x := *p.ph.progress
		st.Restoring = &x
	}
	if p.ph.last != nil {
		l := p.ph.last.BackupRestore
		st.LastRestore = &l
	}
	return st
}

// volumesNow answers for a phone on another machine with what was there last when that machine says nothing.
func (p *Popcan) volumesNow(ctx context.Context, x Phone, away bool) ([]PhoneVolume, error) {
	short := ctx
	if away {
		var stop context.CancelFunc
		short, stop = context.WithTimeout(ctx, p.glance)
		defer stop()
	}
	list, err := x.Volumes(short)
	p.mu.Lock()
	defer p.mu.Unlock()
	if err == nil {
		p.ph.listed = list
	} else if away && ctx.Err() == nil {
		return p.ph.listed, nil
	}
	return list, err
}

func (p *Popcan) lastFile() string { return filepath.Join(p.s.data, lastFile) }

func (p *Popcan) order(l lastRestore) error {
	if err := writeNote(p.lastFile(), l, p.s.sync, p.s.rename); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ph.order, p.ph.progress = &l, &BackupRestoreState{ID: l.ID}
	return nil
}

// RestorePhone brings a backup of the phone into a volume of its own and puts that back once it is whole. id may also
// be the way back of the last system update, which is such a volume already.
func (p *Popcan) RestorePhone(ctx context.Context, id, place string) (BackupRestoreState, error) {
	return p.restorePhone(ctx, id, place, false)
}

func (p *Popcan) restorePhone(ctx context.Context, id, place string, arriving bool) (BackupRestoreState, error) {
	x := p.phone()
	if x == nil {
		return BackupRestoreState{}, ErrInvalid
	}
	open := lastRestore{ID: id, Open: true, Making: true}
	var it db.BackupItem
	var spot db.BackupSpotsOfRow
	if ids.Valid(id, idPrefix) {
		var err error
		if it, spot, err = p.sourceOf(ctx, id, place); err != nil {
			return BackupRestoreState{}, err
		}
		if it.Thing != ThingPhone {
			return BackupRestoreState{}, ErrNotFound
		}
		p.mu.Lock()
		if l := p.ph.last; l != nil && l.ID == id {
			open.Ref = l.Ref
		}
		p.mu.Unlock()
	} else {
		if err := p.reach(ctx); err != nil {
			return BackupRestoreState{}, err
		}
		list, err := x.Volumes(ctx)
		if err != nil {
			return BackupRestoreState{}, err
		}
		if !slices.ContainsFunc(list, func(v PhoneVolume) bool { return v.Ref == id && v.Update }) {
			return BackupRestoreState{}, ErrNotFound
		}
		open.Ref = id
	}
	if err := p.s.turn(ctx); err != nil {
		return BackupRestoreState{}, err
	}
	p.mu.Lock()
	open.Half = p.ph.last != nil && p.ph.last.Half
	p.mu.Unlock()
	var err error
	if arriving && p.arriving() != id {
		err = ErrBusy
	} else if open.Ref == "" {
		err = p.able(ctx)
	}
	if err == nil {
		err = p.order(open)
	}
	if err != nil {
		p.end()
		return BackupRestoreState{}, err
	}
	p.doing(ctx, BackupWork{Kind: "restore", Thing: ThingPhone, Backup: id, Place: spot.Place})
	p.s.bg.Go(func() {
		defer p.kick()
		if p.bringPhone(p.s.life, open, it, spot) {
			p.end()
		}
	})
	return BackupRestoreState{ID: id}, nil
}

// bringPhone answers false when the phone goes on with the restore by itself and keeps the turn for it.
func (p *Popcan) bringPhone(ctx context.Context, l lastRestore, it db.BackupItem, spot db.BackupSpotsOfRow) bool {
	x := p.phone()
	var first func(PhoneData) error
	err := p.reach(ctx)
	if err == nil {
		first, err = p.fetchPhone(ctx, &l, it, spot)
	}
	if err == nil {
		if err = x.Restore(ctx, l.Ref, first); errors.Is(err, fleet.ErrHalf) && p.hand() {
			return false
		}
		if errors.Is(err, fleet.ErrNotRunning) {
			err = nil
		}
	}
	full := p.fullThere(ctx, err)
	p.mu.Lock()
	// What the phone said already stands. A server that ends leaves the rest open.
	if p.ph.order != nil && (err == nil || p.s.life.Err() == nil) {
		p.closePhone(l, err, full)
	}
	p.ph.progress = nil
	p.mu.Unlock()
	p.came(ctx)
	return true
}

// half says that the phone's data is not whole: it stays off until a backup is back.
func (p *Popcan) half() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.ph.last != nil && p.ph.last.Half
}

// hand leaves the open restore to the phone, unless it told the end meanwhile.
func (p *Popcan) hand() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ph.handed = p.ph.order != nil
	return p.ph.handed
}

// fetchPhone fills a volume with a backup while the phone goes on, unless a try before left one, and answers what is
// left to do once the phone is off.
func (p *Popcan) fetchPhone(ctx context.Context, l *lastRestore, it db.BackupItem, spot db.BackupSpotsOfRow) (first func(PhoneData) error, err error) {
	x := p.phone()
	now, err := x.Size(ctx)
	if err != nil {
		now = 0
	}
	none := errors.Is(err, devices.ErrNotFound)
	more := max(it.Size-now, 0)
	if l.Ref == "" {
		more += it.Size
	}
	grows := max(it.Size-now, 0)
	if more, err = p.moreHere(ctx, more, it.Size, spot.Place); err != nil {
		return nil, err
	}
	if free := p.s.freeBytes(); more > 0 && free > 0 && free < more+spare {
		return nil, errNoRoom
	}
	// A phone that was not made yet has nothing to back up, and one whose data is not whole nothing worth it.
	copies, away := false, p.there(ctx)
	l.CopySkipped = ""
	if !none && !p.blank(l.ID, now) {
		if copies = !l.Half; l.Half {
			l.CopySkipped = TroubleDamaged
		}
	}
	said := p.doing(ctx, BackupWork{Kind: "restore", Thing: ThingPhone, Backup: l.ID, Place: spot.Place})
	if l.Ref == "" {
		if err := p.unpackPhone(ctx, l, it, spot, said); err != nil {
			return nil, err
		}
	}
	p.step("volume whole")
	ready := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		p.step("phone copied first")
		l.Making = false
		err := p.order(*l)
		p.step("restore ordered")
		return err
	}
	if !copies {
		return nil, ready()
	}
	if away {
		// The copy has to leave that machine, and the phone does not stay off for that.
		id, err := p.phoneFirst(ctx, 0)
		if err == nil {
			err = p.makePhone(ctx, id, triggerRestore, "")
		}
		l.copied(id, err)
		return nil, ready()
	}
	id, err := p.phoneFirst(ctx, grows)
	if err != nil {
		l.copied(id, err)
		return nil, ready()
	}
	said = p.doing(ctx, BackupWork{Kind: "backup", Thing: ThingPhone, Backup: id})
	return func(d PhoneData) error {
		if d.Volume == "" {
			l.copied("", p.phoneMade(ctx, id, engine.ErrDamaged))
			return ready()
		}
		read := func(_ context.Context, f func(PhoneData) error) error { return f(d) }
		l.copied(id, p.phoneMade(ctx, id, p.savePhone(ctx, id, triggerRestore, "", read, said)))
		p.doing(ctx, BackupWork{Kind: "restore", Thing: ThingPhone, Backup: l.ID, Place: spot.Place})
		return ready()
	}, nil
}

// phoneFirst records the backup of what a restore replaces, when it can be made.
func (p *Popcan) phoneFirst(ctx context.Context, more int64) (string, error) {
	err := p.able(ctx)
	if err == nil {
		err = p.phoneRoom(ctx, more)
	}
	if err != nil {
		return "", err
	}
	return p.record(ctx, ThingPhone, triggerRestore, "")
}

// copied notes the backup of what a restore replaces. The restore goes on without it and says why.
func (l *lastRestore) copied(id string, err error) {
	if l.Copy, l.CopySkipped = id, ""; err != nil && !errors.Is(err, fleet.ErrNotRunning) {
		l.Copy, l.CopySkipped = "", TroubleOf(err)
	}
}

func (p *Popcan) unpackPhone(ctx context.Context, l *lastRestore, it db.BackupItem, spot db.BackupSpotsOfRow, said func(engine.Progress)) error {
	x := p.phone()
	var peer *uint32
	if it.Peer >= 0 {
		peer = new(uint32(it.Peer))
	}
	ref, volume, err := x.Empty(ctx, copyPrefix+it.ID, peer)
	if err != nil {
		return err
	}
	p.step("volume made")
	l.Ref = ref
	err = p.order(*l)
	row := db.BackupArea{}
	if err == nil {
		var leave func()
		if ctx, leave, err = p.claim(ctx, spot.Place); err == nil {
			defer leave()
			p.lookFirst(ctx, spot.Place)
			row, err = p.q.BackupAreaGet(ctx, spot.AreaID)
		}
	}
	if err == nil {
		err = p.with(ctx, &row, false, func(a engine.Area) error {
			return p.eng.Restore(ctx, a, spot.Snapshot, "", engine.Target{Volume: volume}, said)
		})
	}
	p.step("volume filled")
	if err != nil && p.s.life.Err() == nil {
		_ = x.Drop(context.WithoutCancel(ctx), ref)
		l.Ref = ""
	}
	return err
}

// closePhone ends the open restore. The caller holds p.mu. An end that cannot be stored takes the order with it: a
// restore done twice would cost what the phone got since.
func (p *Popcan) closePhone(l lastRestore, err error, full bool) {
	l.Open, l.Finished = false, p.s.now().Unix()
	if l.Error = ""; err == nil {
		l.Ref = ""
	} else {
		l.Error = TroubleOf(err)
	}
	if errors.Is(err, fleet.ErrGivenUp) {
		l.Error = TroubleInterrupted
		if full {
			l.Error = TroubleNoSpace
		}
	}
	l.Half = err != nil && (l.Half || errors.Is(err, fleet.ErrHalf))
	p.ph.order, p.ph.last, p.ph.tidied = nil, &l, time.Time{}
	if err := writeNote(p.lastFile(), l, p.s.sync, p.s.rename); err != nil {
		_ = os.Remove(p.lastFile())
	}
}

// RestoreEnded is told by the phone how a copy was put back, before the phone forgets the work.
func (p *Popcan) RestoreEnded(ctx context.Context, ref string, err error) {
	was, full := p.half(), p.fullThere(ctx, err)
	defer func() {
		if !was && p.half() {
			p.mu.Lock()
			why := p.ph.last.Error
			p.mu.Unlock()
			p.s.spawn(func() { p.tell(ctx, Notice{Phone: true, Half: true, Why: why}) })
		}
	}()
	p.mu.Lock()
	if p.ph.order == nil && errors.Is(err, fleet.ErrHalf) && (p.ph.last == nil || p.ph.last.Ref != ref) {
		// An update that could not go back is told like a restore, since only that helps.
		p.closePhone(lastRestore{ID: ref, Ref: ref}, err, full)
	}
	if p.ph.order == nil || p.ph.order.Ref != ref {
		p.mu.Unlock()
		return
	}
	p.closePhone(*p.ph.order, err, full)
	if err == nil {
		p.arrived()
	}
	handed := p.ph.handed
	if p.ph.handed = false; handed {
		p.ph.progress = nil
	}
	p.mu.Unlock()
	if handed {
		p.came(ctx)
		p.end()
		p.kick()
	}
}

// recallPhone reads the last restore. One that was cut off before its volume was whole is over: the phone was not
// touched. Any other takes the turn and waits for ResumePhone.
func (p *Popcan) recallPhone() {
	var l lastRestore
	if !readNote(p.lastFile(), &l) || l.ID == "" {
		return
	}
	switch {
	case !l.Open:
		p.ph.last = &l
	case l.Making:
		l.Ref, l.Making = "", false
		p.closePhone(l, fleet.ErrGivenUp, false)
	default:
		p.ph.order, p.ph.handed, p.ph.progress = &l, true, &BackupRestoreState{ID: l.ID}
		p.s.mu.Lock()
		p.s.running = true
		p.s.mu.Unlock()
		p.work = &BackupWork{Kind: "restore", Thing: ThingPhone, Backup: l.ID}
	}
}

// ResumePhone gives the phone the restore the last server was asked for and did not end.
func (p *Popcan) ResumePhone(ctx context.Context) error {
	p.mu.Lock()
	l, x, handed := p.ph.order, p.ph.phone, p.ph.handed
	p.mu.Unlock()
	if l == nil || !handed {
		return nil
	}
	err := ErrInvalid
	if x != nil {
		err = x.OrderRestore(ctx, l.Ref)
	}
	if err != nil {
		p.RestoreEnded(ctx, l.Ref, errors.Join(fleet.ErrGivenUp, err))
	}
	return err
}

// tidyPhone removes the volumes with copies of the phone that nothing needs, also what a server that ended left. The
// caller has the turn.
func (p *Popcan) tidyPhone(ctx context.Context) error {
	p.mu.Lock()
	x, now := p.ph.phone, p.s.now()
	due := x != nil && now.Sub(p.ph.tidied) >= tidyEvery
	keep := map[string]bool{}
	for _, l := range []*lastRestore{p.ph.order, p.ph.last} {
		if l != nil && l.Ref != "" {
			keep[l.Ref] = true
		}
	}
	p.mu.Unlock()
	if !due {
		return nil
	}
	list, err := x.Volumes(ctx)
	if err != nil {
		return err
	}
	for _, v := range list {
		if keep[v.Ref] || v.Update && now.Sub(v.Created) < passingKeep {
			continue
		}
		err = errors.Join(err, x.Drop(ctx, v.Ref))
	}
	if err == nil {
		p.mu.Lock()
		p.ph.tidied = now
		p.mu.Unlock()
		err = p.keepPhone(ctx)
	}
	return err
}
