package packs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	stepApp      = "app"
	stepSigner   = "signer"
	stepSettings = "settings"
	stepKeys     = "keys"
	stepLand     = "land"
	stepServer   = "server"
	stepSignin   = "signin"
	stepFirst    = "first"
	stepDone     = "done"

	isAsking  = "asks"
	isSkipped = "skipped"
)

// order is that of a yes. In an update the server app goes first, with its copy: the code lands when that ended well.
func order(do string) []string {
	switch do {
	case doUpdate:
		return []string{stepApp, stepSigner, stepSettings, stepKeys, stepServer, stepLand, stepDone}
	case doBack:
		return []string{stepServer, stepLand, stepDone}
	}
	return []string{stepApp, stepSigner, stepSettings, stepKeys, stepLand, stepServer, stepSignin, stepFirst, stepDone}
}

// needless says that a step has nothing to do for this pack.
func (j *job) needless(step string) bool {
	h := j.Header
	switch step {
	case stepApp, stepSigner:
		return h.App == nil
	case stepSettings:
		return len(j.Settings) == 0
	case stepKeys:
		return len(j.Slots) == 0
	case stepLand:
		return len(code(j.land)) == 0 && len(j.Delete) == 0
	case stepServer:
		return h.Server == nil || j.Away
	case stepSignin:
		return h.Setup == nil || h.Setup.Ready == ""
	case stepFirst:
		return h.Setup == nil || h.Setup.First == ""
	}
	return false
}

type stepError struct {
	code string
	asks bool
	err  error
}

func (e *stepError) Error() string {
	if e.err == nil {
		return "packs: " + e.code
	}
	return e.err.Error()
}
func (e *stepError) Unwrap() error { return e.err }

func shown(r db.Pack, j *job) []Step {
	out, passed := []Step{}, true
	for _, name := range order(j.Do) {
		st := Step{Name: name}
		if name == r.Step {
			passed = false
			switch State(r.State) {
			case Failed:
				st.State, st.Code = "failed", r.Code
			case Adding:
				if st.State = "runs"; r.Code != "" {
					st.State, st.Code = isAsking, r.Code
				}
			default:
				st.State = "done"
			}
			out = append(out, st)
			continue
		}
		switch {
		case j.needless(name) || j.skipped(name):
			st.State = isSkipped
		case passed:
			st.State = "done"
		default:
			st.State = "waits"
		}
		out = append(out, st)
	}
	return out
}

func (s *Service) claim(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.runs[id] != nil {
		return ErrBusy
	}
	s.runs[id] = &running{stop: func() {}, done: make(chan struct{})}
	return nil
}

func (s *Service) release(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r := s.runs[id]; r != nil {
		close(r.done)
		delete(s.runs, id)
	}
}

// halt ends the work on a pack and waits for that.
func (s *Service) halt(id string) {
	s.mu.Lock()
	r := s.runs[id]
	s.mu.Unlock()
	if r != nil {
		r.stop()
		<-r.done
	}
}

func (s *Service) start(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.runs[id] != nil || s.ctx.Err() != nil {
		return
	}
	ctx, stop := context.WithCancel(s.ctx)
	s.runs[id] = &running{stop: stop, done: make(chan struct{})}
	s.wg.Go(func() {
		defer stop()
		defer s.release(id)
		s.goOn(ctx, id)
	})
}

// Resume goes on with what a restart cut, and pauses again what a source took back.
func (s *Service) Resume(ctx context.Context) {
	rows, err := s.o.Store.Q.PackList(ctx)
	if err != nil {
		s.o.Log.Warn("the packs cannot be read", "error", err)
		return
	}
	for _, r := range rows {
		if r.State == string(Adding) && r.Code == "" {
			s.start(r.ID)
		}
	}
	s.Withdraw(ctx, "")
}

func (s *Service) goOn(ctx context.Context, id string) {
	for ctx.Err() == nil {
		r, err := s.row(ctx, id)
		if err != nil || r == nil || r.State != string(Adding) || r.Code != "" {
			return
		}
		j, err := s.work(ctx, id)
		if err != nil || j == nil {
			if ctx.Err() == nil {
				s.o.Log.Warn("the work on a pack cannot be read", "pack", id, "error", err)
				s.set(ctx, id, Failed, r.Step, "other")
			}
			return
		}
		if !j.needless(r.Step) && !j.skipped(r.Step) {
			err = s.do(ctx, r, j)
		}
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			fail, ok := errors.AsType[*stepError](err)
			if !ok {
				fail = &stepError{code: "other", err: err}
			}
			state := Failed
			if fail.asks {
				state = Adding
			} else {
				s.o.Log.Warn("a step of a pack failed", "pack", id, "step", r.Step, "code", fail.code, "error", err)
			}
			s.set(ctx, id, state, r.Step, fail.code)
			return
		}
		if r.Step == stepDone {
			return
		}
		steps := order(j.Do)
		next := steps[slices.Index(steps, r.Step)+1]
		if err := s.half(ctx, r, j, next); err != nil {
			s.o.Log.Warn("a pack could not be noted as installed", "pack", id, "error", err)
			s.set(ctx, id, Failed, r.Step, "other")
			return
		}
		if !s.set(ctx, id, Adding, next, "") {
			return
		}
	}
}

func (s *Service) set(ctx context.Context, id string, state State, step, code string) bool {
	n, err := s.o.Store.Q.PackStepSet(ctx, db.PackStepSetParams{State: string(state), Step: step, Code: code, UpdatedAt: s.o.Now().Unix(), ID: id})
	if err != nil && ctx.Err() == nil {
		s.o.Log.Warn("the step of a pack was not kept", "pack", id, "error", err)
	}
	return err == nil && n > 0
}

// half notes the version as installed once files and server app are both here, whatever the steps after that say.
func (s *Service) half(ctx context.Context, r *db.Pack, j *job, next string) error {
	steps := order(j.Do)
	at := slices.Index(steps, next)
	if j.Settled || at <= slices.Index(steps, stepLand) || at <= slices.Index(steps, stepServer) {
		return nil
	}
	if r.Stopped != "" {
		if err := s.pause(ctx, r.ID, j, ""); err != nil {
			return err
		}
	}
	if err := s.o.Code.SetPackBase(ctx, r.ID, j.pack); err != nil {
		return err
	}
	head, err := json.Marshal(j.Header)
	if err != nil {
		return err
	}
	var was *before
	if j.Do == doUpdate {
		if was, err = s.earlier(ctx, r.ID); err != nil {
			return err
		}
	}
	j.Settled = true
	anyway := int64(0)
	if j.Do == doAdd {
		anyway = r.RunAnyway
	}
	return s.o.Store.Tx(ctx, func(q *db.Queries) error {
		if j.Do == doBack {
			if err := q.PackWorkDelete(ctx, db.PackWorkDeleteParams{Pack: r.ID, Kind: kindBefore}); err != nil {
				return err
			}
		}
		if was != nil {
			was.Landed = sums(j.land)
			about, err := json.Marshal(was)
			if err != nil {
				return err
			}
			if _, err := q.PackWorkAboutSet(ctx, db.PackWorkAboutSetParams{About: string(about), Pack: r.ID, Kind: kindBefore}); err != nil {
				return err
			}
		}
		if err := q.PackWorkDelete(ctx, db.PackWorkDeleteParams{Pack: r.ID, Kind: kindJoin}); err != nil {
			return err
		}
		if err := q.PackPut(ctx, db.PackPutParams{
			ID: r.ID, Source: j.Source, SourceName: j.SourceName, Version: int64(j.Header.Version), Digest: j.Digest, CommitHash: j.Commit, Header: string(head),
			BaseRef: r.ID, State: r.State, Step: r.Step, RunAnyway: anyway, AddedAt: r.AddedAt, UpdatedAt: s.o.Now().Unix(),
		}); err != nil {
			return err
		}
		a, err := json.Marshal(j)
		if err != nil {
			return err
		}
		_, err = q.PackWorkAboutSet(ctx, db.PackWorkAboutSetParams{About: string(a), Pack: r.ID, Kind: kindWork})
		return err
	})
}

func (s *Service) do(ctx context.Context, r *db.Pack, j *job) error {
	if j.Do != doBack && !j.Settled && r.Step != stepDone && (j.Do != doAdd || r.RunAnyway == 0) && s.withdrawal(ctx, j.Source, r.ID, j.Header.Version) != nil {
		return &stepError{code: fitsWithdrawn, err: ErrStopped}
	}
	switch r.Step {
	case stepApp:
		return s.doApp(ctx, j)
	case stepSigner:
		return s.doSigner(ctx, j)
	case stepSettings:
		return nil
	case stepKeys:
		return s.doKeys(ctx, j)
	case stepLand:
		return s.doLand(ctx, r, j)
	case stepServer:
		return s.doServer(ctx, r, j)
	case stepSignin:
		ready, err := s.o.Runs.Ready(ctx, j.Header.Setup.Ready)
		if err != nil {
			return &stepError{code: "ready", err: err}
		}
		if !ready {
			return &stepError{code: "signin", asks: true}
		}
		return nil
	case stepFirst:
		if err := s.o.Runs.First(ctx, j.Header.Setup.First); err != nil {
			return &stepError{code: "first", err: err}
		}
		return nil
	}
	if err := s.settle(ctx, r.ID, Added); err != nil {
		return err
	}
	s.withdrawn(ctx, r.ID)
	return nil
}

// resting is the state of a pack nobody works on.
func (s *Service) resting(ctx context.Context, r *db.Pack) State {
	if r.Stopped == "" {
		return Added
	}
	if base, err := s.base(ctx, r.ID); err == nil && len(slugs(filesOf(r.ID, base))) == 0 {
		return Added
	}
	return Stopped
}

// settle ends the work: the row is all that is left of it.
func (s *Service) settle(ctx context.Context, id string, state State) error {
	return s.o.Store.Tx(ctx, func(q *db.Queries) error {
		if _, err := q.PackStepSet(ctx, db.PackStepSetParams{State: string(state), UpdatedAt: s.o.Now().Unix(), ID: id}); err != nil {
			return err
		}
		return q.PackWorkDelete(ctx, db.PackWorkDeleteParams{Pack: id, Kind: kindWork})
	})
}

func (s *Service) doApp(ctx context.Context, j *job) error {
	pkg := j.Header.App.Package
	here, err := s.o.Phone.App(ctx, pkg)
	if err != nil {
		return &stepError{code: "phone", err: err}
	}
	if !here.There {
		err := s.o.Phone.Install(ctx, pkg, j.Header.Name)
		if errors.Is(err, ErrNoStore) {
			return &stepError{code: "no-store", err: err}
		}
		if err != nil {
			return &stepError{code: "install", err: err}
		}
		if here, err = s.o.Phone.App(ctx, pkg); err != nil {
			return &stepError{code: "phone", err: err}
		}
	}
	if here.There && here.Code < j.Header.App.From {
		return &stepError{code: "old", err: ErrFits}
	}
	if !here.There {
		return &stepError{code: "install", err: errors.New("packs: the app did not come")}
	}
	return nil
}

func (s *Service) doSigner(ctx context.Context, j *job) error {
	here, err := s.o.Phone.App(ctx, j.Header.App.Package)
	if err != nil {
		return &stepError{code: "phone", err: err}
	}
	if !here.There || len(here.Signers) == 0 || !signedBy(here, j.Header) {
		return &stepError{code: "signer", err: errors.New("packs: the app is signed by somebody else than the pack says")}
	}
	return nil
}

func (s *Service) doKeys(ctx context.Context, j *job) error {
	for _, slot := range j.Slots {
		if s.o.Filled != nil && !s.o.Filled(ctx, slot) {
			return &stepError{code: "keys", asks: true}
		}
	}
	return nil
}

// untouched refuses to write over what the owner changed since the yes. Files that are the new ones already come from a try
// that was cut off.
func (s *Service) untouched(ctx context.Context, j *job, counts func(p string) bool) error {
	if j.Do == doBack {
		return nil
	}
	have, err := s.mine(ctx, slices.DeleteFunc(folders(j.land, j.Mine), func(dir string) bool { return !counts(dir + "/") }))
	if err != nil {
		return err
	}
	for _, p := range slices.Concat(slices.Collect(maps.Keys(j.land)), j.Delete) {
		now, there := have[p]
		if !counts(p) || there && sum(now) == j.Mine[p] || !there && j.Mine[p] == "" {
			continue
		}
		if next, lands := j.land[p]; there != lands || now != next {
			return &stepError{code: "changed", err: fmt.Errorf("packs: %s changed since the owner said yes", p)}
		}
	}
	return nil
}

func (s *Service) doServer(ctx context.Context, r *db.Pack, j *job) error {
	if j.Served {
		return nil
	}
	err := s.untouched(ctx, j, ofServer)
	if err != nil {
		return err
	}
	switch j.Do {
	case doAdd:
		err = s.o.Server.Install(ctx, r.ID)
	case doUpdate:
		if err = s.keepBefore(ctx, r); err != nil {
			break
		}
		var b *before
		// A plan that was begun is in the files before it runs, so what stood there before is what counts.
		if b, err = s.earlier(ctx, r.ID); err == nil && (b == nil || !j.sameServer(b.mine)) {
			err = s.o.Server.Update(ctx, r.ID)
		}
	case doBack:
		err = s.o.Server.Back(ctx, r.ID)
	}
	switch {
	case errors.Is(err, ErrWaits):
		return &stepError{code: "server", asks: true, err: err}
	case err != nil:
		return &stepError{code: "server", err: err}
	}
	j.Served = true
	return s.note(ctx, r.ID, j)
}

func (j *job) sameServer(have map[string]string) bool {
	for p, text := range j.land {
		if ofServer(p) && have[p] != text {
			return false
		}
	}
	return true
}

// keepBefore keeps the state an update replaces, once.
func (s *Service) keepBefore(ctx context.Context, r *db.Pack) error {
	if b, err := s.earlier(ctx, r.ID); err != nil || b != nil && b.Row.Version == r.Version && b.Row.Digest == r.Digest {
		return err
	}
	base, err := s.base(ctx, r.ID)
	if err != nil {
		return err
	}
	mine, err := s.mine(ctx, folders(filesOf(r.ID, base)))
	if err != nil {
		return err
	}
	return s.keepAs(ctx, r, base, mine, nil)
}

func (s *Service) keepAs(ctx context.Context, r *db.Pack, base, mine, landed map[string]string) error {
	was := *r
	was.State, was.Step, was.Code = string(Added), "", ""
	return keep(ctx, s.o.Store.Q, r.ID, kindBefore, before{Row: was, Landed: landed}, base, mine)
}

func (s *Service) doLand(ctx context.Context, r *db.Pack, j *job) error {
	if !j.Landed {
		if err := s.untouched(ctx, j, func(p string) bool { return !ofServer(p) }); err != nil {
			return err
		}
		if j.Do == doUpdate {
			if err := s.keepBefore(ctx, r); err != nil {
				return err
			}
		}
		if j.Do == doAdd {
			broken, err := s.fails(ctx, code(j.land), takesOf(j.pack))
			if err != nil {
				return err
			}
			for what, why := range broken {
				return &stepError{code: "tests", err: fmt.Errorf("packs: %s fails: %s", what, why)}
			}
		}
		var replaced []string
		if j.Fresh {
			replaced = j.replaced()
		}
		if _, err := s.land(ctx, skills.PackLanding{
			Pack: r.ID, Message: fmt.Sprintf("%s: version %d of the pack", quoted(j.Header.Name), j.Header.Version), Files: code(j.land), Delete: slices.DeleteFunc(slices.Clone(j.Delete), ofServer),
			CanHash: j.CanHash, Fresh: j.Fresh, Replaced: replaced,
		}); err != nil {
			if _, ok := errors.AsType[*stepError](err); ok {
				return err
			}
			return &stepError{code: "land", err: err}
		}
		j.Landed = true
		if err := s.note(ctx, r.ID, j); err != nil {
			return err
		}
	}
	if len(j.Settings) == 0 || j.Do == doBack {
		return nil
	}
	by, err := s.settings(ctx, code(j.land))
	if err != nil {
		return err
	}
	for slug, list := range by {
		values := map[string]any{}
		for _, x := range list {
			if v, ok := j.Settings[x.Name]; ok {
				values[x.Name] = v
			}
		}
		if len(values) == 0 {
			continue
		}
		if err := s.o.Code.SetSettings(ctx, slug, values); err != nil {
			return &stepError{code: "settings", err: err}
		}
	}
	return nil
}

func quoted(name string) string { return "“" + name + "”" }
