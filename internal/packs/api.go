package packs

import (
	"context"
	"net/http"
	"reflect"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/packs/sources"
	"github.com/popcan-app/popcan/internal/takes"
)

const (
	ScopeRead = "packs.read"
	// ScopeWrite puts a card before the owner. Nothing but their own session says yes.
	ScopeWrite = "packs.write"
)

type Query struct {
	Query string `query:"query" maxLength:"200" doc:"An app, a site or a word"`
	Kind  string `query:"kind" enum:"phone,server,other"`
	App   string `query:"app" maxLength:"255" doc:"The package of a phone app or the name of a server app"`
}

type Notice struct {
	Version int  `json:"version"`
	Agreed  bool `json:"agreed"`
}

type StepDo struct {
	Name string `json:"name" enum:"app,signer,settings,keys,land,server,signin,first,done"`
	Do   string `json:"do" enum:"again,skip"`
}

type Joined struct {
	Chat string `json:"chat"`
}

// Operations is what the routes stand on.
type Operations interface {
	List(ctx context.Context, q Query) ([]Row, error)
	Get(ctx context.Context, source, pack string, choices map[string]string) (View, error)
	File(ctx context.Context, source, pack, path, of string) ([]byte, error)
	Icon(ctx context.Context, source, pack string) ([]byte, error)
	Add(ctx context.Context, source, pack string, y Yes) (View, error)
	Update(ctx context.Context, source, pack string, y Yes) (View, error)
	Step(ctx context.Context, source, pack string, in StepDo) (View, error)
	Join(ctx context.Context, source, pack string) (Joined, error)
	Back(ctx context.Context, source, pack string) (View, error)
	Keep(ctx context.Context, source, pack string) (View, error)
	Anyway(ctx context.Context, source, pack string) (View, error)
	Remove(ctx context.Context, source, pack string, data bool) error
	Notice(ctx context.Context) (Notice, error)
	Agree(ctx context.Context, version int) (Notice, error)
}

// Places are the sources, as the routes need them.
type Places interface {
	List(ctx context.Context) ([]sources.Source, error)
	Add(ctx context.Context, in sources.Add) (sources.Source, error)
	SetOff(ctx context.Context, id string, off bool) error
	AcceptHost(ctx context.Context, id string) error
	Delete(ctx context.Context, id string) error
	Look(ctx context.Context, id string) (sources.Source, error)
	SetFork(ctx context.Context, source, at, login string) (sources.Fork, error)
	Fork(ctx context.Context, source string) (sources.Fork, error)
	AcceptForkHost(ctx context.Context, source string) error
}

type (
	body[T any] struct{ Body T }
	none        struct{}
	packPath    struct {
		Source string `path:"source" maxLength:"40"`
		Pack   string `path:"pack" maxLength:"64"`
	}
	idPath struct {
		ID string `path:"id" maxLength:"40"`
	}
	picture struct {
		ContentType  string `header:"Content-Type"`
		CacheControl string `header:"Cache-Control"`
		Body         []byte
	}
	zipped struct {
		ContentType string `header:"Content-Type"`
		Disposition string `header:"Content-Disposition"`
		Body        []byte
	}
)

func answer[T any](v T, err error) (*body[T], error) {
	if err != nil {
		return nil, errHTTP(err)
	}
	return &body[T]{v}, nil
}

func holds(op huma.Operation, kinds ...string) huma.Operation {
	ok := &huma.Response{Description: "OK", Content: map[string]*huma.MediaType{}}
	for _, k := range kinds {
		ok.Content[k] = &huma.MediaType{}
	}
	op.Responses = map[string]*huma.Response{"200": ok}
	return op
}

func Register(s *api.Server, svc Operations, places Places, sharing Sharing) {
	for _, of := range []reflect.Type{reflect.TypeFor[View](), reflect.TypeFor[packfile.Header](), reflect.TypeFor[sources.Source](), reflect.TypeFor[takes.Find]()} {
		s.PrefixSchemas(of.PkgPath(), "Pack")
	}
	read := func(id, path, summary string) huma.Operation {
		return api.Scoped(huma.Operation{OperationID: id, Method: http.MethodGet, Path: "/api/v1/packs" + path, Summary: summary, Tags: []string{"Packs"}}, ScopeRead)
	}
	own := func(id, method, path, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: "/api/v1/packs" + path, Summary: summary + " (owner only)", Tags: []string{"Packs"}}
	}

	api.Register(s, read("packs-list", "", "The packs of every source with what is installed, the newest version of each"),
		func(ctx context.Context, in *Query) (*body[[]Row], error) { return answer(svc.List(ctx, *in)) })
	api.Register(s, read("packs-get", "/{source}/{pack}", "One pack: its card with what it can do, its steps, settings and changes"),
		func(ctx context.Context, in *packPath) (*body[View], error) {
			return answer(svc.Get(ctx, in.Source, in.Pack, nil))
		})
	api.Register(s, own("packs-choose", http.MethodPost, "/{source}/{pack}/card", "The card of an update with these answers to its conflicts. Nothing is kept; its cardHash is the one to say yes to"),
		func(ctx context.Context, in *struct {
			packPath
			Body struct {
				Choices map[string]string `json:"choices" doc:"By path: mine, new or joined"`
			}
		},
		) (*body[View], error) {
			return answer(svc.Get(ctx, in.Source, in.Pack, in.Body.Choices))
		})
	api.Register(s, holds(read("packs-file", "/{source}/{pack}/file", "One text file of a pack"), "text/plain"),
		func(ctx context.Context, in *struct {
			packPath
			Path string `query:"path" required:"true" maxLength:"300"`
			Of   string `query:"of" enum:"new,mine,base" default:"new" doc:"The version of the source, the owner's file, or that file as it was installed"`
		},
		) (*picture, error) {
			b, err := svc.File(ctx, in.Source, in.Pack, in.Path, in.Of)
			if err != nil {
				return nil, errHTTP(err)
			}
			return &picture{ContentType: "text/plain; charset=utf-8", CacheControl: "no-store", Body: s.Masked(ctx, b)}, nil
		})
	api.Register(s, holds(read("packs-icon", "/{source}/{pack}/icon", "The icon of a pack, drawn anew by this server"), "image/png"),
		func(ctx context.Context, in *packPath) (*picture, error) {
			b, err := svc.Icon(ctx, in.Source, in.Pack)
			if err != nil {
				return nil, errHTTP(err)
			}
			return &picture{ContentType: "image/png", CacheControl: "private, max-age=3600", Body: b}, nil
		})
	for _, x := range []struct {
		id, path, summary string
		do                func(ctx context.Context, source, pack string, y Yes) (View, error)
	}{
		{"packs-add", "/add", "Add a pack as its card showed it; 409 changed when the card is another one now", svc.Add},
		{"packs-update", "/update", "Update a pack as its card showed it, with an answer to each conflict", svc.Update},
	} {
		api.Register(s, own(x.id, http.MethodPost, "/{source}/{pack}"+x.path, x.summary),
			func(ctx context.Context, in *struct {
				packPath
				Body Yes
			},
			) (*body[View], error) {
				return answer(x.do(ctx, in.Source, in.Pack, in.Body))
			})
	}
	api.Register(s, own("packs-step", http.MethodPost, "/{source}/{pack}/step", "Try a step again or leave it out"),
		func(ctx context.Context, in *struct {
			packPath
			Body StepDo
		},
		) (*body[View], error) {
			return answer(svc.Step(ctx, in.Source, in.Pack, in.Body))
		})
	api.Register(s, own("packs-join", http.MethodPost, "/{source}/{pack}/join", "Let an agent join the two versions of each conflict, or look at the step that failed: a chat whose draft holds the files"),
		func(ctx context.Context, in *packPath) (*body[Joined], error) {
			return answer(svc.Join(ctx, in.Source, in.Pack))
		})
	for _, x := range []struct {
		id, path, summary string
		do                func(ctx context.Context, source, pack string) (View, error)
	}{
		{"packs-back", "/back", "Bring back the files from before the last update. What the pack stored stays as it is", svc.Back},
		{"packs-keep", "/keep", "Keep the files as the owner's own and cut the link to the source", svc.Keep},
		{"packs-anyway", "/anyway", "Run a pack its source took back", svc.Anyway},
	} {
		api.Register(s, own(x.id, http.MethodPost, "/{source}/{pack}"+x.path, x.summary),
			func(ctx context.Context, in *packPath) (*body[View], error) {
				return answer(x.do(ctx, in.Source, in.Pack))
			})
	}
	api.Register(s, own("packs-remove", http.MethodDelete, "/{source}/{pack}", "Take a pack away with its functions, hooks, widgets and approvals"),
		func(ctx context.Context, in *struct {
			packPath
			Data bool `query:"data" doc:"Delete what it stored too"`
		},
		) (*none, error) {
			return nil, errHTTP(svc.Remove(ctx, in.Source, in.Pack, in.Data))
		})
	api.Register(s, read("packs-notice", "/notice", "The notice the owner agrees to before the first pack is added"),
		func(ctx context.Context, _ *none) (*body[Notice], error) { return answer(svc.Notice(ctx)) })
	api.Register(s, own("packs-notice-agree", http.MethodPost, "/notice", "Agree to the notice about packs"),
		func(ctx context.Context, in *struct {
			Body struct {
				Version int `json:"version" minimum:"1"`
			}
		},
		) (*body[Notice], error) {
			return answer(svc.Agree(ctx, in.Body.Version))
		})
	registerPlaces(s, places, read, own)
	registerSharing(s, sharing, own)
}

func registerPlaces(s *api.Server, places Places, read func(id, path, summary string) huma.Operation, own func(id, method, path, summary string) huma.Operation) {
	one := func(ctx context.Context, id string, err error) (*body[sources.Source], error) {
		if err != nil {
			return nil, errHTTP(err)
		}
		all, err := places.List(ctx)
		if err != nil {
			return nil, errHTTP(err)
		}
		for _, x := range all {
			if x.ID == id {
				return &body[sources.Source]{x}, nil
			}
		}
		return nil, errHTTP(ErrNotFound)
	}
	api.Register(s, read("packs-sources", "/sources", "The repositories packs come from"),
		func(ctx context.Context, _ *none) (*body[[]sources.Source], error) { return answer(places.List(ctx)) })
	api.Register(s, own("packs-sources-add", http.MethodPost, "/sources", "Add a repository. 422 with the code no-packs, denied or missing says what is there instead"),
		func(ctx context.Context, in *struct{ Body sources.Add }) (*body[sources.Source], error) {
			return answer(places.Add(ctx, in.Body))
		})
	api.Register(s, own("packs-sources-look", http.MethodPost, "/sources/{id}/look", "Ask a source now. What goes wrong is in its error"),
		func(ctx context.Context, in *idPath) (*body[sources.Source], error) {
			return answer(places.Look(ctx, in.ID))
		})
	api.Register(s, own("packs-sources-off", http.MethodPost, "/sources/{id}/off", "Switch a source off or on"),
		func(ctx context.Context, in *struct {
			idPath
			Body struct {
				Off bool `json:"off"`
			}
		},
		) (*body[sources.Source], error) {
			return one(ctx, in.ID, places.SetOff(ctx, in.ID, in.Body.Off))
		})
	api.Register(s, own("packs-sources-host", http.MethodPost, "/sources/{id}/host", "Trust the key the host of a source shows now"),
		func(ctx context.Context, in *idPath) (*body[sources.Source], error) {
			return one(ctx, in.ID, places.AcceptHost(ctx, in.ID))
		})
	api.Register(s, own("packs-sources-delete", http.MethodDelete, "/sources/{id}", "Take a source away. Its packs stay and get no more updates"),
		func(ctx context.Context, in *idPath) (*none, error) { return nil, errHTTP(places.Delete(ctx, in.ID)) })
	api.Register(s, own("packs-fork-get", http.MethodGet, "/sources/{id}/fork", "The owner's copy of a source, which packs are sent to"),
		func(ctx context.Context, in *idPath) (*body[sources.Fork], error) {
			return answer(places.Fork(ctx, in.ID))
		})
	api.Register(s, own("packs-fork-set", http.MethodPut, "/sources/{id}/fork", "Name the owner's copy of a source"),
		func(ctx context.Context, in *struct {
			idPath
			Body struct {
				Address string `json:"address" maxLength:"500"`
				Login   string `json:"login" maxLength:"40"`
			}
		},
		) (*body[sources.Fork], error) {
			return answer(places.SetFork(ctx, in.ID, in.Body.Address, in.Body.Login))
		})
	api.Register(s, own("packs-fork-host", http.MethodPost, "/sources/{id}/fork/host", "Trust the key the host of the owner's copy shows now"),
		func(ctx context.Context, in *idPath) (*body[sources.Fork], error) {
			if err := places.AcceptForkHost(ctx, in.ID); err != nil {
				return nil, errHTTP(err)
			}
			return answer(places.Fork(ctx, in.ID))
		})
}

func registerSharing(s *api.Server, sharing Sharing, own func(id, method, path, summary string) huma.Operation) {
	if sharing == nil {
		sharing = noSharing{}
	}
	api.Register(s, own("packs-share", http.MethodPost, "/share", "Begin to make a pack of the owner's own code"),
		func(ctx context.Context, in *struct {
			Body struct {
				Slug string `json:"slug" maxLength:"64"`
			}
		},
		) (*body[Share], error) {
			return answer(sharing.Begin(ctx, in.Body.Slug))
		})
	api.Register(s, own("packs-share-get", http.MethodGet, "/share/{id}", "What a share has, what it misses and what would become public"),
		func(ctx context.Context, in *idPath) (*body[Share], error) { return answer(sharing.Get(ctx, in.ID)) })
	api.Register(s, own("packs-share-set", http.MethodPut, "/share/{id}", "Answer what was found and what stays, and change the header"),
		func(ctx context.Context, in *struct {
			idPath
			Body ShareEdit
		},
		) (*body[Share], error) {
			return answer(sharing.Set(ctx, in.ID, in.Body))
		})
	api.Register(s, own("packs-share-send", http.MethodPost, "/share/{id}/send", "Send a share to the owner's copy of the source and answer where the request is opened"),
		func(ctx context.Context, in *struct {
			idPath
			Body struct {
				Agreed bool `json:"agreed" doc:"The owner accepts CLA.md, when the share asks for it"`
			}
		},
		) (*body[Share], error) {
			return answer(sharing.Send(ctx, in.ID, in.Body.Agreed))
		})
	api.Register(s, holds(own("packs-share-zip", http.MethodGet, "/share/{id}/zip", "A share as a zip"), "application/zip"),
		func(ctx context.Context, in *idPath) (*zipped, error) {
			b, err := sharing.Zip(ctx, in.ID)
			if err != nil {
				return nil, errHTTP(err)
			}
			return &zipped{ContentType: "application/zip", Disposition: `attachment; filename="pack.zip"`, Body: b}, nil
		})
}

type noSharing struct{}

func (noSharing) Begin(context.Context, string) (Share, error)          { return Share{}, ErrNotBuilt }
func (noSharing) Get(context.Context, string) (Share, error)            { return Share{}, ErrNotBuilt }
func (noSharing) Set(context.Context, string, ShareEdit) (Share, error) { return Share{}, ErrNotBuilt }
func (noSharing) Send(context.Context, string, bool) (Share, error)     { return Share{}, ErrNotBuilt }
func (noSharing) Zip(context.Context, string) ([]byte, error)           { return nil, ErrNotBuilt }
