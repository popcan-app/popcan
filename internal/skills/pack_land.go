package skills

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/popcan-app/popcan/internal/agentdata"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/workspace"
)

// PackBase is the whole untouched pack of the installed version by its path in the pack's folder.
func (s *Service) PackBase(_ context.Context, pack string) (map[string]string, error) {
	return s.repo.PackBase(pack)
}

func (s *Service) SetPackBase(_ context.Context, pack string, files map[string]string) error {
	return s.repo.SetPackBase(pack, files)
}

// LandPack puts the skills of a pack on main in one commit and approves exactly the functions the owner read about in
// Can. What the check or the tests find is told and changes nothing. It is for the owner only.
func (s *Service) LandPack(ctx context.Context, c Caller, l PackLanding) (PackLanded, error) {
	if !c.owner() {
		return PackLanded{}, ErrDenied
	}
	if len(l.Files)+len(l.Delete) == 0 {
		return PackLanded{}, ErrInvalid
	}
	var out PackLanded
	err := landing(func() (err error) {
		out, err = s.tryPack(ctx, l)
		return err
	})
	return out, err
}

func (s *Service) tryPack(ctx context.Context, p PackLanding) (PackLanded, error) {
	l, err := s.repo.PackLanding(p.Files, p.Delete)
	if err != nil {
		return PackLanded{}, err
	}
	own, pages := packModules(p.Files)
	slugs := []string{}
	for m := range own {
		slugs = append(slugs, m.Slug)
	}
	all, err := s.landedModules(ctx, l, slugs...)
	if err != nil {
		return PackLanded{}, err
	}
	var mods, gone []landedModule
	for _, m := range all {
		if m.To == "" {
			gone = append(gone, m)
		} else {
			mods = append(mods, m)
		}
	}
	if len(mods) != len(own) {
		return PackLanded{}, fmt.Errorf("%w: every skill of a pack needs its %s, and the pack changes no other skill", ErrInvalid, workspace.Entry)
	}
	var res ApplyResult
	if err := s.checkLanding(ctx, l, mods, false, &res); err != nil {
		return PackLanded{}, err
	}
	if len(res.Reasons) > 0 {
		return PackLanded{Problems: res.Problems, Failed: res.Failed}, nil
	}
	read := make([]canModule, len(mods))
	for i, m := range mods {
		read[i] = canModule{slug: m.Slug, meta: m.meta, fns: m.fns}
	}
	if canOf(read, pages).Hash != p.CanHash {
		return PackLanded{}, ErrChanged
	}
	if l, err = s.place(l, mods); err != nil {
		return PackLanded{}, err
	}
	defer s.declaredChanged(ctx)
	commit, err := s.putPack(ctx, l, mods, gone, p)
	if err != nil {
		return PackLanded{}, err
	}
	s.outdate(ctx, slices.Clone(l.Paths), slugsOf(all))
	s.landed(ctx, Maker{}, true, l.Paths)
	return PackLanded{Commit: commit}, nil
}

func (s *Service) putPack(ctx context.Context, l Landing, mods, gone []landedModule, p PackLanding) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var fresh []landedModule
	if p.Fresh {
		fresh = slices.DeleteFunc(slices.Clone(mods), func(m landedModule) bool { return m.From == m.To })
	}
	back, err := s.setAside(fresh)
	if err != nil {
		return "", err
	}
	if err := s.put(ctx, l, mods, p.Message, "Owner"); err != nil {
		return "", errors.Join(err, back())
	}
	left := fresh
	if p.Fresh {
		left = slices.DeleteFunc(slices.Clone(mods), func(m landedModule) bool { return m.From == m.To && !slices.Contains(p.Replaced, m.Slug) })
	}
	for _, m := range left {
		if err := s.arts.DeleteAll(ctx, m.Slug); err != nil {
			return "", err
		}
		if err := s.q.DeleteSkillApprovals(ctx, m.Slug); err != nil {
			return "", ErrStorage
		}
		if err := s.q.SkillSettingsForget(ctx, m.Slug); err != nil {
			return "", ErrStorage
		}
	}
	for _, m := range mods {
		names := []string{}
		for _, f := range m.fns {
			names = append(names, f.Name)
		}
		hosts, _ := json.Marshal(m.meta.Hosts)
		list, _ := json.Marshal(names)
		if err := s.q.ApproveSkillFunctions(ctx, db.ApproveSkillFunctionsParams{Slug: m.Slug, Names: string(list), TreeHash: m.To, Hosts: string(hosts), ApprovedAt: s.now().Unix(), Declared: m.meta.declared().Encode()}); err != nil {
			return "", ErrStorage
		}
		s.codeMoved(m.Slug)
	}
	for _, m := range gone {
		s.orphan(ctx, m.Slug)
		s.leases.End(m.Slug, "")
		if err := s.purge(ctx, m.Slug); err != nil {
			return "", err
		}
	}
	return s.repo.MainCommit()
}

// setAside gives the data the skills find under their names to names nothing uses, where the owner can look at it and
// delete it. The answer takes that back.
func (s *Service) setAside(mods []landedModule) (back func() error, err error) {
	var undo []func() error
	back = func() error {
		var errs []error
		for _, f := range slices.Backward(undo) {
			errs = append(errs, f())
		}
		undo = nil
		return errors.Join(errs...)
	}
	for _, m := range mods {
		to, err := s.asideName(m.Slug)
		if err != nil {
			return nil, errors.Join(err, back())
		}
		if s.deps.Data != nil {
			move := func(from, to string) error {
				return s.deps.Data.Rename(agentdata.Owner{Kind: "skill", ID: from}, agentdata.Owner{Kind: "skill", ID: to})
			}
			if err := move(m.Slug, to); err != nil {
				return nil, errors.Join(ErrStorage, back())
			}
			undo = append(undo, func() error { return move(to, m.Slug) })
		}
		if s.deps.Storage != nil {
			if err := s.deps.Storage.Rename(m.Slug, to); err != nil {
				return nil, errors.Join(ErrStorage, back())
			}
			undo = append(undo, func() error { return s.deps.Storage.Rename(to, m.Slug) })
		}
	}
	return back, nil
}

func (s *Service) asideName(slug string) (string, error) {
	slugs, err := s.repo.Slugs()
	if err != nil {
		return "", err
	}
	for n := 1; n < 100; n++ {
		end := "-before"
		if n > 1 {
			end = fmt.Sprintf("-before-%d", n)
		}
		name := slug[:min(len(slug), 64-len(end))] + end
		if slices.Contains(slugs, name) {
			continue
		}
		var size int64
		if s.deps.Data != nil {
			if size, err = s.deps.Data.Size(agentdata.Owner{Kind: "skill", ID: name}); err != nil {
				return "", ErrStorage
			}
		}
		if s.deps.Storage != nil && size == 0 {
			if size, err = s.deps.Storage.Size(name); err != nil {
				return "", ErrStorage
			}
		}
		if size == 0 {
			return name, nil
		}
	}
	return "", fmt.Errorf("%w: the data of %s was set aside too often; delete some of it", ErrInvalid, slug)
}

// Can says what the skills of files, by their paths in the workspace, can do, from their code alone. Code that cannot be
// read answers with its problems and an error.
func (s *Service) Can(ctx context.Context, files map[string]string) (Can, []CodeProblem, error) {
	all, pages := packModules(files)
	var mods []canModule
	for _, m := range sortedModules(all) {
		meta, fns, err := s.Check(ctx, all[m])
		if errors.Is(err, scripthost.ErrUnavailable) || ctx.Err() != nil {
			return Can{}, nil, errors.Join(err, ctx.Err())
		}
		if err != nil {
			return Can{}, at(m.Dir(), s.Problems(ctx, all[m], err), false), fmt.Errorf("%w: %s: %w", ErrInvalid, m.Dir(), err)
		}
		mods = append(mods, canModule{slug: m.Slug, meta: meta, fns: fns})
	}
	return canOf(mods, pages), nil, nil
}
