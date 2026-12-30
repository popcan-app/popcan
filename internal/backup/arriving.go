package backup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	// notePhone says which phone comes with the backup that waits for the restart, noteArriving which one is still to be
	// brought back after it.
	notePhone    = "phone.json"
	dirPhone     = "phone"
	noteArriving = "arriving.json"
	restArriving = "arriving"

	tagArch = "popcan.arch:"
	// blankPhone is more than a phone that was made and never used takes.
	blankPhone = 64 << 20
)

type leftPhone struct {
	ID   string `json:"id"`
	File bool   `json:"file,omitempty"`
	// Told says that it did not come once and the owner knows.
	Told bool `json:"told,omitempty"`
}

func otherArch(tags []string) bool {
	return slices.ContainsFunc(tags, func(t string) bool {
		arch, ok := strings.CutPrefix(t, tagArch)
		return ok && arch != runtime.GOARCH
	})
}

// thingOf is what an area is of, by its name.
func thingOf(name string) string {
	if app, ok := strings.CutPrefix(name, "app-"); ok {
		if i := len(app) - 6; i > 0 && app[i:i+2] == "--" {
			app = app[:i]
		}
		if spec.ValidCopied(app) {
			return appThing + app
		}
		return ""
	}
	for _, thing := range []string{ThingPopcan, ThingPhone} {
		if name == thing || len(name) == len(thing)+5 && strings.HasPrefix(name, thing+"-") {
			return thing
		}
	}
	return ""
}

func isFolder(at string) bool {
	st, err := os.Stat(at)
	return err == nil && st.IsDir()
}

// fetchLeftPhone brings the area of the phone here and notes it. The start after the restart takes it over.
func (p *Popcan) fetchLeftPhone(ctx context.Context, x *leftIn) error {
	if err := p.dropLeftPhone(); err != nil || x == nil {
		return err
	}
	if x.placed {
		to := engine.Area{Name: "phone-coming", Reach: engine.Reach{Folder: p.arrivalAt(dirPhone)}, Key: x.area.Key}
		from, err := p.reopen(ctx, *x)
		if err != nil {
			return err
		}
		if err := p.copyOne(ctx, from, to, x.snapshot); err != nil {
			return err
		}
		if err := syncTree(p.arrivalAt(dirPhone), p.s.sync); err != nil {
			return err
		}
	}
	p.step("phone here")
	return writeNote(p.arrivalAt(notePhone), leftPhone{ID: x.ID, File: !x.placed}, p.s.sync, p.s.rename)
}

func (p *Popcan) dropLeftPhone() error {
	return errors.Join(os.RemoveAll(p.arrivalAt(notePhone)), os.RemoveAll(p.arrivalAt(dirPhone)))
}

// adoptPhone makes the area that came with the restored backup one of this server and orders the phone back.
func (p *Popcan) adoptPhone() error {
	var l leftPhone
	if !readNote(p.arrivalAt(notePhone), &l) || !ids.Valid(l.ID, idPrefix) || p.pendingID() != "" {
		return nil
	}
	if err := writeNote(p.at(dirBackups, noteArriving), l, p.s.sync, p.s.rename); err != nil {
		return err
	}
	p.step("phone ordered")
	from := p.arrivalAt(dirPhone)
	if l.File {
		from = p.arrivalAt(dirIn, ThingPhone)
	}
	if !isFolder(from) {
		return nil
	}
	areas := AreasDir(p.s.data)
	to := filepath.Join(areas, ThingPhone)
	if isFolder(to) {
		to += "-" + ids.New("")[:4]
	}
	err := os.MkdirAll(areas, 0o700)
	if err == nil {
		err = p.s.rename(from, to)
	}
	p.step("phone adopted")
	return errors.Join(err, p.s.sync(areas))
}

// arriving is the backup of the phone that came with a move and is not back yet.
func (p *Popcan) arriving() string {
	var l leftPhone
	readNote(p.at(dirBackups, noteArriving), &l)
	return l.ID
}

// arrived ends that. The phone may start from then on.
func (p *Popcan) arrived() {
	if err := p.unorder(); err != nil {
		p.o.Log.Warn("the phone of the other server may be brought back twice", "err", err)
	}
}

// PhoneLeft is the owner's word that the phone of the other server does not come back. Its backup stays.
func (p *Popcan) PhoneLeft() error {
	if _, err := os.Stat(p.at(dirBackups, noteArriving)); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return p.unorder()
}

func (p *Popcan) unorder() error {
	return errors.Join(os.RemoveAll(p.at(dirBackups, noteArriving)), p.s.sync(p.at(dirBackups)))
}

// BringPhone is the owner's word that the phone of the other server comes now and is on afterwards.
func (p *Popcan) BringPhone(ctx context.Context) error {
	x := p.phone()
	if x == nil || p.arriving() == "" {
		return nil
	}
	if err := x.Want(ctx); err != nil {
		return err
	}
	p.again()
	return nil
}

// Coming says that the phone of the other server is still to be put in the place of the one here.
func (p *Popcan) Coming() bool { return p.arriving() != "" }

// BeginEmpty is the owner's word that this phone does not wait for the one of the other server, whose backup stays.
func (p *Popcan) BeginEmpty(ctx context.Context) error {
	if err := p.s.turn(ctx); err != nil {
		return err
	}
	defer p.end()
	if p.arriving() == "" {
		return ErrNotFound
	}
	return p.unorder()
}

// came looks how the last restore ended. The phone that is waited for is here, or one that is half stands in its place
// and does not start; after anything else it is waited for.
func (p *Popcan) came(ctx context.Context) {
	p.mu.Lock()
	open, l := p.ph.order != nil, p.ph.last
	p.mu.Unlock()
	switch id := p.arriving(); {
	case id == "" || open || l == nil:
	case l.Half || l.Error == "":
		p.arrived()
	case l.ID == id:
		p.rested(restArriving, errors.New(string(l.Error)))
		p.tellArriving(ctx, l.Error)
	}
}

// tellArriving tells the owner once that the phone did not come.
func (p *Popcan) tellArriving(ctx context.Context, why BackupTrouble) {
	var x leftPhone
	if !readNote(p.at(dirBackups, noteArriving), &x) || x.Told {
		return
	}
	x.Told = true
	if err := writeNote(p.at(dirBackups, noteArriving), x, p.s.sync, p.s.rename); err != nil {
		p.o.Log.Warn("the owner may hear twice that the phone is not here", "err", err)
	}
	p.tell(ctx, Notice{Phone: true, Why: why})
}

// bringArriving restores the phone that came with a move, once its Android is here.
func (p *Popcan) bringArriving(ctx context.Context) {
	var l leftPhone
	readNote(p.at(dirBackups, noteArriving), &l)
	x := p.phone()
	if l.ID == "" || x == nil || p.resting(restArriving) || p.s.Running() {
		return
	}
	if _, err := p.GetPhone(ctx, l.ID); err != nil {
		if p.lookedForPhones(ctx) {
			p.tellArriving(ctx, TroubleGone)
		}
		return
	}
	if l.Told {
		// The owner went on with a new phone meanwhile.
		if size, err := x.Size(ctx); err == nil && size >= blankPhone {
			p.arrived()
			return
		}
	}
	err := x.Make(ctx)
	if err == nil {
		_, err = p.restorePhone(ctx, l.ID, "", true)
	}
	// Its Android still comes, somebody works on the phone, or its place waits for a machine or the owner's word: the next
	// look is soon enough.
	if err == nil || errors.Is(err, ErrBusy) || errors.Is(err, devices.ErrState) || errors.Is(err, wire.ErrAway) || ctx.Err() != nil {
		return
	}
	p.rested(restArriving, err)
	p.o.Log.InfoContext(ctx, "the phone of the other server is not brought back yet", "backup", l.ID, "err", err)
}

func (p *Popcan) lookedForPhones(ctx context.Context) bool {
	rows, err := p.q.BackupAreasAll(ctx, ThingPhone)
	return err == nil && p.known() && !slices.ContainsFunc(rows, func(a db.BackupArea) bool { return !p.marked(p.looked, a.ID) })
}

// blank says that there is nothing on the phone yet that the one of the other server would replace.
func (p *Popcan) blank(id string, size int64) bool { return id == p.arriving() && size < blankPhone }
