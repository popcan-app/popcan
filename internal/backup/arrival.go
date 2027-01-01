package backup

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/export"
	"github.com/popcan-app/popcan/internal/backup/places"
)

const (
	fileUpload = "upload"
	noteUpload = "upload.json"
	dirIn      = "in"
	dirInPart  = "in.part"

	// ChunkMax is the most one piece of an upload may hold.
	ChunkMax = 64 << 20
	mostLeft = 200
	// syncEach is how much of an upload a power cut may cost at most.
	syncEach = 64 << 20
	oneLook  = 2 * time.Minute
)

var (
	errNoneThere = errors.New("backup: no backup there")
	// ErrOffset answers a piece of an upload that does not begin where the last one ended.
	ErrOffset = errors.New("backup: the upload is at another place")
)

// BackupArrival is how far a server without an owner is with a backup of another one.
type BackupArrival struct {
	State    string         `json:"state" enum:"none,unpacking,looking,locked,opening,found,restoring,ready" doc:"none: nothing was chosen. unpacking: a file is looked at whole. looking: a place is asked. locked: the key is needed. found: choose one. ready: it takes its place at the restart"`
	Progress *int           `json:"progress,omitempty"`
	Error    BackupTrouble  `json:"error,omitempty" doc:"Why the last step went back. other: a file of something else. cut: its end is missing. none: no backup lies there"`
	Step     string         `json:"step,omitempty" enum:"reach,make,open,write,clean" doc:"Where a place failed"`
	From     string         `json:"from,omitempty" enum:"file,place"`
	Upload   *BackupUpload  `json:"upload,omitempty" doc:"A file that is not here whole"`
	Files    []BackupUpload `json:"files" doc:"Files somebody put into the folder backups by hand"`
	Found    []BackupLeft   `json:"found" doc:"Newest first"`
	Partly   bool           `json:"partly,omitempty" doc:"Some backups there are damaged and not in found; the newest may be among them"`
	Chosen   string         `json:"chosen,omitempty"`
	Free     int64          `json:"free,omitempty"`
}

type BackupUpload struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
	Got  int64  `json:"got" doc:"How much is here; the next piece begins there"`
}

// BackupLeft is a backup another server left.
type BackupLeft struct {
	ID     string `json:"id"`
	Made   int64  `json:"made"`
	Size   int64  `json:"size"`
	Server string `json:"server,omitempty" doc:"The folder of the server in the place, when there are several"`
}

type BackupLeftFacts struct {
	BackupLeft
	Owner    string          `json:"owner,omitempty"`
	Address  string          `json:"address,omitempty"`
	Version  string          `json:"version,omitempty"`
	Parts    []string        `json:"parts"`
	Contents []BackupContent `json:"contents"`
	Needed   int64           `json:"needed"`
	Free     int64           `json:"free,omitempty"`
	Phone    *BackupPhone    `json:"phone,omitempty" doc:"The newest backup of the phone beside it"`
}

type BackupPhone struct {
	Made   int64 `json:"made"`
	Size   int64 `json:"size"`
	Needed int64 `json:"needed" doc:"What it needs beside needed"`
	Other  bool  `json:"other,omitempty" doc:"It is of a server with another type of processor. It is made to fit this one, and apps that have no code for it are switched off with their data until they get a file that does"`
}

type leftIn struct {
	BackupLeft
	area     engine.Area
	snapshot string
	// home is the folder of the server in a place, empty for a file.
	home   string
	placed bool
	// from is the place it lies in, nil for a file.
	from  *places.Place
	name  string
	other bool
	// before is a phone the owner replaced with a restore.
	before bool
}

type arrival struct {
	at     BackupArrival
	left   []places.Left
	found  []leftIn
	phones []leftIn
	key    string
	stop   context.CancelFunc
	done   chan struct{}
	number int
	upload sync.Mutex
}

func (p *Popcan) arrivalAt(name ...string) string {
	return p.at(append([]string{dirBackups, dirArrival}, name...)...)
}

// sweepMoves removes what an earlier server made for moving. What came for a server without an owner stays: it may
// have taken hours.
func (p *Popcan) sweepMoves(ctx context.Context) error {
	errs := []error{os.RemoveAll(p.at(dirBackups, dirMove))}
	if _, err := p.q.GetOwner(ctx); err == nil {
		if err := p.adoptPhone(); err != nil {
			return errors.Join(append(errs, err)...)
		}
		if err := p.adoptApps(); err != nil {
			return errors.Join(append(errs, err)...)
		}
		errs = append(errs, os.RemoveAll(p.arrivalAt()))
	}
	return errors.Join(errs...)
}

// Arrival answers how far it is.
func (p *Popcan) Arrival(context.Context) BackupArrival {
	p.mu.Lock()
	x := p.arrival.at
	restoring := p.restoring
	if restoring != nil && x.State == "restoring" {
		x.Progress = restoring.Progress
	}
	p.mu.Unlock()
	if x.State == "" {
		x.State = "none"
		if st, err := os.Stat(p.arrivalAt(dirIn)); err == nil && st.IsDir() {
			x.State, x.From = "locked", "file"
		}
	}
	x.Free = p.s.freeBytes()
	if x.Found == nil {
		x.Found = []BackupLeft{}
	}
	x.Files = []BackupUpload{}
	files, _ := os.ReadDir(p.at(dirBackups))
	for _, f := range files {
		if st, err := f.Info(); err == nil && st.Mode().IsRegular() && export.Valid(f.Name()) {
			x.Files = append(x.Files, BackupUpload{Name: f.Name(), Size: st.Size(), Got: st.Size()})
		}
	}
	if u, ok := p.uploading(); ok {
		x.Upload = &u
	}
	return x
}

func (p *Popcan) uploading() (BackupUpload, bool) {
	var u BackupUpload
	if !readNote(p.arrivalAt(noteUpload), &u) || u.Size <= 0 {
		return u, false
	}
	st, err := os.Stat(p.arrivalAt(fileUpload))
	if err != nil {
		return u, false
	}
	u.Got = st.Size()
	return u, true
}

// StartUpload begins a file, or goes on with the same one.
func (p *Popcan) StartUpload(ctx context.Context, name string, size int64) (BackupArrival, error) {
	if !export.Valid(name) || size < 1024 {
		return BackupArrival{}, export.ErrOther
	}
	if u, ok := p.uploading(); ok && u.Name == name && u.Size == size {
		// A server that ended while it looked at the file left it whole.
		if u.Got == u.Size {
			if err := p.takeFile(p.arrivalAt(fileUpload), true); err != nil && !errors.Is(err, ErrBusy) {
				return BackupArrival{}, err
			}
		}
		return p.Arrival(ctx), nil
	}
	if err := p.StopArrival(ctx, false); err != nil {
		return BackupArrival{}, err
	}
	// The file and what is in it lie here at the same time for a moment.
	if free := p.s.freeBytes(); free > 0 && size > (free-spare)/2 {
		return BackupArrival{}, errNoRoom
	}
	if err := os.MkdirAll(p.arrivalAt(), 0o700); err != nil {
		return BackupArrival{}, err
	}
	f, err := os.OpenFile(p.arrivalAt(fileUpload), os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return BackupArrival{}, err
	}
	if err := errors.Join(f.Close(), writeNote(p.arrivalAt(noteUpload), BackupUpload{Name: name, Size: size}, p.s.sync, p.s.rename)); err != nil {
		return BackupArrival{}, err
	}
	return p.Arrival(ctx), nil
}

// Upload adds a piece. What came before a line broke stays. With the last piece the file is looked at.
func (p *Popcan) Upload(ctx context.Context, from int64, r io.Reader) (BackupUpload, error) {
	if !p.arrival.upload.TryLock() {
		u, _ := p.uploading()
		return u, ErrBusy
	}
	defer p.arrival.upload.Unlock()
	u, ok := p.uploading()
	if !ok {
		return BackupUpload{}, ErrNotFound
	}
	if from != u.Got {
		return u, ErrOffset
	}
	f, err := os.OpenFile(p.arrivalAt(fileUpload), os.O_RDWR|os.O_APPEND, 0o600)
	if err != nil {
		return u, err
	}
	n, err := io.Copy(f, io.LimitReader(r, min(ChunkMax, u.Size-u.Got)))
	u.Got += n
	whole := u.Got == u.Size
	head := make([]byte, 512)
	if from == 0 && u.Got >= int64(len(head)) {
		if _, rerr := f.ReadAt(head, 0); rerr == nil && !export.Looks(head) {
			err = export.ErrOther
		}
	}
	err = errors.Join(err, f.Close())
	if whole || from/syncEach != u.Got/syncEach {
		err = errors.Join(err, p.s.sync(p.arrivalAt(fileUpload)))
	}
	if errors.Is(err, export.ErrOther) {
		return u, errors.Join(err, os.RemoveAll(p.arrivalAt()))
	}
	if err != nil || !whole {
		return u, err
	}
	if now, ok := p.uploading(); !ok || now != u {
		return now, ErrNotFound
	}
	return u, p.takeFile(p.arrivalAt(fileUpload), true)
}

// UseFile takes a file somebody put into the folder by hand. It stays there.
func (p *Popcan) UseFile(ctx context.Context, name string) (BackupArrival, error) {
	if !export.Valid(name) {
		return BackupArrival{}, ErrNotFound
	}
	st, err := os.Lstat(p.at(dirBackups, name))
	if err != nil || !st.Mode().IsRegular() {
		return BackupArrival{}, ErrNotFound
	}
	if err := p.StopArrival(ctx, false); err != nil {
		return BackupArrival{}, err
	}
	if free := p.s.freeBytes(); free > 0 && free < st.Size()+spare {
		return BackupArrival{}, errNoRoom
	}
	if err := os.MkdirAll(p.arrivalAt(), 0o700); err != nil {
		return BackupArrival{}, err
	}
	if err := p.takeFile(p.at(dirBackups, name), false); err != nil {
		return BackupArrival{}, err
	}
	return p.Arrival(ctx), nil
}

// arrive runs a step in the background unless another one goes on. f ends with the next state; an error goes back to
// the given one.
func (p *Popcan) arrive(state, back string, change func(*arrival), f func(ctx context.Context, set func(func(*arrival))) error) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.arrival.stop != nil {
		return ErrBusy
	}
	ctx, stop := context.WithCancel(p.s.life)
	a := &p.arrival
	a.number++
	number, done := a.number, make(chan struct{})
	a.done = done
	a.stop, a.at.State, a.at.Progress, a.at.Error, a.at.Step = stop, state, nil, "", ""
	if change != nil {
		change(a)
	}
	set := func(g func(*arrival)) {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.arrival.number == number {
			g(&p.arrival)
		}
	}
	p.s.bg.Go(func() {
		defer close(done)
		defer stop()
		err := f(ctx, set)
		set(func(a *arrival) {
			a.stop, a.at.Progress = nil, nil
			if err != nil {
				a.at.State, a.at.Error = back, TroubleOf(err)
				if t, ok := errors.AsType[*places.Trouble](err); ok {
					a.at.Step = string(t.Step)
				}
			}
		})
		if err != nil && ctx.Err() == nil {
			p.o.Log.WarnContext(ctx, "a backup of another server did not come in", "step", state, "err", err)
		}
	})
	return nil
}

func (p *Popcan) takeFile(at string, own bool) error {
	return p.arrive("unpacking", "none", func(a *arrival) {
		a.at.From, a.left, a.found, a.phones, a.at.Found, a.at.Partly = "file", nil, nil, nil, nil, false
	}, func(ctx context.Context, set func(func(*arrival))) error {
		err := p.unpackFile(ctx, at, func(done, size int64) {
			pct := int(min(done*100/max(size, 1), 99))
			set(func(a *arrival) { a.at.Progress = &pct })
		})
		if own && ctx.Err() == nil {
			err = errors.Join(err, os.RemoveAll(p.arrivalAt(noteUpload)), os.RemoveAll(p.arrivalAt(fileUpload)))
		}
		if err == nil {
			set(func(a *arrival) { a.at.State = "locked" })
		}
		return err
	})
}

func (p *Popcan) unpackFile(ctx context.Context, at string, said func(done, size int64)) error {
	src, err := os.Open(at)
	if err != nil {
		return err
	}
	defer src.Close()
	st, err := src.Stat()
	if err != nil {
		return err
	}
	part := p.arrivalAt(dirInPart)
	if err := errors.Join(os.RemoveAll(part), os.RemoveAll(p.arrivalAt(dirIn))); err != nil {
		return err
	}
	things, err := export.Unpack(ctx, src, part, func(n int64) { said(n, st.Size()) })
	if err == nil && !slices.Contains(things, ThingPopcan) {
		err = errNoneThere
	}
	if err == nil {
		err = syncTree(part, p.s.sync)
	}
	if err == nil {
		err = errors.Join(p.s.rename(part, p.arrivalAt(dirIn)), p.s.sync(p.arrivalAt()))
	}
	if err != nil {
		return errors.Join(err, os.RemoveAll(part))
	}
	return nil
}

// UsePlace looks for backups of any Popcan in a place and writes nothing there.
func (p *Popcan) UsePlace(ctx context.Context, in BackupPlaceInput) (BackupArrival, error) {
	if err := p.StopArrival(ctx, false); err != nil {
		return BackupArrival{}, err
	}
	pl := placeOf(in)
	pl.ByKey = false
	if _, err := p.signed(&pl, in.SignIn); err != nil {
		return BackupArrival{}, err
	}
	if err := p.book.Usable(pl); err != nil {
		return BackupArrival{}, err
	}
	err := p.arrive("looking", "none", func(a *arrival) { a.at.From = "place" }, func(ctx context.Context, set func(func(*arrival))) error {
		if pl.Kind == places.KindDisk && p.o.OpenDisk != nil && p.book.Gone(ctx, pl) {
			if err := p.o.OpenDisk(ctx, pl.Disk); err != nil {
				return err
			}
		}
		left, err := p.book.Browse(ctx, pl)
		if err != nil {
			return err
		}
		left = slices.DeleteFunc(left, func(l places.Left) bool { return !slices.ContainsFunc(l.Things, isPopcan) })
		if len(left) == 0 {
			return errNoneThere
		}
		set(func(a *arrival) { a.left, a.at.State = left, "locked" })
		return nil
	})
	if err != nil {
		return BackupArrival{}, err
	}
	return p.Arrival(ctx), nil
}

// OpenArrival tries the key on all that was found and lists what it opens.
func (p *Popcan) OpenArrival(ctx context.Context, typed string) (BackupArrival, error) {
	key, err := parseKey(typed)
	if err != nil {
		return BackupArrival{}, err
	}
	if s := p.Arrival(ctx).State; s != "locked" && s != "found" {
		return BackupArrival{}, ErrNotFound
	}
	err = p.arrive("opening", "locked", func(a *arrival) { a.found, a.phones, a.at.Found, a.at.Partly = nil, nil, nil, false }, func(ctx context.Context, set func(func(*arrival))) error {
		if err := p.whenSwept(ctx); err != nil {
			return err
		}
		found, phones, partly, err := p.openAll(ctx, engine.NewSecret(key))
		if err != nil {
			return err
		}
		set(func(a *arrival) {
			a.key, a.found, a.phones, a.at.State, a.at.Partly = key, found, phones, "found", partly
			for _, x := range found {
				a.at.Found = append(a.at.Found, x.BackupLeft)
			}
		})
		return nil
	})
	if err != nil {
		return BackupArrival{}, err
	}
	return p.Arrival(ctx), nil
}

// whenSwept waits for the runs of an earlier server to be gone.
func (p *Popcan) whenSwept(ctx context.Context) error {
	if err := p.s.turn(ctx); err != nil {
		return err
	}
	defer p.kick()
	defer p.end()
	return p.prepare(ctx)
}

// openAll lists the backups of Popcan the key opens, and those of the phone beside them. partly says that others there are
// broken.
func (p *Popcan) openAll(ctx context.Context, key engine.Secret) (found, phones []leftIn, partly bool, err error) {
	p.mu.Lock()
	left := p.arrival.left
	p.mu.Unlock()
	type door struct {
		area  engine.Area
		thing string
		home  string
		from  *places.Place
		name  string
	}
	var doors []door
	for _, l := range left {
		for _, name := range l.Things {
			thing := thingOf(name)
			if thing == "" || isApp(thing) {
				continue
			}
			a, err := p.book.AreaLeft(ctx, l.Place, name, key)
			if err != nil {
				return nil, nil, false, err
			}
			doors = append(doors, door{a, thing, l.Place.Server, &l.Place, name})
		}
	}
	if len(left) == 0 {
		for _, thing := range []string{ThingPopcan, ThingPhone} {
			if at := p.arrivalAt(dirIn, thing); thing == ThingPopcan || isFolder(at) {
				doors = append(doors, door{engine.Area{Name: thing + "-arrival", Reach: engine.Reach{Folder: at}, Key: key}, thing, "", nil, thing})
			}
		}
	}
	locked := false
	var broken error
	for _, x := range doors {
		snaps, err := p.eng.List(ctx, x.area)
		p.engine(err)
		if errors.Is(err, engine.ErrKey) {
			locked = locked || x.thing == ThingPopcan
			continue
		}
		if errors.Is(err, engine.ErrNoArea) && len(left) > 0 {
			continue
		}
		if err != nil && len(snaps) == 0 && x.thing == ThingPhone && ctx.Err() == nil {
			p.o.Log.WarnContext(ctx, "the backups of the phone there cannot be read", "err", err)
			partly = true
			continue
		}
		if errors.Is(err, engine.ErrDamaged) && ctx.Err() == nil {
			p.o.Log.WarnContext(ctx, "a part of the backups there cannot be read", "left", len(snaps), "err", err)
			broken, partly, err = err, true, nil
		}
		if err != nil {
			return nil, nil, false, err
		}
		for _, s := range snaps {
			id, ok := backupOf(s)
			if !ok {
				continue
			}
			b := leftIn{ID: id, Made: s.At.Unix(), Size: s.Size, area: x.area, snapshot: s.ID, home: x.home, placed: len(left) > 0, from: x.from, name: x.name, other: otherArch(s.Tags), before: slices.Contains(s.Tags, tagWhy+triggerRestore)}
			if len(left) > 1 {
				b.Server = x.home
			}
			if x.thing == ThingPhone {
				phones = append(phones, b)
			} else {
				found = append(found, b)
			}
		}
	}
	for _, l := range [][]leftIn{found, phones} {
		slices.SortStableFunc(l, func(a, b leftIn) int { return cmp.Compare(b.Made, a.Made) })
	}
	switch {
	case len(found) > 0:
		return found[:min(len(found), mostLeft)], phones, partly, nil
	case broken != nil:
		return nil, nil, false, broken
	case locked:
		return nil, nil, false, engine.ErrKey
	}
	return nil, nil, false, errNoneThere
}

// phoneBeside is the newest backup of the phone of the same server. What a restore replaced comes only when nothing else
// is there.
func (p *Popcan) phoneBeside(x leftIn) (leftIn, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	i := slices.IndexFunc(p.arrival.phones, func(b leftIn) bool { return b.home == x.home && !b.before })
	if i < 0 {
		i = slices.IndexFunc(p.arrival.phones, func(b leftIn) bool { return b.home == x.home })
	}
	if i < 0 {
		return leftIn{}, false
	}
	return p.arrival.phones[i], true
}

// phoneNeeds here is for the volume it is unpacked into and for the phone itself, and for the copy of one in a place.
func (x leftIn) phoneNeeds() int64 {
	if !x.placed {
		return 2 * x.Size
	}
	return 3 * x.Size
}

// reopen is the way to an area that was found some time ago: one through a door ends when nobody uses it for hours.
func (p *Popcan) reopen(ctx context.Context, x leftIn) (engine.Area, error) {
	if x.from == nil {
		return x.area, nil
	}
	a, err := p.book.AreaLeft(ctx, *x.from, x.name, x.area.Key)
	a.Hint = x.area.Hint
	return a, err
}

func (p *Popcan) leftBackup(id string) (leftIn, string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	i := slices.IndexFunc(p.arrival.found, func(x leftIn) bool { return x.ID == id })
	if i < 0 {
		return leftIn{}, "", ErrNotFound
	}
	return p.arrival.found[i], p.arrival.key, nil
}

// ShowArrival says what is in one of them, before anything is written.
func (p *Popcan) ShowArrival(ctx context.Context, id string) (BackupLeftFacts, error) {
	x, _, err := p.leftBackup(id)
	if err != nil {
		return BackupLeftFacts{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, oneLook)
	defer cancel()
	m, err := p.manifestOf(ctx, x)
	if err != nil {
		return BackupLeftFacts{}, err
	}
	out := BackupLeftFacts{
		BackupLeft: x.BackupLeft, Owner: m.Owner, Address: m.Address, Version: m.Version,
		Parts: append([]string{}, m.Parts...), Contents: append([]BackupContent{}, m.Contents...), Needed: x.Size + spare, Free: p.s.freeBytes(),
	}
	if m.Created > 0 {
		out.Made = m.Created / 1000
	}
	if ph, ok := p.phoneBeside(x); ok {
		out.Phone = &BackupPhone{Made: ph.Made, Size: ph.Size, Needed: ph.phoneNeeds(), Other: ph.other}
	}
	return out, nil
}

func (p *Popcan) manifestOf(ctx context.Context, x leftIn) (Manifest, error) {
	var b []byte
	at, err := p.reopen(ctx, x)
	if err == nil {
		b, err = p.eng.Read(ctx, at, x.snapshot, nameManifest, maxManifest)
	}
	if err != nil {
		return Manifest{}, err
	}
	m, err := readManifest(b)
	if err == nil && m.ID != x.ID {
		err = ErrArchive
	}
	return m.clean(), err
}

// TakeArrival brings one here and lets it wait for the restart. The key that opened it becomes the one of this server,
// and the places it knows are only suggested.
func (p *Popcan) TakeArrival(ctx context.Context, id string, phone bool) (BackupArrival, error) {
	x, key, err := p.leftBackup(id)
	if err != nil {
		return BackupArrival{}, err
	}
	if p.Arrival(ctx).State != "found" {
		return BackupArrival{}, ErrBusy
	}
	need := x.Size + spare
	var ph *leftIn
	if phone {
		got, ok := p.phoneBeside(x)
		if !ok {
			return BackupArrival{}, ErrNotFound
		}
		ph, need = &got, need+got.phoneNeeds()
	}
	if free := p.s.freeBytes(); free > 0 && free < need {
		return BackupArrival{}, errNoRoom
	}
	if err := p.s.turn(ctx); err != nil {
		return BackupArrival{}, err
	}
	err = p.arrive("restoring", "found", func(a *arrival) { a.at.Chosen = id }, func(ctx context.Context, set func(func(*arrival))) error {
		defer p.kick()
		defer p.end()
		p.doing(ctx, BackupWork{Kind: "restore", Backup: id})
		p.mu.Lock()
		p.restoring = &OwnRestoring{ID: id, Step: "read"}
		p.mu.Unlock()
		defer func() {
			p.mu.Lock()
			p.restoring = nil
			p.mu.Unlock()
		}()
		if err := p.bringIn(ctx, x, ph, key); err != nil {
			return errors.Join(err, os.RemoveAll(p.at(dirPart)), p.keys.giveBack())
		}
		p.noteLast(ownLast{ID: id, NeedsRestart: true, Finished: p.s.now().Unix()})
		set(func(a *arrival) { a.at.State = "ready" })
		return nil
	})
	if err != nil {
		p.end()
		return BackupArrival{}, err
	}
	return p.Arrival(ctx), nil
}

func (p *Popcan) bringIn(ctx context.Context, x leftIn, ph *leftIn, key string) error {
	if err := p.prepare(ctx); err != nil {
		return err
	}
	if _, err := p.manifestOf(ctx, x); err != nil {
		return err
	}
	if err := p.fetchLeftPhone(ctx, ph); err != nil {
		return err
	}
	if err := p.noteLeftApps(!x.placed); err != nil {
		return err
	}
	return p.unpack(ctx, x.ID, func(dir string, said func(engine.Progress)) error {
		at, err := p.reopen(ctx, x)
		if err != nil {
			return err
		}
		return p.eng.Restore(ctx, at, x.snapshot, "", engine.Target{Folder: dir}, said)
	}, func(dir string) error {
		if err := p.unowned(ctx); err != nil {
			return err
		}
		areas, err := p.areas(ctx)
		if err != nil {
			return err
		}
		here, err := os.ReadDir(AreasDir(p.s.data))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err := p.keys.take(key, len(areas)+len(here) > 0); err != nil {
			return err
		}
		p.step("key taken")
		raw, err := os.ReadFile(filepath.Join(dir, namePlaces))
		if err == nil {
			err = p.book.Suggest(raw)
		}
		if x.from != nil && (x.from.Kind.Cloud() || x.from.Kind == places.KindWebDAV) {
			if err := p.book.Regrant(*x.from); err != nil && !errors.Is(err, places.ErrNotFound) {
				p.o.Log.WarnContext(ctx, "a suggested place keeps its earlier sign-in", "err", err)
			}
		}
		if x.from != nil {
			if err := p.book.SuggestAlso(raw, *x.from); err != nil {
				p.o.Log.WarnContext(ctx, "the place the backup came from is not suggested", "err", err)
			}
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			p.o.Log.WarnContext(ctx, "the places of the other server are not known", "err", err)
		}
		p.step("places suggested")
		return p.unowned(ctx)
	})
}

// unowned refuses to go on once there is an owner, who may have come while this waited for its turn.
func (p *Popcan) unowned(ctx context.Context) error {
	if _, err := p.q.GetOwner(ctx); !errors.Is(err, sql.ErrNoRows) {
		return errors.Join(ErrNotFound, err)
	}
	return nil
}

// ArrivalReady says whether a backup of another server waits for the restart.
func (p *Popcan) ArrivalReady() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.arrival.at.State == "ready"
}

// StopArrival ends what goes on, also one that waits for the restart, and forgets all that came. With keep the file
// stays, which may have taken hours to come.
func (p *Popcan) StopArrival(ctx context.Context, keep bool) error {
	p.mu.Lock()
	a := &p.arrival
	came, done := a.at.Chosen != "", a.done
	if a.stop != nil {
		a.stop()
	}
	a.number++
	a.at, a.left, a.found, a.phones, a.key, a.stop, a.done = BackupArrival{}, nil, nil, nil, "", nil, nil
	p.mu.Unlock()
	if done != nil {
		select {
		case <-done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	errs := []error{p.book.Dismiss(), p.dropLeftPhone()}
	if !keep {
		errs = append(errs, os.RemoveAll(p.arrivalAt()))
	}
	if came || p.pendingID() != "" {
		p.mu.Lock()
		p.last = nil
		p.mu.Unlock()
		errs = append(errs, p.clearStaging(), os.RemoveAll(p.at(ownLastFile)), p.keys.giveBack())
	}
	return errors.Join(errs...)
}
