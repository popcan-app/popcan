package skills

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

type artifactIn struct {
	Slug string `path:"slug" maxLength:"40"`
	ID   string `path:"id" maxLength:"64"`
}

func registerReview(s *api.Server, svc *Service, op func(id, method, path, summary, scope string) huma.Operation) {
	api.Register(s, op("skills-artifacts", http.MethodGet, "/api/v1/skills/{slug}/artifacts", "Artifacts a skill kept between runs; a token sees only those its own runs saved", "skills.read"),
		func(ctx context.Context, in *slugIn) (*struct{ Body []SkillArtifact }, error) {
			p, _ := api.PrincipalFrom(ctx)
			l, err := svc.ListArtifactsAs(ctx, p, in.Slug)
			if err != nil {
				return nil, ErrToHTTP(err)
			}
			return &struct{ Body []SkillArtifact }{Body: l}, nil
		})
	get := op("skills-artifact-get", http.MethodGet, "/api/v1/skills/{slug}/artifacts/{id}", "The content of one artifact (JSON, text or PNG)", "skills.read")
	get.Responses = map[string]*huma.Response{"200": {Description: "The artifact", Content: map[string]*huma.MediaType{
		"application/json": {}, "text/plain": {}, "image/png": {},
	}}}
	api.Register(s, get, func(ctx context.Context, in *artifactIn) (*huma.StreamResponse, error) {
		p, _ := api.PrincipalFrom(ctx)
		a, content, err := svc.GetArtifactAs(ctx, p, in.Slug, in.ID)
		if err != nil {
			return nil, ErrToHTTP(err)
		}
		return &huma.StreamResponse{Body: func(hc huma.Context) {
			hc.SetHeader("Content-Type", artifactContentType(a.Kind))
			hc.SetHeader("Content-Length", strconv.Itoa(len(content)))
			hc.SetHeader("Content-Disposition", `inline; filename="`+a.Name+`"`)
			hc.SetHeader("X-Content-Type-Options", "nosniff")
			hc.SetHeader("Content-Security-Policy", "default-src 'none'; sandbox")
			hc.SetHeader("Cache-Control", "no-store")
			hc.SetStatus(http.StatusOK)
			_, _ = hc.BodyWriter().Write(content)
		}}, nil
	})
	api.Register(s, op("skills-artifact-delete", http.MethodDelete, "/api/v1/skills/{slug}/artifacts/{id}", "Delete one artifact (owner only)", "skills.write"),
		func(ctx context.Context, in *artifactIn) (*struct{}, error) {
			if err := OwnerOnly(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, ErrToHTTP(svc.DeleteArtifact(ctx, in.Slug, in.ID))
		})
	api.Register(s, op("skills-review", http.MethodGet, "/api/v1/skills/{slug}/review", "What the functions waiting for approval would run and may do, against the last approval of each", "skills.read"),
		func(ctx context.Context, in *slugIn) (*struct{ Body SkillReview }, error) {
			rv, err := svc.Review(ctx, in.Slug)
			if err != nil {
				return nil, ErrToHTTP(err)
			}
			return &struct{ Body SkillReview }{Body: rv}, nil
		})
	api.Register(s, op("skills-reject", http.MethodPost, "/api/v1/skills/{slug}/reject", "Return a skill to the version its waiting functions were last approved in, as a new commit; 409 when there is none or the skill changed since the owner saw it (owner only)", "skills.write"),
		func(ctx context.Context, in *struct {
			Slug string `path:"slug" maxLength:"40"`
			Body struct {
				TreeHash string `json:"treeHash" minLength:"40" maxLength:"40" doc:"Tree hash of the version the owner saw"`
			}
		},
		) (*struct{ Body Skill }, error) {
			if err := OwnerOnly(ctx); err != nil {
				return nil, err
			}
			sk, err := svc.Reject(ctx, in.Slug, in.Body.TreeHash, "Owner")
			if errors.Is(err, ErrNoApproval) {
				return nil, huma.Error409Conflict("no approved version to return to: the waiting functions were never approved")
			}
			if err != nil {
				return nil, ErrToHTTP(err)
			}
			return &struct{ Body Skill }{Body: sk}, nil
		})
}
