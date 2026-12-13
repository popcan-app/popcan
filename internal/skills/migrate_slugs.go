package skills

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"strconv"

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

// FinishRenames carries out the renames migration 00276 planned in the database (DECISIONS 125):
// it moves each skill's folder to its app's name in one commit, adding meta.app when the code
// lacks it and the result describes with it, then its drafts and its data folder. Each step is
// recorded, so a run cut short repeats only what is left. Sync must wait until it succeeds.
func (s *Service) FinishRenames(ctx context.Context) error {
	rows, err := s.q.ListSkillRenames(ctx)
	if err != nil {
		return ErrStorage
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
		return nil
	}
	if err != nil {
		return err
	}
	meta, _, derr := s.describe(ctx, files)
	if derr == nil && meta.App == "" {
		if edited, ok := withApp(files, pkg); ok {
			if m, _, err := s.describe(ctx, edited); err == nil && m.App == pkg {
				files = edited
				meta = m
			}
		}
	}
	if meta.App != pkg {
		defer s.note(ctx, "Set meta.app in "+newSlug,
			fmt.Sprintf("The skill %s was renamed %s after the app it drives, %s, but its meta could not be given app: %q automatically. Add it to export const meta in index.ts.", old, newSlug, pkg, pkg))
	}
	if _, err := s.repo.Move(old, newSlug, files, fmt.Sprintf("Rename %s to %s (%s)", old, newSlug, pkg), "Popcan"); err != nil {
		return err
	}
	_, newTree, err := s.repo.Files(newSlug, "")
	if err != nil {
		return err
	}
	if newTree != oldTree {
		if err := s.q.RetreeSkillApprovals(ctx, db.RetreeSkillApprovalsParams{NewTree: newTree, Slug: newSlug, OldTree: oldTree}); err != nil {
			return ErrStorage
		}
	}
	return nil
}
