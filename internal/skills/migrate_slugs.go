package skills

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	renamePlanned   = "planned"
	renameMoved     = "moved"
	renameDone      = "done"
	renameDuplicate = "duplicate"
)

var ErrRenaming = errors.New("skills: renaming skills after their apps is not finished")

var metaOpen = regexp.MustCompile(`export\s+const\s+meta\s*(?::[^=]+)?=\s*\{`)

// SetRenamer moves what other packages keep under a skill's slug on disk (agentdata).
func (s *Service) SetRenamer(f func(old, new string) error) { s.rename = f }

// withApp adds app to index.ts's meta when it has none, right after the opening brace.
func withApp(files map[string]string, pkg string) (map[string]string, bool) {
	src, ok := files["index.ts"]
	if !ok {
		return files, false
	}
	loc := metaOpen.FindStringIndex(src)
	if loc == nil {
		return files, false
	}
	out := maps.Clone(files)
	out["index.ts"] = src[:loc[1]] + " app: " + strconv.Quote(pkg) + "," + src[loc[1]:]
	return out, true
}

// FinishRenames carries out the renames migration 00276 planned in the database (DECISIONS 129):
// it moves each skill's folder to its app's name in one commit, adding meta.app when the code
// lacks it and the result describes with it, then its drafts and its data folder. Each step is
// recorded, so a run cut short repeats only what is left. Sync must wait until it succeeds, and
// until then saving, drafts, applies, deletes and runs answer ErrRenaming.
func (s *Service) FinishRenames(ctx context.Context) error {
	rows, err := s.waitingRenames(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, r := range rows {
		if err := s.finishRename(ctx, r); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", r.Old, err))
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("%w: %w", ErrRenaming, errors.Join(errs...))
	}
	s.renaming.Store(false)
	return nil
}

// waitingRenames lists the planned renames that are not done, and holds writes and runs while there are any.
func (s *Service) waitingRenames(ctx context.Context) ([]db.SkillRename, error) {
	rows, err := s.q.ListSkillRenames(ctx)
	if err != nil {
		s.renaming.Store(true)
		return nil, ErrStorage
	}
	rows = slices.DeleteFunc(rows, func(r db.SkillRename) bool { return r.State == renameDone })
	if len(rows) > 0 {
		s.renaming.Store(true)
	}
	return rows, nil
}

// HoldRenames makes writes and runs answer ErrRenaming from now on if FinishRenames has work to do.
func (s *Service) HoldRenames(ctx context.Context) error {
	_, err := s.waitingRenames(ctx)
	return err
}

// names is slug and the names its folder had before the renames (newest history first).
func (s *Service) names(ctx context.Context, slug string) []string {
	olds, err := s.q.SkillOldNames(ctx, sql.NullString{String: slug, Valid: true})
	if err != nil {
		return []string{slug}
	}
	return append([]string{slug}, olds...)
}

// History, FilesAt and Diff read a skill's git history under its current and earlier names, so
// versions from before it was renamed after its app stay reachable.
func (s *Service) History(ctx context.Context, slug string, limit int) ([]Commit, error) {
	return s.repo.HistoryOf(s.names(ctx, slug), limit)
}

func (s *Service) FilesAt(ctx context.Context, slug, rev string) (scripthost.Files, string, error) {
	return s.repo.FilesOf(s.names(ctx, slug), rev)
}

func (s *Service) Diff(ctx context.Context, slug, rev string) ([]FileDiff, error) {
	return s.repo.DiffOf(s.names(ctx, slug), rev)
}

func (s *Service) notRenaming() error {
	if s.renaming.Load() {
		return ErrRenaming
	}
	return nil
}

func (s *Service) note(ctx context.Context, title, body string) {
	if s.deps.Notify != nil {
		_ = s.deps.Notify(context.WithoutCancel(ctx), "Skills", title, body)
	}
}

func (s *Service) finishRename(ctx context.Context, r db.SkillRename) error {
	switch r.State {
	case renameDone:
		return nil
	case renameDuplicate:
		owner := AppSlug(r.Package)
		s.note(ctx, "Merge the skill "+r.Old+" by hand",
			fmt.Sprintf("%s drives %s, which already has the skill %s. A skill is named after its app now, so %s cannot run on its own name: move what you still need into %s, then delete %s.", r.Old, r.Package, owner, r.Old, owner, r.Old))
		return s.setRename(ctx, r.Old, renameDone)
	}
	if !r.New.Valid {
		return s.setRename(ctx, r.Old, renameDone)
	}
	newSlug := r.New.String
	if r.State == renamePlanned {
		if err := s.moveFolder(ctx, r.Old, newSlug, r.Package); err != nil {
			return err
		}
		if err := s.setRename(ctx, r.Old, renameMoved); err != nil {
			return err
		}
	}
	drafts, err := s.repo.Drafts(r.Old)
	if err != nil {
		return err
	}
	for _, d := range drafts {
		if err := s.repo.MoveDraft(d.Actor, r.Old, newSlug); err != nil {
			return err
		}
	}
	if s.rename != nil {
		if err := s.rename(r.Old, newSlug); err != nil {
			return err
		}
	}
	return s.setRename(ctx, r.Old, renameDone)
}

func (s *Service) setRename(ctx context.Context, old, state string) error {
	if err := s.q.SetSkillRenameState(ctx, db.SetSkillRenameStateParams{State: state, Old: old}); err != nil {
		return ErrStorage
	}
	return nil
}

func (s *Service) moveFolder(ctx context.Context, old, newSlug, pkg string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	files, oldTree, err := s.repo.Files(old, "")
	if errors.Is(err, ErrNotFound) {
		return s.retreeMoved(ctx, old, newSlug, pkg)
	}
	if err != nil {
		return err
	}
	edited, meta, ok, err := s.addApp(ctx, files, pkg)
	if err != nil {
		return err
	}
	if !ok && meta.App != pkg {
		defer s.note(ctx, "Set meta.app in "+newSlug,
			fmt.Sprintf("The skill %s was renamed %s after the app it drives, %s, but its meta could not be given app: %q automatically. Add it to export const meta in index.ts.", old, newSlug, pkg, pkg))
	}
	s.repo.SetApp(newSlug, pkg)
	if _, err := s.repo.Move(old, newSlug, edited, fmt.Sprintf("Rename %s to %s (%s)", old, newSlug, pkg), "Popcan"); err != nil {
		return err
	}
	_, newTree, err := s.repo.Files(newSlug, "")
	if err != nil {
		return err
	}
	return s.retree(ctx, newSlug, pkg, files, oldTree, newTree)
}

// addApp gives files meta.app = pkg when they describe without one and still describe with it.
// It fails only when the scripts could not run.
func (s *Service) addApp(ctx context.Context, files scripthost.Files, pkg string) (scripthost.Files, Meta, bool, error) {
	meta, _, err := s.describe(ctx, files)
	if err != nil || meta.App != "" {
		return files, meta, false, awayErr(err)
	}
	edited, ok := withApp(files, pkg)
	if !ok {
		return files, meta, false, nil
	}
	m, _, err := s.describe(ctx, edited)
	if err != nil || m.App != pkg {
		return files, meta, false, awayErr(err)
	}
	return edited, m, true, nil
}

// awayErr keeps only the error that says nothing about the code.
func awayErr(err error) error {
	if errors.Is(err, scripthost.ErrUnavailable) {
		return err
	}
	return nil
}

// retreeMoved finishes a rename whose move was committed but not followed by its retree (the
// process stopped in between): the old folder is read from the last commit that had it.
func (s *Service) retreeMoved(ctx context.Context, old, newSlug, pkg string) error {
	rev, err := s.repo.LastWith(old)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	files, oldTree, err := s.repo.Files(old, rev)
	if err != nil {
		return err
	}
	_, newTree, err := s.repo.Files(newSlug, "")
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.retree(ctx, newSlug, pkg, files, oldTree, newTree)
}

// retree carries approvals and self-applied changes from the old tree to the renamed one. Adding
// meta.app lets every function of the skill move to pkg, so an approval follows only when its
// function already reached pkg; the others wait for the owner's review of the new version.
func (s *Service) retree(ctx context.Context, slug, pkg string, oldFiles scripthost.Files, oldTree, newTree string) error {
	if newTree == oldTree {
		return nil
	}
	meta, fns, derr := s.describe(ctx, oldFiles)
	if err := awayErr(derr); err != nil {
		return err
	}
	if derr != nil {
		fns = nil
	}
	for _, f := range fns {
		if !slices.Contains(runApps(meta, f.Needs), pkg) {
			continue
		}
		if err := s.q.RetreeSkillApproval(ctx, db.RetreeSkillApprovalParams{NewTree: newTree, Slug: slug, Name: f.Name, OldTree: oldTree}); err != nil {
			return ErrStorage
		}
	}
	if err := s.q.RetreeSkillApplies(ctx, db.RetreeSkillAppliesParams{NewTree: newTree, Slug: slug, OldTree: oldTree}); err != nil {
		return ErrStorage
	}
	return nil
}

// withBoundApp gives a version from before the skill was renamed after its app the meta.app the
// rename gave its code, so restoring it passes the binding check.
func (s *Service) withBoundApp(ctx context.Context, slug string, files scripthost.Files) (scripthost.Files, bool, error) {
	b, ok := s.binding(ctx, slug)
	if !ok {
		return files, false, nil
	}
	edited, _, added, err := s.addApp(ctx, files, b.Package)
	return edited, added, err
}
