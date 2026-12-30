package models

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"net/url"
	"slices"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/ai"
	"github.com/popcan-app/popcan/internal/store/db"
)

// ModelRole is one kind of work and the model that does it.
type ModelRole struct {
	Role           ai.Role `json:"role" enum:"agent,fast,vision,image,stt,tts,embedding"`
	Connection     string  `json:"connection,omitempty" doc:"The owner's pick; empty when none is set"`
	Model          string  `json:"model,omitempty" doc:"The owner's pick; empty for the connection's own model"`
	From           ai.Role `json:"from,omitempty" doc:"The role this one falls back to while it has no pick"`
	ConnectionName string  `json:"connectionName,omitempty"`
	Provider       string  `json:"provider,omitempty"`
	UsedModel      string  `json:"usedModel,omitempty" doc:"The model calls of this role go to"`
	Address        string  `json:"address,omitempty" doc:"The host that gets the data of this role"`
	Local          bool    `json:"local" doc:"The host is on this server or the home network"`
	Builtin        bool    `json:"builtin,omitempty" doc:"Popcan's own speech on this server answers, because the owner gave the role to no model"`
	Problem        string  `json:"problem,omitempty" enum:"unset,external,consent,key" doc:"Why skills cannot use the role now"`
}

type route struct {
	role  ai.Role
	conn  agent.ModelConnection
	model string
	from  ai.Role
}

func falls(role ai.Role) bool { return role == ai.Fast || role == ai.Vision }

// find names the connection of a role without opening its key. The agent's role is the default connection, so the
// built-in agent and the roles can never disagree.
func (r *Router) find(ctx context.Context, role ai.Role) (route, error) {
	if !slices.Contains(ai.Roles, role) {
		return route{}, ai.ErrInvalid
	}
	conns, err := r.connections()
	if err != nil {
		return route{}, err
	}
	if role != ai.Agent {
		row, err := r.d.Q.GetModelRole(ctx, string(role))
		switch {
		case err == nil:
			c, err := conns.Connection(ctx, row.Connection)
			if err != nil {
				return route{}, ai.ErrStorage
			}
			return route{role: role, conn: c, model: cmp.Or(row.Model, c.Model)}, nil
		case !errors.Is(err, sql.ErrNoRows):
			return route{}, ai.ErrStorage
		case !falls(role):
			return route{}, ai.ErrUnset
		}
	}
	list, err := conns.Connections(ctx)
	if err != nil {
		return route{}, ai.ErrStorage
	}
	i := slices.IndexFunc(list, func(c agent.ModelConnection) bool { return c.Default })
	if i < 0 {
		return route{}, ai.ErrUnset
	}
	out := route{role: role, conn: list[i], model: list[i].Model}
	if role != ai.Agent {
		out.from = ai.Agent
	}
	return out, nil
}

var homes = map[string]string{agent.ProviderAnthropic: agent.AnthropicURL, agent.ProviderOpenAI: OpenAIURL, agent.ProviderGemini: GeminiURL}

func address(c agent.ModelConnection) string {
	u, err := url.Parse(cmp.Or(c.BaseURL, homes[c.Provider]))
	if err != nil {
		return ""
	}
	return u.Host
}

func (r *Router) allowed(ctx context.Context, c ai.Caller, rt route) error {
	consent := func() bool { return rt.conn.Local || r.d.Consent(ctx) }
	if c.Consent != nil {
		consent = func() bool { return c.Consent(ctx, rt.conn.Local) }
	}
	switch {
	case rt.conn.Kind == agent.KindExternal:
		return ai.ErrExternal
	case !consent():
		return ai.ErrConsent
	case !rt.conn.KeySet && rt.conn.Provider != agent.ProviderCompatible:
		return ai.ErrKey
	}
	return nil
}

func (r *Router) describe(ctx context.Context, role ai.Role) (ModelRole, error) {
	out := ModelRole{Role: role}
	rt, err := r.find(ctx, role)
	if errors.Is(err, ai.ErrUnset) {
		if r.own(ctx, role) != nil {
			out.Builtin, out.Local = true, true
			return out, nil
		}
		out.Problem = "unset"
		return out, nil
	}
	if err != nil {
		return out, err
	}
	out.From, out.ConnectionName, out.Provider, out.UsedModel, out.Local = rt.from, rt.conn.Name, rt.conn.Provider, rt.model, rt.conn.Local
	if rt.conn.Kind != agent.KindExternal {
		out.Address = address(rt.conn)
	}
	if rt.from == "" {
		out.Connection = rt.conn.ID
		if rt.model != rt.conn.Model {
			out.Model = rt.model
		}
	}
	switch err := r.allowed(ctx, ai.Caller{}, rt); {
	case errors.Is(err, ai.ErrExternal):
		out.Problem = "external"
	case errors.Is(err, ai.ErrConsent):
		out.Problem = "consent"
	case errors.Is(err, ai.ErrKey):
		out.Problem = "key"
	}
	return out, nil
}

// Roles lists every role in a fixed order.
func (r *Router) Roles(ctx context.Context) ([]ModelRole, error) {
	out := make([]ModelRole, 0, len(ai.Roles))
	for _, role := range ai.Roles {
		m, err := r.describe(ctx, role)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

// Assign gives a role to a connection. For the agent's role that makes the connection the default and sets its model.
func (r *Router) Assign(ctx context.Context, role ai.Role, connection, model string) (ModelRole, error) {
	if !slices.Contains(ai.Roles, role) || model != "" && !agent.ValidModel(model) {
		return ModelRole{}, ai.ErrInvalid
	}
	conns, err := r.connections()
	if err != nil {
		return ModelRole{}, err
	}
	c, err := conns.Connection(ctx, connection)
	if errors.Is(err, agent.ErrConnNotFound) {
		return ModelRole{}, ai.ErrInvalid
	}
	if err != nil {
		return ModelRole{}, ai.ErrStorage
	}
	external := c.Kind == agent.KindExternal
	if external && role != ai.Agent || !external && !Supports(c.Provider, role) {
		return ModelRole{}, ai.ErrAssignment
	}
	if role == ai.Agent {
		if model != "" && model != c.Model {
			if _, err := conns.SetModel(ctx, c.ID, model); err != nil {
				return ModelRole{}, ai.ErrInvalid
			}
		}
		if _, err := conns.MakeDefault(ctx, c.ID); err != nil {
			return ModelRole{}, ai.ErrStorage
		}
		return r.describe(ctx, role)
	}
	if model == c.Model {
		model = ""
	}
	if err := r.d.Q.PutModelRole(ctx, db.PutModelRoleParams{Role: string(role), Connection: c.ID, Model: model, UpdatedAt: r.d.Now().Unix()}); err != nil {
		return ModelRole{}, ai.ErrStorage
	}
	return r.describe(ctx, role)
}

// Clear takes a role back. The agent always has the default connection, so its role cannot be cleared.
func (r *Router) Clear(ctx context.Context, role ai.Role) (ModelRole, error) {
	if role == ai.Agent || !slices.Contains(ai.Roles, role) {
		return ModelRole{}, ai.ErrInvalid
	}
	if err := r.d.Q.DeleteModelRole(ctx, string(role)); err != nil {
		return ModelRole{}, ai.ErrStorage
	}
	return r.describe(ctx, role)
}
