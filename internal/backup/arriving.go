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
	"github.com/popcan-app/popcan/internal/ids"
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
}

func otherArch(tags []string) bool {
	return slices.ContainsFunc(tags, func(t string) bool {
		arch, ok := strings.CutPrefix(t, tagArch)
		return ok && arch != runtime.GOARCH
	})
}

// thingOf is what an area is of, by its name.
func thingOf(name string) string {
	for _, thing := range things {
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
		if err := p.copyOne(ctx, x.area, to, x.snapshot); err != nil {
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

// arrived ends that with the first restore of the phone that ends, whatever it brought. One the server cut off is no end.
func (p *Popcan) arrived() {
	if err := os.RemoveAll(p.at(dirBackups, noteArriving)); err != nil {
		p.o.Log.Warn("the phone of the other server may be brought back twice", "err", err)
	}
}

// bringArriving restores the phone that came with a move, once its Android is here.
func (p *Popcan) bringArriving(ctx context.Context) {
	id, x := p.arriving(), p.phone()
	if id == "" || x == nil || p.resting(restArriving) || p.s.Running() {
		return
	}
	if _, err := p.GetPhone(ctx, id); err != nil {
		if p.lookedForPhones(ctx) {
			p.arrived()
		}
		return
	}
	err := x.Make(ctx)
	if err == nil {
		_, err = p.RestorePhone(ctx, id, "")
	}
	if errors.Is(err, ErrBusy) || ctx.Err() != nil {
		return
	}
	if p.rested(restArriving, err); err != nil {
		p.o.Log.InfoContext(ctx, "the phone of the other server is not brought back yet", "backup", id, "err", err)
	}
}

func (p *Popcan) lookedForPhones(ctx context.Context) bool {
	rows, err := p.q.BackupAreasAll(ctx, ThingPhone)
	return err == nil && p.known() && !slices.ContainsFunc(rows, func(a db.BackupArea) bool { return !p.marked(p.looked, a.ID) })
}

// blank says that there is nothing on the phone yet that the one of the other server would replace.
func (p *Popcan) blank(id string, size int64) bool { return id == p.arriving() && size < blankPhone }
