package agreements

import (
	"context"
	"errors"
	"net/http"
	"reflect"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/audit"
)

type View struct {
	Service         ServiceID `json:"service" enum:"microg,store"`
	Version         int       `json:"version" doc:"Version of the agreement in force"`
	Text            string    `json:"text" doc:"Id of the text in force; the panel has its words"`
	On              bool      `json:"on" doc:"What the owner chose"`
	Pending         bool      `json:"pending" doc:"The owner has to accept or decline the version in force; until then the service is off"`
	AcceptedVersion int       `json:"acceptedVersion,omitempty" doc:"The newest version the owner accepted"`
	AcceptedAt      int64     `json:"acceptedAt,omitempty" doc:"When, in Unix seconds"`
	State           State     `json:"state" enum:"off,on,waiting,applying,old-image,failed" doc:"What the phone itself says: waiting for the phone, applying the choice, the image is too old for it, or the phone failed to switch"`
	Code            string    `json:"code,omitempty" enum:"failed,timeout" doc:"Why it failed"`
	App             string    `json:"app,omitempty" doc:"Version of the app in the phone's image"`
}

// ConsentView is a text the owner agrees to that switches nothing.
type ConsentView struct {
	ID              ConsentID `json:"id" enum:"apps,stash" doc:"apps: the rules of other people's apps and who answers for agents; stash: what Stash is not safe for"`
	Version         int       `json:"version" doc:"Version of the text in force"`
	Text            string    `json:"text" doc:"Id of the text in force; the panel has its words"`
	Pending         bool      `json:"pending" doc:"The owner has not accepted the version in force"`
	AcceptedVersion int       `json:"acceptedVersion,omitempty" doc:"The newest version the owner accepted"`
	AcceptedAt      int64     `json:"acceptedAt,omitempty" doc:"When, in Unix seconds"`
}

type Overview struct {
	Services []View        `json:"services"`
	Consents []ConsentView `json:"consents" doc:"They do not count for pending; the setup asks for them"`
	Pending  bool          `json:"pending" doc:"The panel asks before anything else"`
	Leftover bool          `json:"leftover" doc:"The phone's older image still runs the Google services installed there before"`
}

// Owner is the owner's own session. A token is not, whatever its scopes.
func Owner(ctx context.Context) (string, error) {
	p, ok := api.PrincipalFrom(ctx)
	if !ok || p.Kind != "owner" || p.Lite() {
		return "", huma.Error403Forbidden("only the owner's own session can do this")
	}
	return audit.Actor(api.Event{Principal: p}), nil
}

func (k *Keeper) overview(ctx context.Context) (Overview, error) {
	list, err := k.s.Standings(ctx)
	if err != nil {
		return Overview{}, err
	}
	seen, leftover, err := k.Report(ctx)
	if err != nil {
		return Overview{}, err
	}
	agreed, err := k.s.Agreed(ctx)
	if err != nil {
		return Overview{}, err
	}
	out := Overview{Services: []View{}, Consents: []ConsentView{}, Leftover: leftover}
	for _, a := range agreed {
		out.Consents = append(out.Consents, ConsentView{ID: a.ID, Version: a.Version, Text: a.Text, Pending: a.Pending(), AcceptedVersion: a.AcceptedV, AcceptedAt: a.AcceptedAt})
	}
	for i, st := range list {
		v := View{
			Service: st.Service, Version: st.Version, Text: st.Text, On: st.Wanted, Pending: st.Pending(),
			AcceptedVersion: st.AcceptedV, AcceptedAt: st.AcceptedAt, State: seen[i].State, Code: seen[i].Code, App: seen[i].Version,
		}
		out.Pending = out.Pending || v.Pending
		out.Services = append(out.Services, v)
	}
	return out, nil
}

func apiErr(err error) error {
	switch {
	case errors.Is(err, ErrVersion):
		return huma.Error409Conflict("the agreement changed; read the new text first")
	case errors.Is(err, ErrInvalid):
		return huma.Error422UnprocessableEntity("invalid choice")
	}
	return api.Err(err)
}

func Register(s *api.Server, k *Keeper) {
	s.PrefixSchemas(reflect.TypeFor[View]().PkgPath(), "Agreement")
	op := func(id, method, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: "/api/v1/agreements", Summary: summary, Tags: []string{"Agreements"}}
	}
	answer := func(ctx context.Context) (*struct{ Body Overview }, error) {
		o, err := k.overview(ctx)
		if err != nil {
			return nil, apiErr(err)
		}
		return &struct{ Body Overview }{Body: o}, nil
	}
	api.Register(s, op("agreements-get", http.MethodGet, "The agreements of Google services and Popcan Store and what the phone does with them (owner only)"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body Overview }, error) {
			if _, err := Owner(ctx); err != nil {
				return nil, err
			}
			return answer(ctx)
		})
	api.Register(s, op("agreements-decide", http.MethodPost, "Accept or decline agreements, switch the services and accept consents, all of it or nothing (owner only)"),
		func(ctx context.Context, in *struct {
			Body struct {
				Choices  []Choice  `json:"choices,omitempty" maxItems:"8"`
				Consents []Consent `json:"consents,omitempty" maxItems:"8"`
			}
		},
		) (*struct{ Body Overview }, error) {
			actor, err := Owner(ctx)
			if err != nil {
				return nil, err
			}
			if err := k.s.Decide(ctx, actor, in.Body.Choices, in.Body.Consents...); err != nil {
				return nil, apiErr(err)
			}
			return answer(ctx)
		})
}
