package skills

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/workspace"
)

// ErrNotOffered is code out of a backup that does not pass the checks of a draft now, so the owner cannot be asked about it.
var ErrNotOffered = errors.New("skills: the code from the backup does not pass the checks")

const (
	restoredKind   = "backup"
	restoredReason = "comes out of a backup"
	restoredAuthor = "Backups"
)

func restoredCaller(work string) Caller { return Caller{Kind: restoredKind, ID: work} }

// OfferSkill asks the owner about the code of a skill out of a backup. files are those of its folder, and under
// ../../shared/ those of shared/ it loads, which come back only where they are gone. Code that is in use already is no question.
func (s *Service) OfferSkill(ctx context.Context, work, slug string, files map[string]string) error {
	own, shared := splitShared(maps.Clone(files))
	now, _, err := s.repo.Files(slug, "")
	if err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}
	if maps.Equal(now, own) {
		return nil
	}
	c := restoredCaller(work)
	if err := s.offerShared(ctx, c, shared); err != nil {
		return err
	}
	var changes []FileChange
	for _, p := range slices.Sorted(maps.Keys(own)) {
		if text := own[p]; now[p] != text || now == nil {
			changes = append(changes, FileChange{Path: p, Content: &text})
		}
	}
	for _, p := range slices.Sorted(maps.Keys(now)) {
		if _, stays := own[p]; !stays {
			changes = append(changes, FileChange{Path: p, Delete: true})
		}
	}
	_, problems, err := s.SaveDraft(ctx, c, restoredAuthor, slug, changes, true, "Bring "+slug+" back from a backup")
	if err != nil {
		return err
	}
	res, err := ApplyResult{}, error(nil)
	if !slices.ContainsFunc(problems, func(p CodeProblem) bool { return p.Severity == scripthost.SeverityError }) {
		res, err = s.ApplyDraft(ctx, c, restoredAuthor, slug, "")
	}
	return s.offered(ctx, work, res, err)
}

func (s *Service) offerShared(ctx context.Context, c Caller, shared map[string]string) error {
	v, err := s.repo.View("")
	if err != nil {
		return err
	}
	var changes []FileChange
	for _, p := range slices.Sorted(maps.Keys(shared)) {
		at := workspace.Shared + "/" + strings.TrimPrefix(p, workspace.SharedUp)
		if _, there := v.Files[at]; !there {
			text := shared[p]
			changes = append(changes, FileChange{Path: at, Content: &text})
		}
	}
	if len(changes) == 0 {
		return nil
	}
	_, err = s.EditWorkspace(ctx, c, restoredAuthor, changes, true, "Bring shared code back from a backup")
	return err
}

// OfferPage is OfferSkill for a page for visitors.
func (s *Service) OfferPage(ctx context.Context, work, name, source string) error {
	c, at := restoredCaller(work), workspace.Public+"/"+name+"/"+workspace.WidgetEntry
	if now, err := s.WorkspaceRead(ctx, c, at, true); err == nil && now == source {
		return nil
	}
	if _, err := s.EditWorkspace(ctx, c, restoredAuthor, []FileChange{{Path: at, Content: &source}}, true, "Bring the page "+name+" back from a backup"); err != nil {
		return err
	}
	res, err := s.ApplyWorkspace(ctx, c, restoredAuthor, "")
	return s.offered(ctx, work, res, err)
}

// Pages are the names of the pages for visitors.
func (s *Service) Pages() ([]string, error) {
	v, err := s.repo.View("")
	if err != nil {
		return nil, err
	}
	var out []string
	for _, p := range v.Files.Programs() {
		if p.Kind == workspace.PublicPage {
			out = append(out, p.Name)
		}
	}
	return out, nil
}

func (s *Service) offered(ctx context.Context, work string, res ApplyResult, err error) error {
	if err == nil && res.Review {
		return nil
	}
	if err == nil {
		err = fmt.Errorf("%w: %s", ErrNotOffered, strings.Join(res.Reasons, "; "))
	}
	return errors.Join(err, s.Unoffer(context.WithoutCancel(ctx), work))
}

// Unoffer takes back what was offered and the owner did not answer yet. Code they accepted stays.
func (s *Service) Unoffer(ctx context.Context, work string) error {
	c := restoredCaller(work)
	all, err := s.q.ListSkillApplies(ctx, db.ListSkillAppliesParams{Lim: MaxApplies})
	if err != nil {
		return ErrStorage
	}
	for _, a := range all {
		if a.Status == ApplyPending && a.Actor == ActorOf(c) {
			if err := s.DiscardProposal(ctx, a.ID); err != nil && !errors.Is(err, ErrNotFound) {
				return err
			}
		}
	}
	if err := s.DiscardWorkspace(c); !errors.Is(err, ErrNotFound) {
		return err
	}
	return nil
}
