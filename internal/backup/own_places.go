package backup

import (
	"cmp"
	"context"
	"errors"
	"os"
	"slices"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/places"
	"github.com/popcan-app/popcan/internal/store/db"
)

func (p *Popcan) Places(ctx context.Context) (BackupPlaces, error) {
	plan, err := p.Plan(ctx)
	if err != nil {
		return BackupPlaces{}, err
	}
	areas, err := p.counted(ctx)
	if err != nil {
		return BackupPlaces{}, err
	}
	out := BackupPlaces{Items: []BackupPlace{}, Suggested: []BackupPlace{}}
	for _, pl := range p.book.Suggested() {
		x := p.showPlace(ctx, pl, plan, nil)
		p.mu.Lock()
		at := p.accepting[pl.ID]
		p.mu.Unlock()
		x.Looks, x.Error = at.looks, at.why
		out.Suggested = append(out.Suggested, x)
	}
	if p.o.Phone != nil && p.o.Phone(ctx) && p.hasPhone(ctx) {
		out.Phone = &BackupPhoneToo{}
		if last, err := p.q.BackupItemsDone(ctx, db.BackupItemsDoneParams{Thing: ThingPhone, Limit: 1}); err == nil && len(last) == 1 {
			out.Phone.Bytes = last[0].Size
		}
	}
	_, lerr := p.book.Export()
	out.Broken = errors.Is(lerr, places.ErrFile)
	coming, err := p.coming(ctx)
	if err != nil {
		return BackupPlaces{}, err
	}
	for _, pl := range p.book.List() {
		x := p.showPlace(ctx, pl, plan, areas)
		x.Waiting += coming[pl.ID]
		out.Items = append(out.Items, x)
	}
	return out, nil
}

// coming counts for each place the backups that go to it once it has an area for them.
func (p *Popcan) coming(ctx context.Context) (map[string]int, error) {
	things, err := p.things(ctx)
	out := map[string]int{}
	for _, thing := range things {
		_, to, err := p.promised(ctx, thing)
		if err != nil {
			return nil, err
		}
		for _, place := range to {
			out[place]++
		}
	}
	return out, err
}

func (p *Popcan) showPlace(ctx context.Context, pl places.Place, plan BackupPlan, areas []db.BackupAreasRow) BackupPlace {
	x := BackupPlace{
		ID: pl.ID, Kind: string(pl.Kind), Name: pl.Name, Disk: pl.Disk, Folder: pl.Folder, Host: pl.Host, Port: pl.Port, User: pl.User, HostKey: pl.HostKey, Print: pl.Fingerprint(),
		ByKey: pl.ByKey, Address: pl.Address, Region: pl.Region, Bucket: pl.Bucket, AccessKey: pl.AccessKey,
		Account: pl.AccountName, Client: pl.Client, Machine: pl.Machine,
		Used: slices.Contains(plan.Places, pl.ID), SameDisk: p.book.OnThisDisk(ctx, pl),
	}
	x.PublicKey, _ = pl.PublicKey()
	if used, total := p.book.Room(pl); total > 0 {
		x.Room = &BackupRoom{Used: used, Total: total}
	}
	x.Work = p.laneWork(pl.ID)
	for _, a := range areas {
		if a.Place != pl.ID || a.Old == areaLeft {
			continue
		}
		x.Count, x.Lost, x.Bytes = x.Count+int(a.Good), x.Lost+int(a.Damaged), x.Bytes+a.Bytes
		if a.Old != 0 {
			continue
		}
		x.KeepsAll, x.Waiting = x.KeepsAll || a.KeepsAll != 0, x.Waiting+int(a.Waiting)
		if x.Error == "" || a.Thing == ThingPopcan && a.Error != "" {
			x.Error, x.Since = BackupTrouble(a.Error), a.Since/1000
		}
		if a.Thing != ThingPopcan {
			continue
		}
		x.LastOK = a.LastOk / 1000
		x.Checked, x.Part, x.Parts, x.Whole = a.CheckedAt/1000, int(a.Part), int(a.PartsOf), a.WholeAt/1000
		if a.TriedAt != 0 {
			x.Trial = &BackupTrial{At: a.TriedAt / 1000, Backup: a.TriedID, Error: BackupTrouble(a.TriedError)}
		}
	}
	return x
}

func (p *Popcan) placeNow(ctx context.Context, id string) (*BackupPlace, error) {
	all, err := p.Places(ctx)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(all.Items, func(x BackupPlace) bool { return x.ID == id })
	if i < 0 {
		return nil, ErrNotFound
	}
	return &all.Items[i], nil
}

func (p *Popcan) LookPlace(ctx context.Context, host string, port int) (BackupHost, error) {
	line, err := p.book.PublicKey()
	if err != nil {
		return BackupHost{}, err
	}
	k, err := p.book.Look(ctx, host, port)
	if errors.Is(err, places.ErrInvalid) {
		return BackupHost{}, err
	}
	if err != nil {
		return BackupHost{PublicKey: line, Error: TroubleOf(err)}, nil
	}
	return BackupHost{HostKey: k.Line, Print: k.Fingerprint, PublicKey: line}, nil
}

// tried is what a test of a place found: the area new backups go to.
type tried struct {
	places.Tried
	name string
}

// ask tests a place with the area the backups use there, or with a new one.
func (p *Popcan) ask(ctx context.Context, pl places.Place) (tried, error) {
	keys, err := p.keys.read()
	if err != nil {
		return tried{}, err
	}
	all, err := p.areas(ctx)
	if err != nil {
		return tried{}, err
	}
	name, text, own := p.freeName(all, ThingPopcan, pl.ID, false), keys.Key, false
	if i := slices.IndexFunc(all, func(a db.BackupArea) bool { return a.Thing == ThingPopcan && a.Place == pl.ID && a.Old == 0 }); i >= 0 {
		name, own = all[i].Name, true
		if t, ok := keys.text(opensWith(&all[i])); ok {
			text = t
		}
	}
	like, err := p.like(ctx, all, ThingPopcan, pl.ID)
	if err != nil {
		like = nil
	}
	dropped := own && p.unguard(ctx, pl, name)
	for {
		got, err := p.book.Try(ctx, p.eng, pl, places.Trial{Thing: name, Key: engine.NewSecret(text), Like: like})
		p.engine(err)
		if (errors.Is(err, engine.ErrKey) || errors.Is(err, engine.ErrBegun)) && name == ThingPopcan && !own {
			name = p.freeName(all, ThingPopcan, pl.ID, true)
			continue
		}
		if row, ok, ferr := p.areaOf(ctx, ThingPopcan, pl.ID); err != nil && dropped && ferr == nil && ok {
			_ = p.guard(ctx, &row)
		}
		return tried{got, name}, err
	}
}

// unguard forgets the copies of the key files where the area has to be made anew: a server that stops right after that
// would put them into the new one, which they do not open.
func (p *Popcan) unguard(ctx context.Context, pl places.Place, name string) bool {
	a, err := p.book.Area(ctx, pl, name, engine.NewSecret("x"), "")
	if err != nil || a.Reach.Folder == "" {
		return false
	}
	files, err := os.ReadDir(a.Reach.Folder)
	return err == nil && len(files) == 0 && p.book.DropKeys(a.Name) == nil
}

func answerOf(err error) (BackupPlaceTest, error) {
	var t *places.Trouble
	if !errors.As(err, &t) {
		return BackupPlaceTest{}, err
	}
	return BackupPlaceTest{Step: string(t.Step), Error: TroubleOf(t.Err)}, nil
}

func placeOf(in BackupPlaceInput) places.Place {
	return places.Place{
		Kind: places.Kind(in.Kind), Name: in.Name, Disk: in.Disk, Folder: in.Folder, Host: in.Host, Port: in.Port, User: in.User, HostKey: in.HostKey, ByKey: in.ByKey,
		Address: in.Address, Region: in.Region, Bucket: in.Bucket, AccessKey: in.AccessKey, Machine: in.Machine,
		Password: engine.NewSecret(in.Password), Secret: engine.NewSecret(in.Secret),
	}
}

func (p *Popcan) SavePlace(ctx context.Context, id string, in BackupPlaceInput) (BackupPlaceTest, error) {
	if id == places.Here {
		return BackupPlaceTest{}, ErrInvalid
	}
	ctx, end, err := p.turnOf(ctx, cmp.Or(id, newPlace), rankFirm)
	if err != nil {
		return BackupPlaceTest{}, err
	}
	defer p.again()
	defer end()
	typed := placeOf(in)
	typed.ID = id
	used, err := p.signed(&typed, in.SignIn)
	if err != nil {
		return BackupPlaceTest{}, err
	}
	var got tried
	pl, err := p.book.Save(ctx, typed, func(ctx context.Context, pl places.Place) error {
		var err error
		got, err = p.ask(ctx, pl)
		return err
	})
	if err != nil {
		return answerOf(err)
	}
	used()
	p.step("place kept")
	if in.Phone && id == "" {
		if err := p.usePlace(ctx, ThingPhone, pl.ID); err != nil {
			return BackupPlaceTest{}, err
		}
	}
	return p.took(ctx, pl, got, id == "")
}

// took notes that a place passed its test, lets the newest backup go there, and puts a new one into the plan.
func (p *Popcan) took(ctx context.Context, pl places.Place, got tried, add bool) (BackupPlaceTest, error) {
	row, ok, err := p.areaOf(ctx, ThingPopcan, pl.ID)
	if err != nil {
		return BackupPlaceTest{}, err
	}
	switch {
	case !ok:
		if row, err = p.enter(ctx, ThingPopcan, pl, got.name, got.Hint, got.KeepsAll); err != nil {
			return BackupPlaceTest{}, err
		}
	default:
		if got.Made {
			if err := p.tx(ctx, func(q *db.Queries) error {
				if err := q.BackupSpotsClear(ctx, row.ID); err != nil {
					return err
				}
				_, err := q.BackupItemsLost(ctx, ThingPopcan)
				return err
			}); err != nil {
				return BackupPlaceTest{}, err
			}
			if row.Error == string(TroubleDamaged) {
				row.Error = ""
			}
		}
		row.Hint, row.KeepsAll, row.LastOk = got.Hint, 0, p.s.now().UnixMilli()
		if got.KeepsAll {
			row.KeepsAll = 1
		}
		if row.Error != string(TroubleDamaged) {
			row.Error, row.Since = "", 0
		}
		if err := p.put(ctx, &row); err != nil {
			return BackupPlaceTest{}, err
		}
		if err := p.guard(ctx, &row); err != nil {
			return BackupPlaceTest{}, err
		}
	}
	p.mark(p.looked, row.ID, false)
	if add {
		if err := p.usePlace(ctx, ThingPopcan, pl.ID); err != nil {
			return BackupPlaceTest{}, err
		}
	}
	if plan, err := p.Plan(ctx); err == nil && slices.Contains(plan.Places, pl.ID) {
		if err := p.bringNewest(ctx, ThingPopcan, pl.ID); err != nil {
			return BackupPlaceTest{}, err
		}
	}
	x, err := p.placeNow(ctx, pl.ID)
	return BackupPlaceTest{Place: x}, err
}

func (p *Popcan) usePlace(ctx context.Context, thing, id string) error {
	p.plans.Lock()
	defer p.plans.Unlock()
	plan, err := p.planOf(ctx, thing)
	if err != nil || slices.Contains(plan.Places, id) {
		return err
	}
	plan.Places = append(plan.Places, id)
	return p.putPlan(ctx, thing, plan)
}

// PhoneOnlyHere says that every whole backup of the phone lies on this server alone although there is another place.
func (p *Popcan) PhoneOnlyHere(ctx context.Context) (bool, error) {
	if len(p.book.List()) < 2 {
		return false, nil
	}
	rows, err := p.q.BackupItemsDone(ctx, db.BackupItemsDoneParams{Thing: ThingPhone, Limit: maxRows})
	if err != nil || len(rows) == 0 {
		return false, err
	}
	ids := make([]string, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	spots, err := p.q.BackupSpotsOf(ctx, ids)
	return err == nil && !slices.ContainsFunc(spots, func(s db.BackupSpotsOfRow) bool { return s.State == spotDone && s.Place != places.Here }), err
}

func (p *Popcan) TestPlace(ctx context.Context, id string) (BackupPlaceTest, error) {
	pl, err := p.book.Get(id)
	if err != nil {
		return BackupPlaceTest{}, err
	}
	ctx, end, err := p.turnOf(ctx, id, rankFirm)
	if err != nil {
		return BackupPlaceTest{}, err
	}
	defer p.again()
	defer end()
	got, err := p.ask(ctx, pl)
	if err != nil {
		return answerOf(err)
	}
	return p.took(ctx, pl, got, false)
}

func (p *Popcan) RemovePlace(ctx context.Context, id string) error {
	if id == places.Here {
		return ErrInvalid
	}
	ctx, end, err := p.lane(ctx, id, rankFirm)
	if err != nil {
		return err
	}
	defer p.kick()
	defer end()
	p.plans.Lock()
	defer p.plans.Unlock()
	plan, err := p.Plan(ctx)
	if err != nil {
		return err
	}
	was, err := p.book.Get(id)
	if err != nil {
		return err
	}
	if err := p.book.Remove(id); err != nil {
		return err
	}
	p.step("place removed")
	shared := slices.ContainsFunc(p.book.List(), func(x places.Place) bool { return x.Kind == was.Kind && x.Account == was.Account })
	p.s.spawn(func() {
		if shared {
			return
		}
		// The place is forgotten here whatever the cloud says.
		ctx, stop := context.WithTimeout(p.s.life, oneAnswer)
		defer stop()
		if err := p.book.Leave(ctx, was); err != nil {
			p.o.Log.Warn("the sign-in of a place that was removed is still there at its cloud", "place", id, "err", err)
		}
	})
	phone, err := p.planOf(ctx, ThingPhone)
	if err != nil {
		return err
	}
	errs := []error{p.putPlan(ctx, ThingPopcan, p.without(plan, id)), p.putPlan(ctx, ThingPhone, p.without(phone, id))}
	return errors.Join(append(errs, p.appsWithout(ctx, id), p.forgetPlaces(ctx))...)
}

func (p *Popcan) without(plan BackupPlan, id string) BackupPlan {
	plan.Places = slices.DeleteFunc(plan.Places, func(x string) bool { return x == id })
	if len(plan.Places) == 0 {
		plan.Places = []string{places.Here}
	}
	return plan
}

// forgetPlaces drops the areas of places that are in the list no more. What lies there stays.
func (p *Popcan) forgetPlaces(ctx context.Context) error {
	if _, err := p.book.Export(); errors.Is(err, places.ErrFile) {
		return nil
	}
	all, err := p.areas(ctx)
	if err != nil {
		return err
	}
	for _, a := range all {
		if _, err := p.book.Get(a.Place); !errors.Is(err, places.ErrNotFound) {
			continue
		}
		if err := p.drop(ctx, &a); err != nil {
			return err
		}
	}
	if err := p.settle(ctx); !errors.Is(err, ErrKeyFile) {
		return err
	}
	return nil
}
