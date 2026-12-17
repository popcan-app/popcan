package skills

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

type DraftOut struct {
	Draft DraftRef   `json:"draft"`
	Files []File     `json:"files"`
	Diff  []FileDiff `json:"diff" doc:"Against the skill on main"`
}

func callerOf(ctx context.Context) Caller {
	p, _ := api.PrincipalFrom(ctx)
	return CallerFor(p)
}

func registerDrafts(s *api.Server, svc *Service, op func(id, method, path, summary, scope string) huma.Operation) {
	api.Register(s, op("skills-drafts", http.MethodGet, "/api/v1/skills/{slug}/drafts", "Drafts of a skill agents work on; a token sees only its own", "skills.read"),
		func(ctx context.Context, in *slugIn) (*struct{ Body []DraftRef }, error) {
			d, err := svc.Drafts(callerOf(ctx), in.Slug)
			return &struct{ Body []DraftRef }{Body: d}, ErrToHTTP(err)
		})
	api.Register(s, op("skills-draft", http.MethodGet, "/api/v1/skills/{slug}/drafts/{actor}", "One draft with its files and its difference from main", "skills.read"),
		func(ctx context.Context, in *struct {
			Slug  string `path:"slug" maxLength:"64"`
			Actor string `path:"actor" maxLength:"48"`
		},
		) (*struct{ Body DraftOut }, error) {
			c := callerOf(ctx)
			if !c.owner() && ActorOf(c) != in.Actor {
				return nil, huma.Error404NotFound("not found")
			}
			d, files, err := svc.Repo().Draft(in.Actor, in.Slug)
			if err != nil {
				return nil, ErrToHTTP(err)
			}
			own, _ := splitShared(files)
			diff, err := svc.DraftDiff(d)
			if err != nil {
				return nil, ErrToHTTP(err)
			}
			return &struct{ Body DraftOut }{Body: DraftOut{Draft: d, Files: fromFiles(own), Diff: diff}}, nil
		})
	api.Register(s, op("skills-applies", http.MethodGet, "/api/v1/skills-applies", "Changes agents applied on their own and drafts they proposed, newest first (owner only)", "skills.read"),
		func(ctx context.Context, in *struct {
			Slug  string `query:"slug" maxLength:"64"`
			Limit int    `query:"limit" minimum:"0" maximum:"200"`
		},
		) (*struct{ Body []SkillApply }, error) {
			if err := OwnerOnly(ctx); err != nil {
				return nil, err
			}
			l, err := svc.Applies(ctx, in.Slug, in.Limit)
			return &struct{ Body []SkillApply }{Body: l}, ErrToHTTP(err)
		})
	type idIn struct {
		ID string `path:"id" maxLength:"64"`
	}
	api.Register(s, op("skills-apply-revert", http.MethodPost, "/api/v1/skills-applies/{id}/revert", "Return the skill to the approved version a self-applied change replaced; 409 when the skill changed since (owner only)", "skills.write"),
		func(ctx context.Context, in *idIn) (*struct{ Body Skill }, error) {
			if err := OwnerOnly(ctx); err != nil {
				return nil, err
			}
			sk, err := svc.Revert(ctx, in.ID)
			return &struct{ Body Skill }{Body: sk}, ErrToHTTP(err)
		})
	api.Register(s, op("skills-apply-take", http.MethodPost, "/api/v1/skills-applies/{id}/take", "Put a proposed draft on main; its functions wait for the owner's review (owner only)", "skills.write"),
		func(ctx context.Context, in *idIn) (*struct{ Body Skill }, error) {
			if err := OwnerOnly(ctx); err != nil {
				return nil, err
			}
			sk, err := svc.TakeDraft(ctx, in.ID)
			return &struct{ Body Skill }{Body: sk}, ErrToHTTP(err)
		})
	api.Register(s, op("skills-apply-discard", http.MethodPost, "/api/v1/skills-applies/{id}/discard", "Discard a proposed draft (owner only)", "skills.write"),
		func(ctx context.Context, in *idIn) (*struct{}, error) {
			if err := OwnerOnly(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, ErrToHTTP(svc.DiscardProposal(ctx, in.ID))
		})
}
