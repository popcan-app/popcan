package packs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/workspace"
)

// NoticeVersion goes up when the notice says something else than before. Its words are in the panel.
const NoticeVersion = 1

// SettingNotice keeps the version the owner agreed to.
const SettingNotice = "packs.notice"

const author = "Owner"

func asOwner() skills.Caller { return skills.Caller{Kind: "owner"} }

func (s *Service) Notice(ctx context.Context) (Notice, error) {
	return Notice{Version: NoticeVersion, Agreed: s.o.Agreed(ctx) == NoticeVersion}, nil
}

func (s *Service) Agree(ctx context.Context, version int) (Notice, error) {
	if !owner(ctx) {
		return Notice{}, ErrOwner
	}
	if version != NoticeVersion {
		return Notice{}, ErrChanged
	}
	if err := s.o.Agree(ctx, version); err != nil {
		return Notice{}, err
	}
	return s.Notice(ctx)
}

// mine are the files of the owner in some folders, without notes for agents and without what stands beside the setup of a
// server app: both survive every update and belong to no pack.
func (s *Service) mine(ctx context.Context, dirs []string) (map[string]string, error) {
	if len(dirs) == 0 {
		return map[string]string{}, nil
	}
	have, err := s.o.Workspace.Files(ctx, dirs)
	if err != nil {
		return nil, err
	}
	have = maps.Clone(have)
	maps.DeleteFunc(have, func(p, _ string) bool {
		if app, plan, ok := workspace.ServerFile(p); ok && plan && app != "" {
			return path.Base(p) == workspace.OverrideFile || path.Base(p) == workspace.AnswersFile
		}
		return workspace.Instructions(p)
	})
	return have, nil
}

func (s *Service) may(ctx context.Context) error {
	if !owner(ctx) {
		return ErrOwner
	}
	return nil
}

func (s *Service) working(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.runs[id] != nil
}

// agreed holds a yes against the card as it is now.
func (y Yes) agreed(x *seen) error {
	if y.Digest != x.view.Digest || y.CardHash != x.view.CardHash {
		return ErrChanged
	}
	return nil
}

func (s *Service) Add(ctx context.Context, source, pack string, y Yes) (View, error) {
	if err := s.may(ctx); err != nil {
		return View{}, err
	}
	if s.o.Agreed(ctx) != NoticeVersion {
		return View{}, ErrNotice
	}
	x, err := s.look(ctx, source, pack, nil)
	if err != nil {
		return View{}, err
	}
	switch {
	case x.row != nil:
		return View{}, ErrState
	case x.offered == nil:
		return View{}, ErrFits
	}
	if err := y.agreed(x); err != nil {
		return View{}, err
	}
	if x.view.OwnSkill && !y.Replace {
		return View{}, ErrOwnSkill
	}
	if x.view.OwnSkill && x.offered.Server != nil && s.o.Server != nil {
		if has, err := s.o.Server.Has(ctx, pack); err != nil || has {
			return View{}, errors.Join(ErrOwnSkill, err)
		}
	}
	if err := x.ready(y); err != nil {
		return View{}, err
	}
	return s.begin(ctx, x, y, doAdd)
}

func (s *Service) Update(ctx context.Context, source, pack string, y Yes) (View, error) {
	if err := s.may(ctx); err != nil {
		return View{}, err
	}
	x, err := s.look(ctx, source, pack, y.Choices)
	if err != nil {
		return View{}, err
	}
	switch {
	case x.row == nil:
		return View{}, ErrNotFound
	case x.job != nil:
		return View{}, ErrBusy
	case x.view.Waiting == 0:
		return View{}, ErrState
	}
	if x.card.open() {
		return View{}, ErrConflict
	}
	if err := y.agreed(x); err != nil {
		return View{}, err
	}
	if err := x.ready(y); err != nil {
		return View{}, err
	}
	return s.begin(ctx, x, y, doUpdate)
}

func (x *seen) ready(y Yes) error {
	switch {
	case x.view.Fits == fitsWithdrawn:
		return ErrStopped
	case x.view.Fits != "":
		return ErrFits
	case len(x.card.failing) > 0:
		return fmt.Errorf("%w: %s", ErrFailing, strings.Join(x.card.failing, "; "))
	}
	if lack := lacking(x.card.settings, y.Settings); len(lack) > 0 {
		return fmt.Errorf("%w: %s", ErrSettings, strings.Join(lack, ", "))
	}
	for name := range y.Settings {
		if !slices.ContainsFunc(x.view.Settings, func(k skills.SkillSetting) bool { return k.Name == name }) {
			return fmt.Errorf("%w: there is no setting %q", ErrInvalid, name)
		}
	}
	return nil
}

// begin keeps the yes with all it is about, then the steps go on without the request.
func (s *Service) begin(ctx context.Context, x *seen, y Yes, do string) (View, error) {
	p := x.offered
	j := &job{
		Do: do, Source: x.view.Source, SourceName: x.view.SourceName, Header: p.Header, Digest: p.Digest, CanHash: x.card.can.Hash,
		Delete: x.card.gone(code(x.offer.sides.mine)), Settings: y.Settings, Fresh: x.offer.fresh && x.view.OwnSkill, pack: texts(p.Files), land: x.card.files,
		Mine: sums(x.offer.sides.mine), Away: x.away,
	}
	for _, l := range x.card.can.Lines {
		if l.Kind == "slot" && !slices.Contains(j.Slots, l.What) {
			j.Slots = append(j.Slots, l.What)
		}
	}
	places, err := s.o.From.List(ctx)
	if err != nil {
		return View{}, err
	}
	for _, at := range places {
		if at.ID == j.Source {
			j.Commit = at.Commit
		}
	}
	if err := s.claim(p.ID); err != nil {
		return View{}, err
	}
	now := s.o.Now().Unix()
	head, err := json.Marshal(p.Header)
	if err == nil && do == doUpdate {
		err = s.anew(ctx, x)
	}
	if err == nil {
		err = s.o.Store.Tx(ctx, func(q *db.Queries) error {
			if do == doAdd {
				if err := q.PackWorkForget(ctx, p.ID); err != nil {
					return err
				}
				if err := q.PackPut(ctx, db.PackPutParams{
					ID: p.ID, Source: j.Source, SourceName: j.SourceName, Version: int64(p.Version), Digest: p.Digest, CommitHash: j.Commit,
					Header: string(head), BaseRef: p.ID, State: string(Adding), Step: stepApp, AddedAt: now, UpdatedAt: now,
				}); err != nil {
					return err
				}
			} else if _, err := q.PackStepSet(ctx, db.PackStepSetParams{State: string(Adding), Step: stepApp, UpdatedAt: now, ID: p.ID}); err != nil {
				return err
			}
			return keep(ctx, q, p.ID, kindWork, j, j.pack, j.land)
		})
	}
	s.release(p.ID)
	if err != nil {
		return View{}, err
	}
	s.start(p.ID)
	return s.Get(ctx, j.Source, p.ID, nil)
}

// anew brings the state an earlier try kept up to this yes. The file of the server app stays as kept: a try may have changed it.
func (s *Service) anew(ctx context.Context, x *seen) error {
	b, err := s.earlier(ctx, x.row.ID)
	if err != nil || b == nil || b.Row.Version != x.row.Version || b.Row.Digest != x.row.Digest {
		return err
	}
	have := code(x.offer.sides.mine)
	for p, text := range b.mine {
		if ofServer(p) {
			have[p] = text
		}
	}
	return s.keepAs(ctx, x.row, b.pack, have, nil)
}

func (s *Service) Step(ctx context.Context, source, pack string, in StepDo) (View, error) {
	if err := s.may(ctx); err != nil {
		return View{}, err
	}
	r, j, err := s.onIts(ctx, source, pack)
	if err != nil {
		return View{}, err
	}
	switch {
	case j == nil || r.Step != in.Name:
		return View{}, ErrState
	case s.working(pack):
		return View{}, ErrBusy
	}
	step := r.Step
	if in.Do == "skip" {
		if !slices.Contains([]string{stepKeys, stepSignin, stepFirst}, step) {
			return View{}, ErrState
		}
		j.Skipped = append(j.Skipped, step)
		if err := s.note(ctx, pack, j); err != nil {
			return View{}, err
		}
	}
	if _, err := s.o.Store.Q.PackStepSet(ctx, db.PackStepSetParams{State: string(Adding), Step: step, UpdatedAt: s.o.Now().Unix(), ID: pack}); err != nil {
		return View{}, err
	}
	s.start(pack)
	return s.Get(ctx, source, pack, nil)
}

func (s *Service) onIts(ctx context.Context, source, pack string) (*db.Pack, *job, error) {
	r, err := s.row(ctx, pack)
	if err != nil {
		return nil, nil, err
	}
	if r == nil || r.Source != source {
		return nil, nil, ErrNotFound
	}
	j, err := s.work(ctx, pack)
	return r, j, err
}

// Back undoes an update that stopped half way, or brings the files from before the last one.
func (s *Service) Back(ctx context.Context, source, pack string) (View, error) {
	if err := s.may(ctx); err != nil {
		return View{}, err
	}
	r, j, err := s.onIts(ctx, source, pack)
	if err != nil {
		return View{}, err
	}
	s.halt(pack)
	if j != nil && !j.Settled {
		if j.Landed, err = s.landed(ctx, j); err != nil {
			return View{}, err
		}
		if j.Do == doAdd && !j.Served && !j.Landed {
			return s.drop(ctx, r)
		}
		if j.Do == doAdd {
			return View{}, ErrState
		}
		if !j.Served && !j.Landed {
			if err := s.settle(ctx, pack, s.resting(ctx, r)); err != nil {
				return View{}, err
			}
			return s.Get(ctx, source, pack, nil)
		}
	}
	b, err := s.earlier(ctx, pack)
	if err != nil {
		return View{}, err
	}
	if b == nil {
		return View{}, ErrState
	}
	if s.withdrawal(ctx, b.Row.Source, pack, int(b.Row.Version)) != nil && b.Row.RunAnyway == 0 {
		return View{}, ErrStopped
	}
	have, err := s.mine(ctx, folders(b.mine, filesOf(pack, b.pack), code(landOf(j))))
	if err != nil {
		return View{}, err
	}
	if j == nil || j.Settled {
		base, err := s.base(ctx, pack)
		if err != nil {
			return View{}, err
		}
		if have, err = s.mine(ctx, folders(b.mine, filesOf(pack, base))); err != nil {
			return View{}, err
		}
	}
	hash, err := s.hashOf(ctx, code(b.mine))
	if err != nil {
		return View{}, err
	}
	next := &job{
		Do: doBack, Source: b.Row.Source, SourceName: b.Row.SourceName, Header: headerOf(b.Row), Digest: b.Row.Digest, Commit: b.Row.CommitHash, CanHash: hash,
		Delete: merged{files: b.mine}.gone(code(have)), pack: b.pack, land: b.mine,
		Served: j != nil && !j.Settled && !j.Served, Landed: j != nil && !j.Settled && !j.Landed,
	}
	if j != nil && j.Do == doBack && !j.Settled {
		next.Served, next.Landed = j.Served, j.Landed
	}
	if next.Away, err = s.away(ctx, pack, filesOf(pack, b.pack)); err != nil {
		return View{}, err
	}
	err = s.o.Store.Tx(ctx, func(q *db.Queries) error {
		if _, err := q.PackStepSet(ctx, db.PackStepSetParams{State: string(Adding), Step: stepServer, UpdatedAt: s.o.Now().Unix(), ID: pack}); err != nil {
			return err
		}
		return keep(ctx, q, pack, kindWork, next, next.pack, next.land)
	})
	if err != nil {
		return View{}, err
	}
	s.start(pack)
	return s.Get(ctx, source, pack, nil)
}

func landOf(j *job) map[string]string {
	if j == nil {
		return nil
	}
	return j.land
}

// landed says whether the code of a yes is on main, also when the server ended before that was noted.
func (s *Service) landed(ctx context.Context, j *job) (bool, error) {
	if j.Landed || j.Do == doBack {
		return j.Landed, nil
	}
	next, was := sums(code(j.land)), code(j.Mine)
	have, err := s.mine(ctx, folders(next, was))
	if err != nil {
		return false, err
	}
	return maps.Equal(sums(have), next) && !maps.Equal(was, next), nil
}

// replaced are the modules of a yes that had other files, or none, when it was given.
func (j *job) replaced() []string {
	was, next := map[string]map[string]string{}, map[string]map[string]string{}
	put := func(to map[string]map[string]string, p, sum string) {
		if to[folderOf(p)] == nil {
			to[folderOf(p)] = map[string]string{}
		}
		to[folderOf(p)][p] = sum
	}
	for p, sum := range j.Mine {
		put(was, p, sum)
	}
	for p, sum := range sums(code(j.land)) {
		put(next, p, sum)
	}
	files := map[string]string{}
	for p, text := range code(j.land) {
		if dir := folderOf(p); !maps.Equal(was[dir], next[dir]) {
			files[p] = text
		}
	}
	return slugs(files)
}

// drop forgets an add that did nothing yet.
func (s *Service) drop(ctx context.Context, r *db.Pack) (View, error) {
	if err := s.forget(ctx, r.ID); err != nil {
		return View{}, err
	}
	return s.freeOr(ctx, r)
}

func (s *Service) forget(ctx context.Context, id string) error {
	return s.o.Store.Tx(ctx, func(q *db.Queries) error {
		if err := q.PackWorkForget(ctx, id); err != nil {
			return err
		}
		_, err := q.PackDelete(ctx, id)
		return err
	})
}

// freeOr is the card of a pack that is not here any more, or its header alone when the source has it no longer.
func (s *Service) freeOr(ctx context.Context, r *db.Pack) (View, error) {
	v, err := s.Get(ctx, r.Source, r.ID, nil)
	if errors.Is(err, ErrNotFound) {
		h := headerOf(*r)
		return View{Source: r.Source, SourceName: r.SourceName, Header: h, Mark: markOf(r.Source, h), State: Free, Can: skills.Can{Lines: []skills.CanLine{}, Functions: []string{}}, Files: []string{}, Gone: true}, nil
	}
	return v, err
}

// Keep cuts the link to the source. The files stay as they are.
func (s *Service) Keep(ctx context.Context, source, pack string) (View, error) {
	if err := s.may(ctx); err != nil {
		return View{}, err
	}
	r, j, err := s.onIts(ctx, source, pack)
	if err != nil {
		return View{}, err
	}
	if j != nil && !j.Settled {
		return View{}, ErrBusy
	}
	s.halt(pack)
	if r.State == string(Stopped) {
		if err := s.pause(ctx, pack, j, ""); err != nil {
			return View{}, err
		}
	}
	if err := s.o.Code.SetPackBase(ctx, pack, nil); err != nil {
		return View{}, err
	}
	return s.drop(ctx, r)
}

// Anyway lets a pack go on that its source took back. It holds for this version.
func (s *Service) Anyway(ctx context.Context, source, pack string) (View, error) {
	if err := s.may(ctx); err != nil {
		return View{}, err
	}
	r, j, err := s.onIts(ctx, source, pack)
	if err != nil {
		return View{}, err
	}
	switch {
	case r.Stopped == "":
		return View{}, ErrState
	case s.working(pack):
		return View{}, ErrBusy
	}
	state := State(r.State)
	if state == Stopped {
		state = Added
	}
	if _, err := s.o.Store.Q.PackStoppedSet(ctx, db.PackStoppedSetParams{State: string(state), RunAnyway: 1, UpdatedAt: s.o.Now().Unix(), ID: pack}); err != nil {
		return View{}, err
	}
	if err := s.pause(ctx, pack, j, ""); err != nil {
		return View{}, err
	}
	return s.Get(ctx, source, pack, nil)
}

// Remove takes the files away with all that hangs on them. What the pack stored goes only when the owner says so.
func (s *Service) Remove(ctx context.Context, source, pack string, data bool) error {
	if err := s.may(ctx); err != nil {
		return err
	}
	r, j, err := s.onIts(ctx, source, pack)
	if err != nil {
		return err
	}
	s.halt(pack)
	if j != nil && !j.Settled {
		if j.Landed, err = s.landed(ctx, j); err != nil {
			return err
		}
	}
	base, err := s.base(ctx, pack)
	if err != nil {
		return err
	}
	dirs := folders(filesOf(pack, base))
	switch {
	case j == nil || j.Settled:
	case j.Do == doAdd && !j.Landed:
		// What stands there is still what stood there before.
		dirs = nil
	default:
		dirs = folders(filesOf(pack, base), j.land)
	}
	dirs = slices.DeleteFunc(dirs, ofServer)
	have := map[string]string{}
	if len(dirs) > 0 {
		if have, err = s.o.Workspace.Files(ctx, dirs); err != nil {
			return err
		}
	}
	gone := slugs(have)
	if len(have) > 0 {
		none := map[string]string{}
		hash, err := s.hashOf(ctx, none)
		if err != nil {
			return err
		}
		if _, err := s.land(ctx, skills.PackLanding{Pack: pack, Message: "Take away " + headerOf(*r).Name, Files: none, Delete: slices.Sorted(maps.Keys(have)), CanHash: hash}); err != nil {
			return err
		}
	}
	if data {
		for _, slug := range gone {
			if err := s.o.Code.Delete(ctx, slug, author); err != nil && !errors.Is(err, skills.ErrNotFound) {
				return err
			}
		}
	}
	if headerOf(*r).Server != nil && s.o.Server != nil {
		has, err := s.o.Server.Has(ctx, pack)
		if err != nil {
			return err
		}
		if has {
			if err := s.o.Server.Remove(ctx, pack, data); err != nil {
				return err
			}
		}
	}
	if j == nil || j.Settled || j.Do != doAdd || j.Landed {
		if err := s.o.Code.SetPackBase(ctx, pack, nil); err != nil {
			return err
		}
	}
	return s.forget(ctx, pack)
}

// runsNow are the modules on main that came with a pack, those of a yes that is not through yet too.
func (s *Service) runsNow(ctx context.Context, pack string, j *job) ([]string, error) {
	base, err := s.base(ctx, pack)
	if err != nil {
		return nil, err
	}
	out := slugs(filesOf(pack, base))
	if j != nil && j.Landed {
		out = append(out, slugs(code(j.land))...)
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

func (s *Service) pause(ctx context.Context, pack string, j *job, why string) error {
	of, err := s.runsNow(ctx, pack, j)
	if err != nil {
		return err
	}
	if len(of) > 0 {
		return s.o.Code.PausePack(ctx, of, why)
	}
	return nil
}

// Join opens a chat whose draft holds the merged files, with the versions of each conflict in its first message. For a step
// that failed it says what failed.
func (s *Service) Join(ctx context.Context, source, pack string) (Joined, error) {
	if err := s.may(ctx); err != nil {
		return Joined{}, err
	}
	if s.o.Chats == nil {
		return Joined{}, ErrNotBuilt
	}
	x, err := s.look(ctx, source, pack, nil)
	if err != nil {
		return Joined{}, err
	}
	if x.row == nil {
		return Joined{}, ErrState
	}
	if x.job != nil {
		if x.row.State != string(Failed) {
			return Joined{}, ErrState
		}
		chat, err := s.o.Chats.Begin(ctx, s.asksAboutStep(x))
		return Joined{Chat: chat}, err
	}
	ask := slices.ContainsFunc(x.view.Changes, func(c Change) bool { return slices.Contains(c.Offers, join) })
	if x.view.Waiting == 0 || !ask {
		return Joined{}, ErrState
	}
	o := x.offer
	chat, err := s.o.Chats.Begin(ctx, Joining{
		Title: "Join the changes of " + quoted(x.view.Header.Name), Text: joinText(x), Files: code(x.card.files), Gone: x.card.gone(code(o.sides.mine)),
	})
	if err != nil {
		return Joined{}, err
	}
	j := joining{Chat: chat, Digest: x.view.Digest, Mine: digest(o.sides.mine)}
	if err := keep(ctx, s.o.Store.Q, pack, kindJoin, j, nil, nil); err != nil {
		return Joined{}, err
	}
	return Joined{Chat: chat}, nil
}

// hashOf is what a landing of these files has to name. No files have one too, while a card without code asks no engine.
func (s *Service) hashOf(ctx context.Context, files map[string]string) (string, error) {
	can, _, err := s.o.Code.Can(ctx, files)
	return can.Hash, err
}

func (s *Service) land(ctx context.Context, l skills.PackLanding) (skills.PackLanded, error) {
	out, err := s.o.Code.LandPack(ctx, asOwner(), l)
	if err != nil {
		return out, err
	}
	for _, p := range out.Problems {
		if p.Severity == "error" {
			return out, &stepError{code: "code", err: fmt.Errorf("packs: %s:%d: %s", p.File, p.Line, p.Message)}
		}
	}
	if len(out.Failed) > 0 {
		return out, &stepError{code: "tests", err: fmt.Errorf("packs: these tests fail: %s", strings.Join(out.Failed, ", "))}
	}
	return out, nil
}

// PackOf is the installed pack a module came with.
func (s *Service) PackOf(ctx context.Context, slug string) (*db.Pack, error) {
	rows, err := s.o.Store.Q.PackList(ctx)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		base, err := s.base(ctx, r.ID)
		if err != nil {
			return nil, err
		}
		if slices.Contains(slugs(filesOf(r.ID, base)), slug) {
			return &r, nil
		}
	}
	return nil, nil
}

// Origin is what a review says about where a module came from.
func (s *Service) Origin(ctx context.Context, slug string) (skills.PackOrigin, bool) {
	r, err := s.PackOf(ctx, slug)
	if err != nil || r == nil {
		return skills.PackOrigin{}, false
	}
	h := headerOf(*r)
	return skills.PackOrigin{Pack: r.ID, SourceName: r.SourceName, Version: h.Version, Authors: append([]packfile.Author{}, h.Authors...)}, true
}
