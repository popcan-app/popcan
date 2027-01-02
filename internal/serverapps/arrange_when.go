package serverapps

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/oidc"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

// arrangeRests is how long a failed arrangement rests before each further try. After the last one it takes the owner
// or the next start, of the app or of the server.
var arrangeRests = []time.Duration{time.Minute, 10 * time.Minute}

// arrangeData is what an Arrange was ordered for.
type arrangeData struct {
	Key string `json:"key"`
	// Try is a job that only has the app write to Popcan once more.
	Try bool `json:"try,omitempty"`
}

// arrangeTry is what became of the tries for one key.
type arrangeTry struct {
	key    string
	failed int
	next   time.Time
	// looks counts how often an address that is new was seen.
	looks int
}

// arranges says that there is something to set up in an app and that it runs.
func arranges(r record) bool {
	if r.Wanted != 1 || State(r.State) != Running || r.runs == nil || r.runs.plan.Web == nil {
		return false
	}
	return r.runs.plan.SetsUp()
}

// opensAt is where an app opens, also while nobody asks: then it is where the owner opened it last.
func (m *Manager) opensAt(ctx context.Context, app string, web spec.Web) (string, error) {
	if at := m.o.Opens(ctx, app, web); at != "" {
		return at, nil
	}
	row, err := some(m.o.Store.Q.ServerAppSignInGet(ctx, app))
	if err != nil || row == nil {
		return "", err
	}
	return row.Seen, nil
}

// arrangeKey changes with everything an arrangement depends on.
func arrangeKey(r record, address string) string {
	if p := r.runs.plan; !p.FollowsAddress() {
		known := address != "" && slices.ContainsFunc(p.Settings, namesAddress)
		if address = ""; known {
			address = "known"
		}
	}
	sum := sha256.Sum256(fmt.Appendf(nil, "%s\n%s\n%d\n%s", r.Plan, r.Machine, r.Placement, address))
	return hex.EncodeToString(sum[:])
}

// followArrangements begins what is due: for a new plan, place, address or data, and again after a failure.
func (m *Manager) followArrangements(ctx context.Context) {
	if ctx.Err() != nil || !m.o.On(ctx) {
		return
	}
	rows, err := m.o.Store.Q.ServerAppList(ctx)
	if err != nil {
		m.warn(ctx, "the server apps were not read", "", err)
		return
	}
	for _, row := range rows {
		err := m.arrangeDue(ctx, row)
		if err != nil && !errors.Is(err, ErrBusy) && !errors.Is(err, ErrState) && !errors.Is(err, machines.ErrMainMoves) {
			m.warn(ctx, "a server app was not set up", row.ID, err)
		}
	}
}

func (m *Manager) arrangeDue(ctx context.Context, row db.ServerApp) error {
	if row.Wanted != 1 || State(row.State) != Running {
		return nil
	}
	r, err := m.record(ctx, row)
	if err != nil || !arranges(r) {
		return err
	}
	last, err := some(m.o.Store.Q.ServerJobLast(ctx, thingPrefix+row.ID))
	if err != nil || last != nil && (last.Status == string(JobRunning) || m.worksOn(last.ID)) {
		return err
	}
	p := r.runs.plan
	if at := m.o.Opens(ctx, row.ID, *p.Web); p.HoldsAddress() && at != "" && at != row.Address {
		// It is restarted first.
		return nil
	}
	was, err := m.signInRow(ctx, row.ID)
	if err != nil {
		return err
	}
	at, err := m.opensAt(ctx, r.ID, *p.Web)
	if err != nil {
		return err
	}
	key := arrangeKey(r, at)
	if before := arrangeKey(r, was.Address); at == "" && was.Done == before {
		// An address that is not known now is no new one.
		key = before
	}
	if was.Done == key {
		troubled, err := m.arrangeTroubled(ctx, row.ID, p, row.Machine, was)
		if err != nil || !troubled {
			return err
		}
	}
	if waits, err := m.setupListens(ctx, row.ID); err != nil || waits {
		return err
	}
	if !m.arrangeNow(row.ID, key, p.FollowsAddress() && at != "" && was.Address != "" && was.Address != at) {
		return nil
	}
	_, err = m.beginArrange(ctx, r, key, By{Key: byItself, Owner: true}, func(q *db.Queries) error {
		// Another look may have begun one since.
		now, err := some(q.ServerJobLast(ctx, thingPrefix+row.ID))
		if err == nil && now != nil && (last == nil || now.ID != last.ID) {
			err = ErrBusy
		}
		return err
	})
	return err
}

// worksOn says that the end of a job is not counted yet.
func (m *Manager) worksOn(job string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.working[job]
}

func (m *Manager) signInRow(ctx context.Context, app string) (db.ServerAppSignIn, error) {
	row, err := some(m.o.Store.Q.ServerAppSignInGet(ctx, app))
	if err != nil || row == nil {
		return db.ServerAppSignIn{App: app}, err
	}
	return *row, nil
}

// arrangeNow says whether a try may begin. An address counts once two looks saw it.
func (m *Manager) arrangeNow(app, key string, moved bool) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	t := m.arranged[app]
	if t == nil || t.key != key {
		t = &arrangeTry{key: key}
		m.arranged[app] = t
	}
	t.looks++
	return (!moved || t.looks > 1) && t.failed <= len(arrangeRests) && !m.o.Now().Before(t.next)
}

// arrangeTroubled says that an arrangement that came to its end left something undone.
func (m *Manager) arrangeTroubled(ctx context.Context, app string, p spec.Plan, machine string, now db.ServerAppSignIn) (bool, error) {
	if OneSignInState(now.State) == OneSignInFails {
		return true, nil
	}
	have, err := m.o.Store.Q.ServerAppSettingsOf(ctx, app)
	if err != nil {
		return false, err
	}
	if slices.ContainsFunc(have, func(s db.ServerAppSetting) bool {
		over := slices.Contains([]ServerAppSettingState{SettingDone, SettingYours}, ServerAppSettingState(s.State))
		return !over && slices.ContainsFunc(p.Settings, func(x spec.Setting) bool { return x.Name == s.Name })
	}) {
		return true, nil
	}
	return m.waysTroubled(ctx, app, p, machine)
}

// setupListens says that a setup has not heard of the last job yet. It would miss that job once another one is the last.
func (m *Manager) setupListens(ctx context.Context, app string) (bool, error) {
	if m.o.Chats == nil {
		return false, nil
	}
	row, err := some(m.o.Store.Q.ServerAppSetupGet(ctx, app))
	if err != nil || row == nil || row.EndedAt > 0 {
		return false, err
	}
	n, err := m.jobNews(ctx, *row)
	if err != nil || n.comes || n.word == "" {
		return n.comes, err
	}
	last, err := m.o.Store.Q.ServerJobGet(ctx, n.job)
	return m.o.Now().Unix()-last.EndedAt < int64(patience/time.Second), err
}

// orderArrange begins the job. anew makes it the first time again, also where the owner has another sign-in.
func (m *Manager) orderArrange(ctx context.Context, app string, anew bool, by By) (ServerJob, error) {
	if !by.Owner {
		return ServerJob{}, ErrYes
	}
	r, err := m.find(ctx, app)
	if err != nil {
		return ServerJob{}, err
	}
	if !arranges(r) {
		return ServerJob{}, ErrState
	}
	at, err := m.opensAt(ctx, app, *r.runs.plan.Web)
	if err != nil {
		return ServerJob{}, err
	}
	j, err := m.beginArrange(ctx, r, arrangeKey(r, at), by, func(q *db.Queries) error {
		if !anew {
			return nil
		}
		_, err := q.ServerAppSignInAnew(ctx, db.ServerAppSignInAnewParams{Now: m.o.Now().Unix(), App: app})
		return err
	})
	if err == nil {
		m.forgetTries(app)
	}
	return j, err
}

func (m *Manager) beginArrange(ctx context.Context, r record, key string, by By, also func(q *db.Queries) error) (ServerJob, error) {
	return m.orderPart(ctx, r.ID, Arrange, by, func(q *db.Queries, now db.ServerApp, d *jobData) error {
		if now.Plan != r.Plan || now.Machine != r.Machine || now.Placement != r.Placement {
			return ErrState
		}
		d.Arrange = &arrangeData{Key: key}
		fresh, err := onlyInstalled(ctx, q, r.ID)
		if err != nil {
			return err
		}
		if fresh {
			d.Old = ""
		}
		return also(q)
	}, Running)
}

// onlyInstalled says that nothing was done with an app since its first installation. Popcan may make the first account in it then.
func onlyInstalled(ctx context.Context, q *db.Queries, app string) (bool, error) {
	all, err := q.ServerJobsOf(ctx, thingPrefix+app)
	i := slices.IndexFunc(all, func(j db.ServerJob) bool { return j.Kind != string(Arrange) })
	return i >= 0 && all[i].Kind == string(Install) && all[i].Status == string(JobDone) && decodeJob(all[i].Data).Old == "", err
}

func (m *Manager) forgetTries(app string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.arranged, app)
}

// arrangedNow writes down what an arrangement that came to its end was for.
func (w *work) arrangedNow(ctx context.Context) error {
	if w.d.Arrange == nil || w.triesWays() {
		return nil
	}
	q, done := w.m.o.Store.Q, db.ServerAppSignInDoneParams{Done: w.d.Arrange.Key, App: w.app}
	n, err := q.ServerAppSignInDone(ctx, done)
	if err != nil || n > 0 {
		return err
	}
	if err := q.ServerAppSignInState(ctx, db.ServerAppSignInStateParams{App: w.app, Now: w.m.o.Now().Unix()}); err != nil {
		return err
	}
	_, err = q.ServerAppSignInDone(ctx, done)
	return err
}

// arrangeEnded hears of each job that is over and counts the tries. The owner hears once that members do not get in, after the last of them.
func (m *Manager) arrangeEnded(ctx context.Context, w *work) {
	if w.kind == Start || w.kind == Restart {
		m.forgetTries(w.app)
	}
	if w.d.Arrange == nil || w.triesWays() || ctx.Err() != nil {
		return
	}
	fails, err := m.arrangeFailed(ctx, w)
	if err != nil {
		m.warn(ctx, "what became of the first settings of a server app is not known", w.app, err)
		return
	}
	if !fails {
		m.forgetTries(w.app)
		return
	}
	away := m.lostDisk(ctx, w.app)
	m.mu.Lock()
	t := m.arranged[w.app]
	if t == nil || t.key != w.d.Arrange.Key {
		t = &arrangeTry{key: w.d.Arrange.Key}
		m.arranged[w.app] = t
	}
	if away {
		// It counts as no try, and begins once the disk is back.
		t.next = m.o.Now().Add(arrangeRests[0])
		m.mu.Unlock()
		return
	}
	if t.failed++; t.failed <= len(arrangeRests) {
		t.next = m.o.Now().Add(arrangeRests[t.failed-1])
	}
	last := t.failed == len(arrangeRests)+1
	m.mu.Unlock()
	if !last {
		return
	}
	is, err := m.arranger.state(ctx, w.app)
	if err != nil {
		m.warn(ctx, "the sign-in of a server app is not known", w.app, err)
		return
	}
	if is == nil || is.State != OneSignInFails || is.Way != spec.WayOIDC || !is.Members || is.Open {
		return
	}
	if row, err := m.o.Store.Q.ServerAppGet(ctx, w.app); err == nil {
		m.o.Tell(ctx, Notice{App: w.app, Title: row.Title, Kind: NoticeSignIn, Code: is.Code})
	}
}

func (m *Manager) arrangeFailed(ctx context.Context, w *work) (bool, error) {
	j, err := m.o.Store.Q.ServerJobGet(ctx, w.id)
	if err != nil || j.Status != string(JobDone) {
		return true, err
	}
	p, err := w.plan(ctx, w.d.Plan)
	if err != nil {
		return false, err
	}
	now, err := m.signInRow(ctx, w.app)
	if err != nil {
		return false, err
	}
	return m.arrangeTroubled(ctx, w.app, p, w.d.Machine, now)
}

// accountKnown lets an arrangement go on that waited for the owner's account, or failed with the one it had.
func (m *Manager) accountKnown(ctx context.Context, app string) {
	now, err := m.signInRow(ctx, app)
	if err == nil && now.Done != "" && !strings.HasPrefix(now.Done, begunAt) && slices.Contains([]OneSignInState{OneSignInWaits, OneSignInFails}, OneSignInState(now.State)) {
		_, err = m.o.Store.Q.ServerAppSignInDone(ctx, db.ServerAppSignInDoneParams{App: app})
	}
	if err != nil {
		m.warn(ctx, "a server app is set up later", app, err)
	}
	m.forgetTries(app)
	select {
	case m.asked <- struct{}{}:
	default:
	}
}

// ownerGotIn ends the wait for the account of the owner: an app that shuts a sign-in for a while takes the same one later.
func (m *Manager) ownerGotIn(ctx context.Context, app string) {
	if now, err := m.signInRow(ctx, app); err == nil && OneSignInState(now.State) == OneSignInWaits && now.Code == CodeOneAccount {
		m.accountKnown(ctx, app)
	}
}

// olderData says that the job put older data in place, and from when that is. 0 is not known.
func (w *work) olderData(ctx context.Context) (from int64, is bool, err error) {
	switch w.kind {
	case Restore, Downgrade:
		if w.d.Copy == nil || w.d.Copy.ID == "" {
			return 0, w.kind == Restore, nil
		}
		c, err := w.m.copyOf(ctx, w.app, w.d.Copy.ID)
		if errors.Is(err, ErrNotFound) {
			err = nil
		}
		return c.Created, true, err
	case Reclaim:
		return w.d.Move.Left, true, nil
	}
	return 0, false, nil
}

func (w *work) forgetsNewer(ctx context.Context) error {
	from, is, err := w.olderData(ctx)
	if err != nil || !is {
		return err
	}
	if err := w.m.arranger.restored(ctx, w.app, from); err != nil {
		return err
	}
	w.m.forgetTries(w.app)
	_, err = w.m.o.Store.Q.ServerAppSignInDone(ctx, db.ServerAppSignInDoneParams{App: w.app})
	return err
}

// oneSignIn is the plan as the containers of an app on a machine get it, with the values for the sign-in with Popcan. An app
// where the owner switched it off keeps the way to Popcan, so that it can be set up again without a restart.
func (m *Manager) oneSignIn(p spec.Plan, machine string) (spec.Plan, map[string]string) {
	if m.o.OneSignIn == nil || machine != "" || p.OneSignIn == nil || p.OneSignIn.Way != spec.WayOIDC || p.SignInTaken() {
		return p, nil
	}
	id, secret := m.o.OneSignIn.Client(p.App)
	return p.WithSignIn(true), map[string]string{spec.GivenIssuer: oidc.Issuer, spec.GivenClient: id, spec.GivenSecret: secret}
}

// withSignIn adds to a slot what the sign-in with Popcan needs.
func (m *Manager) withSignIn(s *run.Slot, machine string) {
	plan, asks := m.oneSignIn(s.Plan, machine)
	s.Plan = plan
	given := map[string]string{}
	maps.Copy(given, s.Given)
	maps.Copy(given, asks)
	if slices.Contains(s.Plan.Given(), spec.GivenScheme) {
		scheme, _, _ := strings.Cut(s.Address, "://")
		given[spec.GivenScheme] = cmp.Or(scheme, "http")
	}
	if len(given) > 0 {
		s.Given = given
	}
}

// stays says why an app does not go from one machine to another: its people get in with their Popcan, which it could not ask.
func (m *Manager) stays(ctx context.Context, app, from, to string) ([]machines.Problem, error) {
	if to == "" || from == to {
		return nil, nil
	}
	if asks, err := m.arranger.asksPopcan(ctx, app); err != nil || !asks {
		return nil, err
	}
	return []machines.Problem{{Code: machines.ProblemSignIn, Hard: true}}, nil
}
