package skills

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/errtext"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/workspace"
)

func NeedScope(need string) string {
	switch {
	case need == "devices" || need == "web" || need == "traffic" || strings.HasPrefix(need, "appdata:"):
		return "devices.read"
	case need == "devices.control" || need == "devices.shell" || need == "keyboard" || need == "camera" || strings.HasPrefix(need, "apps:"):
		return "devices.control"
	case need == "net":
		return "net.fetch"
	case strings.HasPrefix(need, DBReadNeed):
		return "data.read"
	case need == "db" || need == "kv" || need == "storage" || need == "artifacts":
		return "data.write"
	case need == "widgets":
		return "widgets.write"
	case need == needFilesRead || need == needFilesWrite:
		return need
	case need == "wallet.read":
		return "wallet.read"
	case need == "wallet":
		return "wallet.write"
	case need == "calendar.read" || need == "calendar.free":
		return "calendar.read"
	case need == "calendar.book":
		return "calendar.write"
	case need == "notify":
		return "inbox.write"
	case need == "ai":
		return "models.use"
	case need == "image":
		return ""
	case need == "mail":
		return "mail.read"
	case need == "mail.send":
		return "mail.write"
	case need == "sms":
		return "numbers.read"
	case need == "calls":
		return "numbers.read"
	case need == "sms.send":
		return "numbers.write"
	case need == "notifications":
		return "inbox.read"
	case need == "codes":
		return "codes.read"
	case strings.HasPrefix(need, "stash.otp:"):
		return "stash.read"
	case strings.HasPrefix(need, MCPNeed):
		return "never"
	}
	return "never"
}

func CallerFor(p auth.Principal) Caller {
	if p.Kind == "owner" {
		return Caller{Kind: "owner"}
	}
	return Caller{Kind: "token", ID: p.TokenID, Allow: func(need string) bool {
		sc := NeedScope(need)
		return (sc == "" || p.Holds(sc)) && (need != "notifications" || !p.Lite())
	}}
}

func OwnerOnly(ctx context.Context) error {
	if p, ok := api.PrincipalFrom(ctx); !ok || p.Kind != "owner" {
		return huma.Error403Forbidden("only the owner can do this")
	}
	return nil
}

func ErrToHTTP(err error) error {
	if he, ok := errors.AsType[*HiddenError](err); ok {
		status := http.StatusUnprocessableEntity
		return &ProblemsError{Title: http.StatusText(status), Status: status, Detail: errtext.Of(err), Problems: numbered(he.Problems)}
	}
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrNotFound), errors.Is(err, scripthost.ErrNotFound) && !errors.Is(err, scripthost.ErrScript):
		return huma.Error404NotFound("not found")
	case errors.Is(err, ErrAppMissing):
		return AppMissingHTTP(err)
	case errors.Is(err, scripthost.ErrUnavailable):
		return huma.Error503ServiceUnavailable(strings.TrimPrefix(err.Error(), "scripthost: "))
	case errors.Is(err, workspace.ErrEditing):
		return api.Coded(http.StatusConflict, "editing", strings.TrimPrefix(err.Error(), "workspace: "))
	case errors.Is(err, ErrStale):
		return huma.Error409Conflict(err.Error())
	case errors.Is(err, ErrVariantChanged):
		return huma.Error409Conflict(strings.TrimPrefix(err.Error(), "skills: "))
	case errors.Is(err, ErrPublished):
		return huma.Error409Conflict(strings.TrimPrefix(ErrPublished.Error(), "skills: "))
	case errors.Is(err, ErrChanged):
		return huma.Error409Conflict("the skill changed since it was shown; look at it again")
	case errors.Is(err, ErrUnconfirmed):
		return huma.Error409Conflict("this function pays; the owner has to confirm it first")
	case errors.Is(err, ErrNotApproved):
		return huma.Error409Conflict("the owner has not approved this version of the function")
	case errors.Is(err, ErrDenied):
		return huma.Error403Forbidden("token lacks a scope this function needs")
	case errors.Is(err, ErrInvalid), errors.Is(err, scripthost.ErrCompile), errors.Is(err, scripthost.ErrDescribe),
		errors.Is(err, scripthost.ErrBadPath), errors.Is(err, scripthost.ErrInvalid):
		return huma.Error422UnprocessableEntity(err.Error())
	case errors.Is(err, scripthost.ErrScript), errors.Is(err, scripthost.ErrCapability), errors.Is(err, scripthost.ErrMutates),
		errors.Is(err, scripthost.ErrTimeout), errors.Is(err, scripthost.ErrTooLarge), errors.Is(err, scripthost.ErrPending):
		return huma.Error422UnprocessableEntity(err.Error())
	}
	return api.Err(err)
}

// AppMissingHTTP is 409 app_missing: an app the function drives is not installed (not a script failure).
func AppMissingHTTP(err error) error {
	return api.Coded(http.StatusConflict, "app_missing", strings.TrimPrefix(err.Error(), "skills: "))
}

type File struct {
	Path    string `json:"path" maxLength:"200"`
	Content string `json:"content" maxLength:"524288"`
}

type FilesOut struct {
	TreeHash string `json:"treeHash"`
	Files    []File `json:"files"`
}

type slugIn struct {
	Slug string `path:"slug" maxLength:"64"`
}

func toFiles(in []File) scripthost.Files {
	out := scripthost.Files{}
	for _, f := range in {
		out[f.Path] = f.Content
	}
	return out
}

func fromFiles(in scripthost.Files) []File {
	out := make([]File, 0, len(in))
	for p, c := range in {
		out = append(out, File{Path: p, Content: c})
	}
	slices.SortFunc(out, func(a, b File) int { return strings.Compare(a.Path, b.Path) })
	return out
}

type CheckOut struct {
	Meta      Meta                `json:"meta"`
	Functions []scripthost.FnSpec `json:"functions"`
	Problems  []CodeProblem       `json:"problems"`
}

func Register(s *api.Server, svc *Service) {
	tags := []string{"Skills"}
	op := func(id, method, path, summary, scope string) huma.Operation {
		return api.Scoped(huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: tags}, scope)
	}
	api.Register(s, op("skills-list", http.MethodGet, "/api/v1/skills", "List skills with their functions and review state", "skills.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body []Skill }, error) {
			l, err := svc.List(ctx)
			return &struct{ Body []Skill }{Body: l}, ErrToHTTP(err)
		})
	api.Register(s, op("skills-get", http.MethodGet, "/api/v1/skills/{slug}", "One skill", "skills.read"),
		func(ctx context.Context, in *slugIn) (*struct{ Body Skill }, error) {
			sk, err := svc.Get(ctx, in.Slug)
			if err != nil {
				return nil, ErrToHTTP(err)
			}
			return &struct{ Body Skill }{Body: sk}, nil
		})
	api.Register(s, op("skills-files", http.MethodGet, "/api/v1/skills/{slug}/files", "The files of a skill at a revision", "skills.read"),
		func(ctx context.Context, in *struct {
			Slug string `path:"slug" maxLength:"64"`
			Rev  string `query:"rev" maxLength:"40"`
		},
		) (*struct{ Body FilesOut }, error) {
			files, tree, err := svc.FilesAt(ctx, in.Slug, in.Rev)
			if err != nil {
				return nil, ErrToHTTP(err)
			}
			return &struct{ Body FilesOut }{Body: FilesOut{TreeHash: tree, Files: fromFiles(files)}}, nil
		})
	api.Register(s, op("skills-check", http.MethodPost, "/api/v1/skills/{slug}/check", "Compile and describe files without saving", "skills.write"),
		func(ctx context.Context, in *struct {
			Slug string `path:"slug" maxLength:"64"`
			Body struct {
				Files []File `json:"files" maxItems:"64"`
			}
		},
		) (*struct{ Body CheckOut }, error) {
			files, err := svc.Repo().Compose("", toFiles(in.Body.Files))
			if err != nil {
				return nil, ErrToHTTP(err)
			}
			meta, fns, problems, err := svc.CheckProblemsFor(ctx, in.Slug, files)
			if err != nil {
				return nil, svc.problemsErr(ctx, files, err)
			}
			if fns == nil {
				fns = []scripthost.FnSpec{}
			}
			return &struct{ Body CheckOut }{Body: CheckOut{Meta: meta, Functions: fns, Problems: problems}}, nil
		})
	api.Register(s, op("skills-save", http.MethodPut, "/api/v1/skills/{slug}", "Save a skill as a new commit; changed functions need review again", "skills.write"),
		func(ctx context.Context, in *struct {
			Slug string `path:"slug" maxLength:"64"`
			Body struct {
				Files   []File `json:"files" maxItems:"64"`
				Message string `json:"message,omitempty" maxLength:"200"`
			}
		},
		) (*struct{ Body Skill }, error) {
			author := "Owner"
			if p, ok := api.PrincipalFrom(ctx); ok && p.Kind != "owner" {
				author = "Token " + p.TokenID
			}
			files := toFiles(in.Body.Files)
			c := callerOf(ctx)
			if err := svc.Hold(ctx, c, author, in.Slug); err != nil {
				return nil, ErrToHTTP(err)
			}
			sk, err := svc.Save(ctx, in.Slug, files, in.Body.Message, author)
			if err != nil {
				return nil, svc.problemsErr(ctx, files, err)
			}
			svc.Release(c, in.Slug)
			sk.Editing = nil
			return &struct{ Body Skill }{Body: sk}, nil
		})
	api.Register(s, op("skills-delete", http.MethodDelete, "/api/v1/skills/{slug}", "Delete an integration: the skill's folder (a commit), drafts, approvals, tasks, Wallet items, widgets, assets and data; runs and traces stay. dryRun answers what would go. A slug with only what a deleted skill left behind is accepted (owner only)", "skills.write"),
		func(ctx context.Context, in *struct {
			Slug   string `path:"slug" maxLength:"64"`
			DryRun bool   `query:"dryRun"`
		},
		) (*struct{ Body Footprint }, error) {
			if err := OwnerOnly(ctx); err != nil {
				return nil, err
			}
			f, err := svc.Footprint(ctx, in.Slug)
			if err != nil || in.DryRun {
				return &struct{ Body Footprint }{Body: f}, ErrToHTTP(err)
			}
			return &struct{ Body Footprint }{Body: f}, ErrToHTTP(svc.Delete(ctx, in.Slug, "Owner"))
		})
	type settingsOut struct{ Body []SkillSetting }
	api.Register(s, op("skills-settings", http.MethodGet, "/api/v1/skills/{slug}/settings", "What the owner can set for a skill, with the values in force", "data.read"),
		func(ctx context.Context, in *slugIn) (*settingsOut, error) {
			l, err := svc.Settings(ctx, in.Slug)
			if err != nil {
				return nil, ErrToHTTP(err)
			}
			return &settingsOut{Body: l}, nil
		})
	set := op("skills-settings-set", http.MethodPut, "/api/v1/skills/{slug}/settings", "Change the settings of a skill; neither its code nor an approval changes (owner only)", "data.write")
	set.MaxBodyBytes = 1 << 20
	api.Register(s, set,
		func(ctx context.Context, in *struct {
			Slug string `path:"slug" maxLength:"64"`
			Body struct {
				Values map[string]any `json:"values" maxProperties:"480" doc:"Settings by name; null takes one back to its default"`
			}
		},
		) (*settingsOut, error) {
			if err := OwnerOnly(ctx); err != nil {
				return nil, err
			}
			if err := svc.SetSettings(ctx, in.Slug, in.Body.Values); err != nil {
				return nil, ErrToHTTP(err)
			}
			l, err := svc.Settings(ctx, in.Slug)
			if err != nil {
				return nil, ErrToHTTP(err)
			}
			return &settingsOut{Body: l}, nil
		})
	api.Register(s, op("skills-resume", http.MethodPost, "/api/v1/skills/{slug}/resume", "Resume a skill held because its app came back with another signing key; the new key is trusted from now on (owner only)", "skills.write"),
		func(ctx context.Context, in *slugIn) (*struct{ Body Skill }, error) {
			if err := OwnerOnly(ctx); err != nil {
				return nil, err
			}
			sk, err := svc.Resume(ctx, in.Slug)
			if err != nil {
				return nil, ErrToHTTP(err)
			}
			return &struct{ Body Skill }{Body: sk}, nil
		})
	api.Register(s, op("skills-editing-take", http.MethodPost, "/api/v1/skills/{slug}/editing", "Take a skill over from whoever edits it; their draft stays (owner only)", "skills.write"),
		func(ctx context.Context, in *slugIn) (*struct{ Body Skill }, error) {
			if err := OwnerOnly(ctx); err != nil {
				return nil, err
			}
			sk, err := svc.TakeOver(ctx, in.Slug)
			if err != nil {
				return nil, ErrToHTTP(err)
			}
			return &struct{ Body Skill }{Body: sk}, nil
		})
	api.Register(s, op("skills-editing-end", http.MethodDelete, "/api/v1/skills/{slug}/editing", "End the editing of a skill, so its scheduled tasks run again (owner only)", "skills.write"),
		func(ctx context.Context, in *slugIn) (*struct{ Body Skill }, error) {
			if err := OwnerOnly(ctx); err != nil {
				return nil, err
			}
			sk, err := svc.EndEditing(ctx, in.Slug)
			if err != nil {
				return nil, ErrToHTTP(err)
			}
			return &struct{ Body Skill }{Body: sk}, nil
		})
	api.Register(s, op("skills-history", http.MethodGet, "/api/v1/skills/{slug}/history", "Commits that changed a skill, newest first", "skills.read"),
		func(ctx context.Context, in *struct {
			Slug  string `path:"slug" maxLength:"64"`
			Limit int    `query:"limit" minimum:"0" maximum:"200"`
		},
		) (*struct{ Body []Commit }, error) {
			h, err := svc.History(ctx, in.Slug, in.Limit)
			if err == nil {
				h, err = svc.MarkPushed(ctx, h)
			}
			return &struct{ Body []Commit }{Body: h}, ErrToHTTP(err)
		})
	api.Register(s, op("skills-diff", http.MethodGet, "/api/v1/skills/{slug}/diff", "What a commit changed in a skill", "skills.read"),
		func(ctx context.Context, in *struct {
			Slug string `path:"slug" maxLength:"64"`
			Rev  string `query:"rev" maxLength:"40"`
		},
		) (*struct{ Body []FileDiff }, error) {
			d, err := svc.Diff(ctx, in.Slug, in.Rev)
			return &struct{ Body []FileDiff }{Body: d}, ErrToHTTP(err)
		})
	api.Register(s, op("skills-revert", http.MethodPost, "/api/v1/skills/{slug}/revert", "Restore a skill as it was at a commit (a new commit)", "skills.write"),
		func(ctx context.Context, in *struct {
			Slug string `path:"slug" maxLength:"64"`
			Body struct {
				Rev string `json:"rev" maxLength:"40"`
			}
		},
		) (*struct{ Body Skill }, error) {
			if err := OwnerOnly(ctx); err != nil {
				return nil, err
			}
			files, _, err := svc.FilesAt(ctx, in.Slug, in.Body.Rev)
			if err != nil {
				return nil, ErrToHTTP(err)
			}
			sk, err := svc.Save(ctx, in.Slug, files, "Revert to "+in.Body.Rev, "Owner")
			if err != nil {
				return nil, ErrToHTTP(err)
			}
			return &struct{ Body Skill }{Body: sk}, nil
		})
	api.Register(s, op("skills-variants", http.MethodGet, "/api/v1/skills/{slug}/variants", "Variants of a widget module that agents proposed and wait for the owner to choose, as they were drawn from their fixture", "skills.read"),
		func(ctx context.Context, in *slugIn) (*struct{ Body []VariantSet }, error) {
			if err := OwnerOnly(ctx); err != nil {
				return nil, err
			}
			sets, err := svc.VariantSets(in.Slug)
			if err != nil {
				return nil, ErrToHTTP(err)
			}
			return &struct{ Body []VariantSet }{Body: sets}, nil
		})
	api.Register(s, op("skills-variant-choose", http.MethodPost, "/api/v1/skills/{slug}/variants/choose", "Choose one of the variants an agent proposed for a widget module, as it was shown: it becomes that agent's draft and the others are deleted; 409 when the variants or the agent's draft changed since (owner only)", "skills.write"),
		func(ctx context.Context, in *struct {
			Slug string `path:"slug" maxLength:"64"`
			Body struct {
				Actor  string `json:"actor" maxLength:"48" doc:"Who proposed the variants, as the card says"`
				N      int    `json:"n" minimum:"1" maximum:"3"`
				Commit string `json:"commit" pattern:"^[0-9a-f]{40}$" doc:"The variant as it was shown; 409 when the agent proposed others or changed its draft since"`
			}
		},
		) (*struct{ Body DraftRef }, error) {
			if err := OwnerOnly(ctx); err != nil {
				return nil, err
			}
			d, err := svc.ChooseVariant(Caller{Kind: "owner"}, in.Body.Actor, in.Slug, in.Body.N, in.Body.Commit)
			if err != nil {
				return nil, ErrToHTTP(err)
			}
			return &struct{ Body DraftRef }{Body: d}, nil
		})
	type approveIn struct {
		Slug string `path:"slug" maxLength:"64"`
		Body SkillsApproveRequest
	}
	api.Register(s, op("skills-approve", http.MethodPost, "/api/v1/skills/{slug}/approve", "Approve the named functions, all or none, as the review showed them; 422 when the check finds errors or a test or tape fails, 409 when anything in the review changed since (owner only)", "skills.write"),
		func(ctx context.Context, in *approveIn) (*struct{ Body Skill }, error) {
			if err := OwnerOnly(ctx); err != nil {
				return nil, err
			}
			sk, err := svc.Approve(ctx, in.Slug, in.Body.Functions, in.Body.Shown)
			if err != nil {
				return nil, ErrToHTTP(err)
			}
			return &struct{ Body Skill }{Body: sk}, nil
		})
	api.Register(s, op("skills-approve-anyway", http.MethodPost, "/api/v1/skills/{slug}/approve-anyway", "Approve the named functions although the check or the tests fail; the audit log keeps it (owner only)", "skills.write"),
		func(ctx context.Context, in *approveIn) (*struct{ Body Skill }, error) {
			if err := OwnerOnly(ctx); err != nil {
				return nil, err
			}
			sk, err := svc.ApproveAnyway(ctx, in.Slug, in.Body.Functions, in.Body.Shown)
			if err != nil {
				return nil, ErrToHTTP(err)
			}
			return &struct{ Body Skill }{Body: sk}, nil
		})
	api.Register(s, op("skills-revoke", http.MethodPost, "/api/v1/skills/{slug}/revoke", "Withdraw the approval of a function (owner only)", "skills.write"),
		func(ctx context.Context, in *struct {
			Slug string `path:"slug" maxLength:"64"`
			Body struct {
				Function string `json:"function,omitempty" maxLength:"64"`
			}
		},
		) (*struct{ Body Skill }, error) {
			if err := OwnerOnly(ctx); err != nil {
				return nil, err
			}
			sk, err := svc.Revoke(ctx, in.Slug, in.Body.Function)
			if err != nil {
				return nil, ErrToHTTP(err)
			}
			return &struct{ Body Skill }{Body: sk}, nil
		})
	api.Register(s, op("skills-test", http.MethodPost, "/api/v1/skills/{slug}/test", "Run a skill's tests against fakes and fixtures", "skills.write"),
		func(ctx context.Context, in *slugIn) (*struct{ Body TestRun }, error) {
			r, err := svc.Test(ctx, in.Slug)
			if err != nil {
				return nil, ErrToHTTP(err)
			}
			return &struct{ Body TestRun }{Body: r}, nil
		})
	registerDrafts(s, svc, op)
	api.Register(s, op("skills-types", http.MethodGet, "/api/v1/skills/types", "TypeScript declarations of the popcan module", "skills.read"),
		func(_ context.Context, _ *struct{}) (*struct{ Body string }, error) {
			return &struct{ Body string }{Body: Declarations}, nil
		})
	registerReview(s, svc, op)
}

type SkillsApproveRequest struct {
	Functions []string `json:"functions" minItems:"1" maxItems:"100" nullable:"false" doc:"The functions to approve; each must wait for approval"`
	Shown
}
