package skills

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/popcan-app/popcan/internal/agentpolicy"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/textcap"
	"github.com/popcan-app/popcan/internal/workspace"
)

// ProgramReport is what the check of a program found out for its author and the owner.
type ProgramReport struct {
	Kind      string   `json:"kind" enum:"page"`
	Name      string   `json:"name"`
	Path      string   `json:"path"`
	Title     string   `json:"title"`
	Functions []string `json:"functions" doc:"The server functions strangers will be able to call"`
	Shared    []string `json:"shared" doc:"Names of values that the visitors' half and the server's half both hold: every visitor can read them"`
}

// ProgramKind checks, builds and keeps the programs of one kind (workspace.ProgramKind). It never runs as a skill does.
type ProgramKind interface {
	// Check builds a source without keeping it. Its problems name no file; the error says only that it could not be checked.
	Check(ctx context.Context, name, source string) (ProgramReport, []scripthost.Problem, error)
	// Keep builds and stores what main holds now, by name, and forgets the rest.
	Keep(ctx context.Context, main map[string]string) error
	// Files are what agents read about the kind, by their paths in .popcan/.
	Files() map[string]string
}

// SetPrograms is called once for each kind, before anything lands.
func (s *Service) SetPrograms(kind workspace.ProgramKind, k ProgramKind) {
	s.programs.mu.Lock()
	defer s.programs.mu.Unlock()
	if s.programs.kinds == nil {
		s.programs.kinds = map[workspace.ProgramKind]ProgramKind{}
	}
	s.programs.kinds[kind] = k
}

func (s *Service) programKinds() map[workspace.ProgramKind]ProgramKind {
	s.programs.mu.Lock()
	defer s.programs.mu.Unlock()
	return maps.Clone(s.programs.kinds)
}

// checkPrograms builds the programs a landing changes.
func (s *Service) checkPrograms(ctx context.Context, l Landing) ([]ProgramReport, []CodeProblem, error) {
	var changed []workspace.Program
	for _, p := range l.Paths {
		if pr, ok := workspace.ProgramAt(p); ok {
			changed = append(changed, pr)
		}
	}
	if len(changed) == 0 {
		return nil, nil, nil
	}
	now, err := s.repo.programs(l.To)
	if err != nil {
		return nil, nil, err
	}
	kinds, count := s.programKinds(), map[workspace.ProgramKind]int{}
	for p := range now {
		count[p.Kind]++
	}
	var reports []ProgramReport
	var found []scripthost.Problem
	for _, p := range changed {
		src, ok := now[p]
		if !ok {
			continue
		}
		if count[p.Kind] > workspace.MaxPrograms {
			found = append(found, scripthost.Problem{File: p.Path, Line: 1, Column: 1, Severity: scripthost.SeverityError, Message: "the workspace holds at most " + strconv.Itoa(workspace.MaxPrograms) + " of these"})
			continue
		}
		k := kinds[p.Kind]
		if k == nil {
			return nil, nil, fmt.Errorf("%w: nothing here builds %s", scripthost.ErrUnavailable, p.Path)
		}
		report, ps, err := k.Check(ctx, p.Name, src)
		if err != nil {
			return nil, nil, err
		}
		for _, pr := range ps {
			pr.File = p.Path
			found = append(found, pr)
		}
		if !slices.ContainsFunc(ps, func(pr scripthost.Problem) bool { return pr.Severity == scripthost.SeverityError }) {
			report.Kind, report.Name, report.Path = string(p.Kind), p.Name, p.Path
			reports = append(reports, report)
		}
	}
	return reports, numbered(found), nil
}

// withdrawn are the published pages a landing takes offline, because their files are gone after it.
func (s *Service) withdrawn(ctx context.Context, l Landing) ([]string, error) {
	var out []string
	for _, p := range l.Paths {
		pr, ok := workspace.ProgramAt(p)
		if !ok || pr.Kind != workspace.PublicPage {
			continue
		}
		if _, stays, err := s.repo.TreeText(l.To, p); err != nil {
			return nil, err
		} else if stays {
			continue
		}
		n, err := s.q.IsPublished(ctx, pr.Name)
		if err != nil {
			return nil, ErrStorage
		}
		if n > 0 {
			out = append(out, pr.Name)
		}
	}
	return out, nil
}

// unsaid are the pages that go offline and that no card named yet, because they were published after it.
func unsaid(offline, said []string) []string {
	return slices.DeleteFunc(slices.Clone(offline), func(n string) bool { return slices.Contains(said, n) })
}

func (s *Service) lastPublished(ctx context.Context, pages []string) (int64, error) {
	last := int64(0)
	for _, n := range pages {
		at, err := s.q.PublishedAt(ctx, n)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return 0, ErrStorage
		}
		last = max(last, at)
	}
	return last, nil
}

// PublicPages names published pages in what the owner and agents read about them.
func PublicPages(names []string) string {
	quoted := make([]string, len(names))
	for i, n := range names {
		quoted[i] = textcap.Quote(n, 80)
	}
	if len(names) == 1 {
		return "the public page " + quoted[0]
	}
	return "the public pages " + strings.Join(quoted, ", ")
}

func takesOffline(pages []string) string {
	if len(pages) == 1 {
		return "takes " + PublicPages(pages) + " offline and ends its links"
	}
	return "takes " + PublicPages(pages) + " offline and ends their links"
}

func (s *Service) deletes(ctx context.Context) agentpolicy.Level {
	if s.deps.Deletes == nil {
		return agentpolicy.AskOwner
	}
	return s.deps.Deletes(ctx)
}

// draftPrograms is checkPrograms for a draft that is saved already: what cannot be checked now is a warning.
func (s *Service) draftPrograms(ctx context.Context, l Landing) ([]ProgramReport, []CodeProblem, error) {
	reports, ps, err := s.checkPrograms(ctx, l)
	if !errors.Is(err, scripthost.ErrUnavailable) {
		return reports, ps, err
	}
	var out []scripthost.Problem
	for _, p := range l.Paths {
		if _, ok := workspace.ProgramAt(p); ok {
			out = append(out, scripthost.Problem{File: p, Line: 1, Column: 1, Severity: scripthost.SeverityWarning, Message: "It is saved but could not be checked: " + problemText(err)})
		}
	}
	return nil, numbered(out), nil
}

// SyncPrograms has every kind keep what main holds.
func (s *Service) SyncPrograms(ctx context.Context) error {
	s.programs.sync.Lock()
	defer s.programs.sync.Unlock()
	kinds := s.programKinds()
	if len(kinds) == 0 {
		return nil
	}
	all, err := s.repo.programs("")
	if err != nil {
		return err
	}
	var errs []error
	for kind, k := range kinds {
		main := map[string]string{}
		for p, src := range all {
			if p.Kind == kind {
				main[p.Name] = src
			}
		}
		errs = append(errs, k.Keep(ctx, main))
	}
	return errors.Join(errs...)
}

// landed runs what follows a change of main, with no lock held.
func (s *Service) landed(ctx context.Context, by Maker, accepted bool, paths []string) {
	s.tasksLanded(ctx, by, accepted, paths)
	s.serverLanded(ctx, paths)
	if !slices.ContainsFunc(paths, func(p string) bool { _, ok := workspace.ProgramAt(p); return ok }) {
		return
	}
	if err := s.SyncPrograms(context.WithoutCancel(ctx)); err != nil {
		s.repo.log.Warn("skills: a landed page is not built; it is tried again within the hour")
	}
}

// programs reads the programs of a whole tree, of main when it is empty.
func (r *Repo) programs(tree string) (map[workspace.Program]string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	read := r.main
	if tree != "" {
		read = func() (workspace.Tree, error) { return r.tree(plumbing.NewHash(tree)) }
	}
	t, err := read()
	if err != nil {
		return nil, err
	}
	out := map[workspace.Program]string{}
	for _, p := range t.Programs() {
		if out[p], err = r.blob(t[p.Path]); err != nil {
			return nil, err
		}
	}
	return out, nil
}
