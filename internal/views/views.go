// Package views keeps the widgets, pages and Wallet items that skills draw from their databases: it renders them again when the
// data or the code changed, or the clock and the weather for a view that asks for them, and stores what came out, which is
// all that the panel reads.
package views

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/popcan-app/popcan/internal/agentdata"
	"github.com/popcan-app/popcan/internal/capacity"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
	"github.com/popcan-app/popcan/internal/wallet"
	"github.com/popcan-app/popcan/internal/widgetdef"
	"github.com/popcan-app/popcan/internal/widgets"
)

var (
	ErrInvalid  = errors.New("views: invalid")
	ErrNotFound = errors.New("views: not found")

	errTaken  = fmt.Errorf("%w item", ErrInvalid)
	errParked = errors.New("views: waits for the slow lane")
)

const (
	// format is part of the code version: raise it when the server itself stores something else from the same answer.
	format = "1"

	settle  = 300 * time.Millisecond
	maxWait = 3 * time.Second
	again   = 30 * time.Second
	maxWhy  = 400

	waiting = "waiting for your approval of the new version"
	broken  = "the skill's code cannot be read"
)

// Skills is what views need of the skills.
type Skills interface {
	Get(ctx context.Context, slug string) (skills.Skill, error)
	List(ctx context.Context) ([]skills.Skill, error)
	Render(ctx context.Context, slug, name string, params map[string]string, state widgetdef.States) (json.RawMessage, error)
}

type Deps struct {
	Q *db.Queries
	// Tx runs statements as one; without it they run one by one.
	Tx      widgets.Tx
	Skills  Skills
	Data    *agentdata.Store
	Widgets *widgets.Service
	Wallet  *wallet.Service
	Now     func() time.Time
	Log     *slog.Logger
	// Hide masks the values of the Stash in the reason a view failed for.
	Hide func([]byte) []byte
	// Assets tells whether a stored picture exists.
	Assets func(ctx context.Context, id string) bool
	// Zone is the time zone the clock of a view runs in.
	Zone func(ctx context.Context) *time.Location
	// Weather names the weather as it is now, empty while there is none.
	Weather func(ctx context.Context) string
	// Changed is called when a page was drawn again, failed or went.
	Changed func()
	// Lanes is how many skills are drawn at once (capacity.Service.Views); nil draws atOnce.
	Lanes *capacity.Sem
	// Sources names the state of what the sources of a widget module answered (sources.Service.Version).
	Sources func(ctx context.Context, slug string) (string, error)
}

type Service struct {
	Deps

	mu sync.Mutex
	// dirty holds the skills to look at: true when data or code moved, false when only the clock or the weather did.
	dirty map[string]bool
	all   bool
	first time.Time
	bell  chan struct{}
	// work is held while what is to be drawn is being found.
	work sync.Mutex
	jobs sync.WaitGroup
	busy map[string]bool
	fast *capacity.Sem
	slow *capacity.Sem
	// parked holds the skills whose slow views wait for the slow lane, as dirty does.
	parked map[string]bool

	// wanted are the params pages were asked for and are not drawn with yet.
	wanted map[pageKey]map[string]time.Time
	// asks are when sets of params a page was never drawn with were asked for, in the last hour.
	asks map[pageKey][]time.Time

	use     use
	tickCap int
	config  sync.Mutex
}

const (
	atOnce     = 4
	slowAtOnce = 1
)

func New(d Deps) *Service {
	if d.Log == nil {
		d.Log = slog.New(slog.DiscardHandler)
	}
	if d.Changed == nil {
		d.Changed = func() {}
	}
	if d.Tx == nil {
		d.Tx = func(_ context.Context, fn func(*db.Queries) error) error { return fn(d.Q) }
	}
	if d.Lanes == nil {
		d.Lanes = capacity.NewSem(func() int { return atOnce })
	}
	return &Service{
		Deps: d, dirty: map[string]bool{}, bell: make(chan struct{}, 1), busy: map[string]bool{}, parked: map[string]bool{}, tickCap: perTick,
		fast: d.Lanes, slow: capacity.NewSem(func() int { return slowAtOnce }), use: newUse(),
	}
}

// Touch says that the data or the code of a skill may have changed. It never waits.
func (s *Service) Touch(slug string) { s.mark(slug, false) }

// TouchAll looks at every skill, as after a start.
func (s *Service) TouchAll() { s.mark("", true) }

// DataChanged is for agentdata.Store.OnChange.
func (s *Service) DataChanged(o agentdata.Owner) {
	if o.Kind == "skill" {
		s.Touch(o.ID)
	}
}

func (s *Service) mark(slug string, all bool) {
	s.put(slug, all, true)
	s.ring()
}

func (s *Service) put(slug string, all, moved bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.all && len(s.dirty) == 0 {
		s.first = time.Now()
	}
	if all {
		s.all = true
	} else {
		s.dirty[slug] = s.dirty[slug] || moved
	}
}

func (s *Service) putBack(dirty map[string]bool, all bool) {
	for slug, moved := range dirty {
		s.put(slug, false, moved)
	}
	if all {
		s.put("", true, true)
	}
}

func (s *Service) take() (map[string]bool, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, all := s.dirty, s.all
	s.dirty, s.all = map[string]bool{}, false
	return d, all
}

func (s *Service) claim(slug string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busy[slug] {
		return false
	}
	s.busy[slug] = true
	return true
}

func (s *Service) release(slug string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.busy, slug)
	if _, again := s.dirty[slug]; again || s.all {
		s.ring()
	}
}

// Run draws what was touched once its writes have paused for a moment, several skills at a time, and every minute what
// the clock or the weather made old.
func (s *Service) Run(ctx context.Context) {
	defer s.jobs.Wait()
	minute := time.NewTimer(untilMinute(time.Now()))
	defer minute.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-minute.C:
			s.Tick(ctx)
			minute.Reset(untilMinute(time.Now()))
			continue
		case <-s.bell:
		}
		if !s.quiet(ctx) {
			return
		}
		s.pass(ctx, false)
	}
}

func untilMinute(now time.Time) time.Duration {
	return now.Truncate(time.Minute).Add(time.Minute + time.Second).Sub(now)
}

func (s *Service) ring() {
	select {
	case s.bell <- struct{}{}:
	default:
	}
}

func (s *Service) quiet(ctx context.Context) bool {
	s.mu.Lock()
	until := s.first.Add(maxWait)
	s.mu.Unlock()
	t := time.NewTimer(settle)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return false
		case <-t.C:
			return true
		case <-s.bell:
			if time.Now().Before(until) {
				t.Reset(settle)
			}
		}
	}
}

// Flush draws everything touched by now and waits for it. It answers whether some of it has to wait, because scripts or
// the store are gone.
func (s *Service) Flush(ctx context.Context) (away bool) { return s.pass(ctx, true) }

func (s *Service) pass(ctx context.Context, wait bool) (away bool) {
	s.work.Lock()
	defer s.work.Unlock()
	if wait {
		s.jobs.Wait()
	}
	dirty, all := s.take()
	if len(dirty) == 0 && !all {
		return false
	}
	var gone atomic.Bool
	later := func(slug string, moved bool) {
		gone.Store(true)
		s.put(slug, slug == "", moved)
		if !wait {
			time.AfterFunc(again, s.ring)
		}
	}
	list, err := s.Skills.List(ctx)
	var rows []string
	if err == nil {
		rows, err = s.Q.ListViewSkills(ctx)
	}
	if err != nil {
		if ctx.Err() != nil {
			return true
		}
		s.Log.Warn("views could not be looked at", "err", err)
		s.putBack(dirty, all)
		if !wait {
			time.AfterFunc(again, s.ring)
		}
		return true
	}
	had := map[string]bool{}
	for _, r := range rows {
		had[r] = true
	}
	var mine sync.WaitGroup
	start := func(slug string, moved bool, f func() error) {
		if !s.claim(slug) {
			s.put(slug, false, moved)
			return
		}
		s.jobs.Add(1)
		mine.Add(1)
		go func() {
			defer s.jobs.Done()
			defer mine.Done()
			defer s.release(slug)
			err := f()
			if err == nil || ctx.Err() != nil {
				return
			}
			if !errors.Is(err, scripthost.ErrUnavailable) {
				s.Log.Warn("views of a skill could not be stored", "skill", slug, "err", err)
			}
			later(slug, moved)
		}()
	}
	for _, sk := range list {
		drawn := had[sk.Slug]
		delete(had, sk.Slug)
		moved, touched := dirty[sk.Slug]
		moved = moved || all || slices.ContainsFunc(sk.Functions, func(f skills.Function) bool { return f.View != nil && readsAny(f.Needs, dirty) })
		if !moved && !touched || !drawn && len(sk.Functions) > 0 && !slices.ContainsFunc(sk.Functions, func(f skills.Function) bool { return f.View != nil }) {
			continue
		}
		start(sk.Slug, moved, func() error { return s.drawOne(ctx, sk, moved, wait) })
	}
	for slug := range had {
		if all || dirty[slug] {
			start(slug, true, func() error {
				s.use.forget(slug)
				old, err := s.Q.ListSkillViews(ctx, slug)
				if err != nil {
					return err
				}
				return s.drop(ctx, old)
			})
		}
	}
	if wait {
		mine.Wait()
	}
	return gone.Load()
}

func (s *Service) drawOne(ctx context.Context, sk skills.Skill, moved, wait bool) error {
	turn := &turn{s: s, ctx: ctx, slug: sk.Slug, moved: moved, wait: wait}
	if !turn.enter(s.fast) {
		return ctx.Err()
	}
	defer turn.leave()
	old, err := s.Q.ListSkillViews(ctx, sk.Slug)
	if err != nil {
		return err
	}
	return s.drawSkill(ctx, sk, old, moved, turn)
}

// turn is the place a skill takes among those that are drawn at once.
type turn struct {
	s     *Service
	ctx   context.Context
	slug  string
	moved bool
	wait  bool
	in    *capacity.Sem
}

func (t *turn) enter(lane *capacity.Sem) bool {
	if t.in == lane {
		return true
	}
	t.leave()
	if lane.Acquire(t.ctx) != nil {
		return false
	}
	t.in = lane
	return true
}

// enterSlow takes the slow lane. While another skill has it, this one is parked until the lane is free, so that its other
// views are not held up.
func (t *turn) enterSlow() bool {
	if t.wait {
		return t.enter(t.s.slow)
	}
	if t.in == t.s.slow {
		return true
	}
	t.s.park(t.slug, t.moved)
	if !t.s.slow.TryAcquire() {
		return false
	}
	t.s.unpark(t.slug)
	t.leave()
	t.in = t.s.slow
	return true
}

func (t *turn) leave() {
	if t.in == nil {
		return
	}
	t.in.Release()
	if t.in == t.s.slow {
		t.s.slowFree()
	}
	t.in = nil
}

func (s *Service) park(slug string, moved bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.parked[slug] = s.parked[slug] || moved
}

func (s *Service) unpark(slug string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.parked, slug)
}

func (s *Service) slowFree() {
	s.mu.Lock()
	parked := s.parked
	s.parked = map[string]bool{}
	s.mu.Unlock()
	for slug, moved := range parked {
		s.put(slug, false, moved)
	}
	if len(parked) > 0 {
		s.ring()
	}
}

// touched says whether a skill is to be looked at again already.
func (s *Service) touched(slug string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.dirty[slug]
	return ok || s.all
}

func readsAny(needs []string, dirty map[string]bool) bool {
	return slices.ContainsFunc(needs, func(n string) bool {
		slug, ok := strings.CutPrefix(n, skills.DBReadNeed)
		return ok && dirty[slug]
	})
}

func owner(slug string) string { return "skill:" + slug }

// drop removes views and what they drew.
func (s *Service) drop(ctx context.Context, rows []db.RenderedView) error {
	for _, r := range rows {
		switch {
		case r.Kind == scripthost.ViewWidget && r.Item != "" && s.Widgets != nil:
			if err := s.Widgets.Unpublish(ctx, owner(r.Skill), r.Item); err != nil {
				return err
			}
		case r.Kind == scripthost.ViewWallet && r.Tree != "" && s.Wallet != nil:
			if _, err := s.Wallet.Publish(ctx, owner(r.Skill), nil, drawnKeys(r.Tree), by(r.Skill)); err != nil {
				return err
			}
		}
		if err := s.Q.DeleteRenderedView(ctx, db.DeleteRenderedViewParams{Skill: r.Skill, Name: r.Name}); err != nil {
			return err
		}
		if r.Kind == scripthost.ViewPage {
			s.Changed()
		}
	}
	return nil
}

func by(slug string) wallet.WalletActor { return wallet.WalletActor{Kind: "skill", Name: slug} }

// view is one view of a skill on main, and what is stored of it.
type view struct {
	skills.Function
	slug string
	id   string
	rows []db.RenderedView
	data string
	code string
	// signals are the clock and the weather it is drawn with, empty for a view that declares none.
	signals string
	// variant is the params of a page as a query, the size its row is kept under; empty for none.
	variant string
	// state is what the owner's taps made of the values it reads with useState.
	state widgetdef.States
	// broke are kept values it could not be drawn with, to be forgotten with the drawing that did without.
	broke widgetdef.States
}

func (v view) key() string { return v.code + ":" + v.data }

// kept says whether something of the view is stored, so that failing leaves it in place.
func (v view) row() (db.RenderedView, bool) {
	if len(v.rows) == 0 {
		return db.RenderedView{}, false
	}
	return v.rows[0], true
}

// drawSkill looks at the views of one skill. moved is false when only the clock or the weather did.
func (s *Service) drawSkill(ctx context.Context, sk skills.Skill, rows []db.RenderedView, moved bool, turn *turn) error {
	byName := map[string][]db.RenderedView{}
	for _, r := range rows {
		byName[r.Name] = append(byName[r.Name], r)
	}
	if len(sk.Functions) == 0 {
		for _, old := range byName {
			if err := s.fail(ctx, stored(old), broken); err != nil {
				return err
			}
		}
		return nil
	}
	var list []view
	ids := map[string]string{}
	pending := slices.ContainsFunc(sk.Functions, func(f skills.Function) bool { return f.View != nil && f.WaitsOwner() })
	for _, f := range sk.Functions {
		if f.View == nil {
			continue
		}
		v := view{Function: f, slug: sk.Slug, rows: byName[f.Name], code: format + ":" + sk.TreeHash}
		if f.View.Kind == scripthost.ViewWidget {
			v.id = skills.WidgetID(sk.Slug, f)
		}
		if old, ok := v.row(); ok && old.Kind != f.View.Kind {
			if pending {
				continue
			}
			if err := s.drop(ctx, v.rows); err != nil {
				return err
			}
			v.rows = nil
		}
		delete(byName, f.Name)
		if f.View.Kind == scripthost.ViewPage {
			pages, stale := s.variants(sk, v)
			if err := s.dropVariants(ctx, stale); err != nil {
				return err
			}
			list = append(list, pages...)
			continue
		}
		list = append(list, v)
	}
	if !pending {
		if err := s.adopt(ctx, list, byName); err != nil {
			return err
		}
	}
	for _, name := range sortedKeys(byName) {
		old := byName[name]
		var err error
		if pending {
			err = s.fail(ctx, stored(old), waiting)
		} else {
			err = s.drop(ctx, old)
		}
		if err != nil {
			return err
		}
	}
	if len(list) == 0 || sk.State != skills.StateActive {
		s.use.forget(sk.Slug)
		return nil
	}
	defer func() { s.use.learn(sk.Slug, list) }()
	// One that ran into the time limit waits behind the others.
	slices.SortStableFunc(list, func(a, b view) int { return s.use.late(a).Compare(s.use.late(b)) })
	var away error
	migrated, why := false, ""
	var later []int
	draw := func(i int, last bool) error {
		err := s.draw(ctx, list[i], list, moved, last, turn)
		if errors.Is(err, errParked) {
			return nil
		}
		if errors.Is(err, scripthost.ErrUnavailable) {
			away = err
			return nil
		}
		if err != nil {
			return err
		}
		now, err := s.Q.ListSkillViews(ctx, sk.Slug)
		list[i].rows = slices.DeleteFunc(now, func(r db.RenderedView) bool {
			return r.Name != list[i].Name || list[i].View.Kind == scripthost.ViewPage && r.Size != list[i].variant
		})
		return err
	}
	for i, v := range list {
		if other, taken := ids[v.id]; taken && v.id != "" {
			if err := s.fail(ctx, v, fmt.Sprintf("its id %s is also the one of %s", v.id, other)); err != nil {
				return err
			}
			continue
		}
		ids[v.id] = v.Name
		if v.WaitsOwner() {
			if err := s.fail(ctx, v, waiting); err != nil {
				return err
			}
			continue
		}
		if !migrated {
			migrated = true
			why = s.migrate(ctx, sk)
		}
		if why != "" {
			if err := s.fail(ctx, v, why); err != nil {
				return err
			}
			continue
		}
		if err := draw(i, false); errors.Is(err, errTaken) {
			later = append(later, i)
		} else if err != nil {
			return err
		}
		if !turn.wait && s.use.slow(list[i]) && s.touched(sk.Slug) {
			// The views that did not fail go first in the next pass, and the slow one that waited longest.
			s.put(sk.Slug, false, moved)
			return away
		}
	}
	// A key may have moved between two views, so the one that gave it up is drawn before this is called a failure.
	for _, i := range later {
		if err := draw(i, true); err != nil {
			return err
		}
	}
	return away
}

// stored is a view the code no longer has in that form, as far as its rows tell.
func stored(rows []db.RenderedView) view {
	r := rows[0]
	v := view{slug: r.Skill, id: r.Item, rows: rows}
	v.Name, v.View = r.Name, &scripthost.ViewSpec{Kind: r.Kind}
	return v
}

// adopt gives what a view drew to the view that has another name in the new code, so that the owner's layout and edits
// stay: a widget goes by its id, Wallet items by being the only such view that came and the only one that went.
func (s *Service) adopt(ctx context.Context, list []view, gone map[string][]db.RenderedView) error {
	undrawn := func(v view) bool { r, ok := v.row(); return !ok || r.RenderedAt == 0 }
	var wallets, came []string
	for _, name := range sortedKeys(gone) {
		if gone[name][0].Kind == scripthost.ViewWallet {
			wallets = append(wallets, name)
		}
	}
	for _, v := range list {
		if v.View.Kind == scripthost.ViewWallet && undrawn(v) {
			came = append(came, v.Name)
		}
	}
	for i := range list {
		v := &list[i]
		if !undrawn(*v) {
			continue
		}
		was := ""
		switch v.View.Kind {
		case scripthost.ViewWallet:
			if len(wallets) == 1 && len(came) == 1 {
				was = wallets[0]
			}
		case scripthost.ViewWidget:
			for _, name := range sortedKeys(gone) {
				if r := gone[name][0]; r.Kind == scripthost.ViewWidget && r.Item == v.id {
					was = name
				}
			}
		}
		if was == "" {
			continue
		}
		if err := s.Q.DeleteRenderedView(ctx, db.DeleteRenderedViewParams{Skill: v.slug, Name: v.Name}); err != nil {
			return err
		}
		if err := s.Q.RenameRenderedView(ctx, db.RenameRenderedViewParams{Name: v.Name, Skill: v.slug, Was: was}); err != nil {
			return err
		}
		v.rows = gone[was]
		delete(gone, was)
	}
	return nil
}

// Forget drops what is stored of the views of a skill whose widgets and Wallet items were deleted with it.
func (s *Service) Forget(ctx context.Context, slug string) error {
	s.use.forget(slug)
	defer s.Changed()
	return s.Q.DeleteSkillViews(ctx, slug)
}

// migrate brings the databases to the version of the approved code, so that a view never reads tables of another one.
func (s *Service) migrate(ctx context.Context, sk skills.Skill) string {
	for _, d := range sk.Meta.Databases {
		if _, err := s.Data.Migrate(ctx, agentdata.Owner{Kind: "skill", ID: sk.Slug}, d.File, d.Migrations); err != nil {
			return s.why(fmt.Errorf("database %s: %w", d.File, err))
		}
	}
	return ""
}

// draw answers errTaken when another view holds a key of this one, unless it is the last try.
func (s *Service) draw(ctx context.Context, v view, all []view, moved, last bool, turn *turn) error {
	state, err := s.state(ctx, v)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return err
	}
	v.state = state
	data, err := s.dataVersion(ctx, v)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return s.fail(ctx, v, s.why(fmt.Errorf("the data cannot be read: %w", err)))
	}
	v.data = data
	v.signals = s.signals(ctx, v.View)
	old, had := v.row()
	if had && (!moved || old.Tried == v.key() || old.Error == "" && old.CodeVersion == v.code && old.DataVersion == v.data && s.sameSizes(v)) && !s.due(v, old) {
		return nil
	}
	if s.use.slow(v) && !turn.enterSlow() {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errParked
	}
	raw, err := s.Skills.Render(ctx, v.slug, v.Name, v.params(), v.state)
	if err == nil {
		// What was read may be newer than the version taken before it, and then the next pass draws it once more.
		err = s.publish(ctx, v, raw, all)
	}
	if err != nil && ctx.Err() == nil && s.drawAnew(ctx, v, all, err) {
		err = nil
	}
	switch {
	case err == nil:
		s.use.failed(v, time.Time{}, false)
		return nil
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(err, scripthost.ErrUnavailable), errors.Is(err, errTaken) && !last:
		return err
	case errors.Is(err, skills.ErrRenaming):
		return scripthost.ErrUnavailable
	case errors.Is(err, skills.ErrAppMissing):
		return nil
	}
	late := errors.Is(err, scripthost.ErrTimeout)
	s.use.failed(v, s.Now(), late)
	// The same data and code fail the same way, but a time limit may have been the server's load.
	if late {
		v.data = ""
	}
	return s.fail(ctx, v, s.why(err))
}

func (s *Service) sameSizes(v view) bool {
	have := make([]string, 0, len(v.rows))
	for _, r := range v.rows {
		have = append(have, r.Size)
	}
	want := slices.Clone(v.View.Sizes)
	if len(want) == 0 {
		want = []string{v.variant}
	}
	slices.Sort(have)
	slices.Sort(want)
	return slices.Equal(have, want)
}

// dataVersion names the state of every database the view may read, of its module's sources and of the values it keeps.
func (s *Service) dataVersion(ctx context.Context, v view) (string, error) {
	read := []string{v.slug}
	for _, n := range v.Needs {
		if slug, ok := strings.CutPrefix(n, skills.DBReadNeed); ok {
			read = append(read, slug)
		}
	}
	slices.Sort(read)
	h := sha256.New()
	if len(v.state) > 0 {
		raw, err := json.Marshal(v.state)
		if err != nil {
			return "", err
		}
		_, _ = fmt.Fprintf(h, "state=%s\n", raw)
	}
	if s.Sources != nil {
		ver, err := s.Sources(ctx, v.slug)
		if err != nil {
			return "", err
		}
		if ver != "" {
			_, _ = fmt.Fprintf(h, "sources=%s\n", ver)
		}
	}
	for _, slug := range slices.Compact(read) {
		files, err := s.Data.Versions(ctx, agentdata.Owner{Kind: "skill", ID: slug})
		if err != nil {
			return "", err
		}
		for _, f := range sortedKeys(files) {
			_, _ = fmt.Fprintf(h, "%s/%s=%s\n", slug, f, strconv.FormatInt(files[f], 10))
		}
	}
	return hex.EncodeToString(h.Sum(nil)[:12]), nil
}

func (s *Service) publish(ctx context.Context, v view, raw json.RawMessage, all []view) error {
	if v.View.Kind == scripthost.ViewWallet {
		return s.publishWallet(ctx, v, raw, all)
	}
	if v.View.Kind == scripthost.ViewPage {
		return s.publishPage(ctx, v, raw)
	}
	drawn, tables, states, err := decodeWidget(raw, v)
	if err != nil {
		return err
	}
	for _, t := range tables {
		if err := t.check(ctx, s.Data, v.slug); err != nil {
			return fmt.Errorf("table: %w", err)
		}
	}
	if err := s.Widgets.Publish(ctx, owner(v.slug), v.id, drawn, states, v.broke, func(q *db.Queries, trees map[string]string) error {
		for _, r := range v.rows {
			if _, still := trees[r.Size]; !still {
				if err := q.DropRenderedSize(ctx, db.DropRenderedSizeParams{Skill: v.slug, Name: v.Name, Size: r.Size}); err != nil {
					return err
				}
			}
		}
		for _, size := range sortedKeys(trees) {
			table, err := encode(tables[size])
			if err != nil {
				return err
			}
			if err := q.PutRenderedView(ctx, s.row(v, size, trees[size], table)); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return err
	}
	if old, ok := v.row(); ok && old.Item != "" && old.Item != v.id {
		return s.Widgets.Unpublish(ctx, owner(v.slug), old.Item)
	}
	return nil
}

func (s *Service) row(v view, size, tree, tables string) db.PutRenderedViewParams {
	return db.PutRenderedViewParams{Skill: v.slug, Name: v.Name, Size: size, Kind: v.View.Kind, Item: v.id, Tree: tree, Tables: tables, DataVersion: v.data, CodeVersion: v.code, Signals: v.signals, RenderedAt: s.Now().Unix(), SeenAt: s.Now().Unix()}
}

func (s *Service) publishWallet(ctx context.Context, v view, raw json.RawMessage, all []view) error {
	if s.Wallet == nil {
		return scripthost.ErrUnavailable
	}
	items, tree, tables, err := decodeWallet(raw, v)
	if err != nil {
		return err
	}
	for k, t := range tables {
		if err := t.check(ctx, s.Data, v.slug); err != nil {
			return fmt.Errorf("item %q: table: %w", k, err)
		}
	}
	for _, o := range all {
		if r, ok := o.row(); ok && o.Name != v.Name && o.View.Kind == scripthost.ViewWallet {
			for _, k := range drawnKeys(r.Tree) {
				if slices.ContainsFunc(items, func(d wallet.Drawn) bool { return d.Key == k }) {
					return fmt.Errorf("%w: the key %q is drawn by the view %s", errTaken, k, o.Name)
				}
			}
		}
	}
	old, _ := v.row()
	// The same items again would only take back what the owner changed on them.
	if old.Tree != tree {
		if _, err := s.Wallet.Publish(ctx, owner(v.slug), items, drawnKeys(old.Tree), by(v.slug)); err != nil {
			return err
		}
	}
	table, err := encode(tables)
	if err != nil {
		return err
	}
	return s.Q.PutRenderedView(ctx, s.row(v, "", tree, table))
}

// fail leaves what was drawn last in place and keeps the reason for the owner.
func (s *Service) fail(ctx context.Context, v view, why string) error {
	sizes := make([]string, 0, len(v.rows))
	for _, r := range v.rows {
		sizes = append(sizes, r.Size)
	}
	if len(sizes) == 0 {
		sizes = append(sizes, v.variant)
		if len(v.View.Sizes) > 0 {
			sizes[0] = v.View.Sizes[0]
		}
	}
	tried := v.key()
	if v.data == "" {
		tried = ""
	}
	if old, ok := v.row(); !ok || old.Error != why || old.Tried != tried {
		for _, size := range sizes {
			if err := s.Q.PutFailedView(ctx, db.PutFailedViewParams{Skill: v.slug, Name: v.Name, Size: size, Kind: v.View.Kind, Error: why, ErrorAt: s.Now().Unix(), Tried: tried, SeenAt: s.Now().Unix()}); err != nil {
				return err
			}
		}
		if v.View.Kind == scripthost.ViewPage {
			s.Changed()
		}
	}
	if old, ok := v.row(); ok && old.Item != "" && v.View.Kind == scripthost.ViewWidget {
		return s.Widgets.ViewFailed(ctx, owner(v.slug), old.Item, why)
	}
	return nil
}

func (s *Service) why(err error) string {
	text := []byte(err.Error())
	if s.Hide != nil {
		text = s.Hide(text)
	}
	out := string(text)
	for _, p := range []string{"scripthost: ", "pagedef: ", "skills: ", "views: ", "widgetdef: ", "widgets: ", "wallet: ", "agentdata: "} {
		out = strings.ReplaceAll(out, p, "")
	}
	return textcap.Line(out, maxWhy)
}

type drawnWidget struct {
	Size       string          `json:"size"`
	Definition json.RawMessage `json:"definition"`
	Table      json.RawMessage `json:"table"`
	State      json.RawMessage `json:"state"`
}

// decodeWidget reads what a view answered: every declared size once, each as any widget would be checked, and the values
// it keeps, which all sizes share.
func decodeWidget(raw json.RawMessage, v view) ([]widgets.Drawn, map[string]*Table, widgetdef.States, error) {
	var list []drawnWidget
	if err := strict(raw, &list); err != nil {
		return nil, nil, nil, err
	}
	if len(list) != len(v.View.Sizes) {
		return nil, nil, nil, fmt.Errorf("%w: the view answered %d sizes and declares %d", ErrInvalid, len(list), len(v.View.Sizes))
	}
	out, tables := make([]widgets.Drawn, 0, len(list)), map[string]*Table{}
	var states widgetdef.States
	for i, d := range list {
		if d.Size != v.View.Sizes[i] {
			return nil, nil, nil, fmt.Errorf("%w: the view answered size %s in place of %s", ErrInvalid, clip(d.Size), v.View.Sizes[i])
		}
		own, err := widgetdef.ParseStates(d.State)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("size %s: %w", d.Size, err)
		}
		if i == 0 {
			states = own
		} else if !maps.Equal(states, own) {
			return nil, nil, nil, fmt.Errorf("%w: its sizes keep different values", ErrInvalid)
		}
		var def widgets.Definition
		if err := widgetdef.Decode(d.Definition, &def); err != nil {
			return nil, nil, nil, fmt.Errorf("size %s: %w", d.Size, err)
		}
		if err := def.Validate(); err != nil {
			return nil, nil, nil, fmt.Errorf("size %s: %w", d.Size, err)
		}
		t, err := decodeTable(d.Table, v.slug, v.Needs)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("size %s: %w", d.Size, err)
		}
		if t != nil {
			tables[d.Size] = t
		}
		out = append(out, widgets.Drawn{Size: d.Size, Def: def})
	}
	return out, tables, states, nil
}

// decodeWallet reads the items of a view. tree is them as they are stored, tables are the big tables by the key of the
// item they belong to.
func decodeWallet(raw json.RawMessage, v view) (items []wallet.Drawn, tree string, tables map[string]*Table, err error) {
	var list []map[string]json.RawMessage
	if err := strict(raw, &list); err != nil {
		return nil, "", nil, err
	}
	if len(list) > wallet.MaxDrawn {
		return nil, "", nil, fmt.Errorf("%w: a view draws at most %d items", ErrInvalid, wallet.MaxDrawn)
	}
	tables = map[string]*Table{}
	for i, it := range list {
		if it == nil {
			return nil, "", nil, fmt.Errorf("%w: item %d is nothing", ErrInvalid, i+1)
		}
		table := it["table"]
		delete(it, "table")
		b, err := json.Marshal(it)
		if err != nil {
			return nil, "", nil, ErrInvalid
		}
		var d wallet.Drawn
		if err := json.Unmarshal(b, &d); err != nil {
			return nil, "", nil, fmt.Errorf("%w: item %d: %s", ErrInvalid, i+1, strings.TrimPrefix(err.Error(), "json: "))
		}
		if !wallet.ValidKey(d.Key) {
			return nil, "", nil, fmt.Errorf("%w: item %d needs a key", ErrInvalid, i+1)
		}
		t, err := decodeTable(table, v.slug, v.Needs)
		if err != nil {
			return nil, "", nil, fmt.Errorf("item %q: %w", d.Key, err)
		}
		if t != nil {
			tables[d.Key] = t
		}
		items = append(items, d)
	}
	b, err := json.Marshal(list)
	if err != nil {
		return nil, "", nil, ErrInvalid
	}
	return items, string(b), tables, nil
}

func drawnKeys(tree string) []string {
	var list []struct {
		Key string `json:"key"`
	}
	_ = json.Unmarshal([]byte(tree), &list)
	out := make([]string, 0, len(list))
	for _, it := range list {
		out = append(out, it.Key)
	}
	return out
}

func encode[T any](v T) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", ErrInvalid
	}
	if s := string(b); s != "null" && s != "{}" {
		return s, nil
	}
	return "", nil
}

func sortedKeys[V any](m map[string]V) []string { return slices.Sorted(maps.Keys(m)) }
