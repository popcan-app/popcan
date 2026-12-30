package mcpclient

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/store/db"
)

var (
	ErrInvalid  = errors.New("mcpclient: invalid server")
	ErrNotFound = errors.New("mcpclient: no such server or tool")
	ErrTooMany  = errors.New("mcpclient: too many MCP servers")
	ErrTaken    = errors.New("mcpclient: a server with this name exists")
	ErrOff      = errors.New("mcpclient: this tool is off or changed since the owner allowed it")
	ErrGone     = errors.New("mcpclient: there is no MCP server by this name; the owner may have removed it")
	ErrStorage  = errors.New("mcpclient: storage failed")
	ErrChanged  = errors.New("mcpclient: the tool changed since it was shown; read it again")
	ErrMutates  = errors.New("mcpclient: the owner marked this tool as changing things")
	ErrAsks     = errors.New("mcpclient: the owner set this tool to ask before every call")
	ErrNoTool   = errors.New("mcpclient: the server has no tool by this name")
)

const (
	MaxServers = 16
	MaxToken   = 4096

	AuthNone   = "none"
	AuthBearer = "bearer"

	ReachChat    = "chat"
	ReachRuntime = "runtime"
	ReachBoth    = "both"

	StateOK      = "ok"
	StateNew     = "new"
	StateChanged = "changed"

	CheckEvery = 30 * time.Minute
	// KeepMissing is how long the owner's word on a tool the server no longer lists is kept.
	KeepMissing = 30 * 24 * time.Hour

	MaxOffered      = 32
	MaxOfferedBytes = 64 << 10
)

var serverName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,11}$`)

func ValidServerName(s string) bool { return serverName.MatchString(s) }

type ExternalServer struct {
	ID        string         `json:"id"`
	Name      string         `json:"name" doc:"Short name agents see in tool names"`
	URL       string         `json:"url"`
	Auth      string         `json:"auth" enum:"none,bearer,oauth"`
	Private   bool           `json:"private" doc:"The server's own address may be on the home network or this machine"`
	Reach     string         `json:"reach" enum:"chat,runtime,both"`
	Enabled   bool           `json:"enabled"`
	CheckedAt int64          `json:"checkedAt" doc:"Unix seconds of the last listing that worked; 0 before the first"`
	Error     string         `json:"error,omitempty" enum:"address,url,reach,auth,sign-in,scope,too-large,answer,timeout,failed"`
	SignIn    *ServerSignIn  `json:"signIn,omitempty" doc:"Where the owner's sign-in stands; only for auth oauth. Tokens are never returned"`
	Tools     []ExternalTool `json:"tools"`
}

type ExternalTool struct {
	Name        string          `json:"name"`
	Title       string          `json:"title"`
	Description string          `json:"description"`
	Schema      json.RawMessage `json:"schema"`
	Hash        string          `json:"hash" doc:"Send it back with allow: only this version is allowed"`
	Enabled     bool            `json:"enabled"`
	Mutates     bool            `json:"mutates" doc:"The owner's word that the tool changes something; Popcan cannot know"`
	Ask         bool            `json:"ask" doc:"Every call waits for the owner's yes in the Inbox"`
	State       string          `json:"state" enum:"ok,new,changed" doc:"new and changed tools are offered to nobody until the owner allows them"`
	Offered     bool            `json:"offered" doc:"Chats get it now; false for a tool that is off, waits for the owner, or is past the limit of tools chats get"`
}

type Offer struct {
	Server      string
	Tool        string
	Description string
	Schema      json.RawMessage
	Mutates     bool
	Ask         bool
}

type RuntimeTool struct {
	Server      string
	Tool        string
	Title       string
	Description string
	Schema      json.RawMessage
	Mutates     bool
	Ask         bool
}

type NewServer struct {
	Name         string
	URL          string
	Auth         string
	Token        string
	ClientID     string
	ClientSecret string
	Private      bool
	Reach        string
}

type ServerPatch struct {
	Enabled *bool
	Reach   *string
	Private *bool
}

type ToolPatch struct {
	Enabled *bool
	Mutates *bool
	Ask     *bool
	Allow   bool
	Hash    string
}

type Service struct {
	q       *db.Queries
	secrets secrets.Store
	client  *Client
	now     func() time.Time

	notify func(ctx context.Context, server string, more bool)

	mu       sync.RWMutex
	offers   []Offer
	pending  map[string]pending
	gates    map[string]chan struct{}
	vain     map[toolOf]time.Time
	checking sync.Mutex
}

func New(q *db.Queries, s secrets.Store, version string, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{q: q, secrets: s, client: &Client{Version: version}, now: now, pending: map[string]pending{}, gates: map[string]chan struct{}{}, vain: map[toolOf]time.Time{}}
}

func b2i(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

func state(t db.McpServerTool) string {
	switch t.ApprovedHash {
	case "":
		return StateNew
	case t.Hash:
		return StateOK
	}
	return StateChanged
}

var errCodes = map[error]string{ErrAddress: "address", ErrURL: "url", ErrReach: "reach", ErrAuth: "auth", ErrSignIn: "sign-in", ErrScope: "scope", ErrTooLarge: "too-large", ErrAnswer: "answer", ErrTimeout: "timeout"}

func errCode(err error) string {
	for e, code := range errCodes {
		if errors.Is(err, e) {
			return code
		}
	}
	if errors.Is(err, ErrSignInNew) {
		return errCodes[ErrSignIn]
	}
	return "failed"
}

func (s *Service) offered(server, tool string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.ContainsFunc(s.offers, func(o Offer) bool { return o.Server == server && o.Tool == tool })
}

func (s *Service) toServer(ctx context.Context, r db.McpServer, tools []db.McpServerTool) (ExternalServer, error) {
	in, err := s.signInOf(ctx, r)
	if err != nil {
		return ExternalServer{}, err
	}
	code := r.Error
	if code != "" && !slices.Contains(slices.Collect(maps.Values(errCodes)), code) {
		code = "failed"
	}
	out := ExternalServer{ID: r.ID, Name: r.Name, URL: r.Url, Auth: r.Auth, Private: r.Private != 0, Reach: r.Reach, Enabled: r.Enabled != 0, CheckedAt: r.CheckedAt, Error: code, SignIn: in, Tools: []ExternalTool{}}
	for _, t := range tools {
		out.Tools = append(out.Tools, ExternalTool{
			Name: t.Name, Title: t.Title, Description: t.Description, Schema: json.RawMessage(t.Schema), Hash: t.Hash, Enabled: t.Enabled != 0,
			Mutates: t.Mutates != 0, Ask: t.Ask != 0, State: state(t), Offered: s.offered(r.Name, t.Name),
		})
	}
	return out, nil
}

func (s *Service) List(ctx context.Context) ([]ExternalServer, error) {
	rows, err := s.q.ListMCPServers(ctx)
	if err != nil {
		return nil, ErrStorage
	}
	out := make([]ExternalServer, 0, len(rows))
	for _, r := range rows {
		tools, err := s.q.ListMCPServerTools(ctx, r.ID)
		if err != nil {
			return nil, ErrStorage
		}
		one, err := s.toServer(ctx, r, tools)
		if err != nil {
			return nil, err
		}
		out = append(out, one)
	}
	return out, nil
}

func (s *Service) Get(ctx context.Context, id string) (ExternalServer, error) {
	r, err := s.q.GetMCPServer(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return ExternalServer{}, ErrNotFound
	}
	if err != nil {
		return ExternalServer{}, ErrStorage
	}
	tools, err := s.q.ListMCPServerTools(ctx, id)
	if err != nil {
		return ExternalServer{}, ErrStorage
	}
	return s.toServer(ctx, r, tools)
}

func validReach(r string) bool {
	return r == ReachChat || r == ReachRuntime || r == ReachBoth
}

func (s *Service) Add(ctx context.Context, in NewServer) (ExternalServer, error) {
	if !serverName.MatchString(in.Name) || !validReach(in.Reach) {
		return ExternalServer{}, ErrInvalid
	}
	u, err := CheckURL(in.URL, in.Private)
	if err != nil {
		return ExternalServer{}, err
	}
	switch in.Auth {
	case AuthNone:
		in.Token = ""
	case AuthBearer:
		if in.Token == "" || len(in.Token) > MaxToken {
			return ExternalServer{}, ErrInvalid
		}
	case AuthOAuth:
		in.Token, in.ClientID, in.ClientSecret = "", strings.TrimSpace(in.ClientID), strings.TrimSpace(in.ClientSecret)
		if !validClient(in.ClientID, in.ClientSecret) {
			return ExternalServer{}, ErrInvalid
		}
	default:
		return ExternalServer{}, ErrInvalid
	}
	if n, err := s.q.CountMCPServers(ctx); err != nil {
		return ExternalServer{}, ErrStorage
	} else if n >= MaxServers {
		return ExternalServer{}, ErrTooMany
	}
	if rows, err := s.q.ListMCPServers(ctx); err != nil {
		return ExternalServer{}, ErrStorage
	} else if slices.ContainsFunc(rows, func(r db.McpServer) bool { return r.Name == in.Name }) {
		return ExternalServer{}, ErrTaken
	}
	secret := ""
	if in.Token != "" {
		secret, err = s.secrets.Put(ctx, "", secrets.Secret{Kind: secrets.KindKey, Name: "MCP server · " + in.Name, Value: in.Token, Note: "Sent by Popcan to the MCP server " + u, Private: true})
		if err != nil {
			return ExternalServer{}, ErrStorage
		}
	}
	id, now := ids.New("mcps_"), s.now().Unix()
	if err := s.q.InsertMCPServer(ctx, db.InsertMCPServerParams{ID: id, Name: in.Name, Url: u, Auth: in.Auth, SecretID: secret, Private: b2i(in.Private), Reach: in.Reach, Enabled: 1, CreatedAt: now, UpdatedAt: now}); err != nil {
		if secret != "" {
			_ = s.secrets.Delete(ctx, secret)
		}
		return ExternalServer{}, ErrStorage
	}
	if in.Auth == AuthOAuth {
		if err := s.setClient(ctx, id, in.ClientID, in.ClientSecret); err != nil {
			_ = s.q.DeleteMCPServer(ctx, id)
			return ExternalServer{}, err
		}
		return s.Get(ctx, id)
	}
	_ = s.check(ctx, id, true)
	return s.Get(ctx, id)
}

func (s *Service) Update(ctx context.Context, id string, p ServerPatch) (ExternalServer, error) {
	r, err := s.q.GetMCPServer(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return ExternalServer{}, ErrNotFound
	}
	if err != nil {
		return ExternalServer{}, ErrStorage
	}
	if p.Reach != nil {
		if !validReach(*p.Reach) {
			return ExternalServer{}, ErrInvalid
		}
		r.Reach = *p.Reach
	}
	if p.Enabled != nil {
		r.Enabled = b2i(*p.Enabled)
	}
	if p.Private != nil {
		if _, err := CheckURL(r.Url, *p.Private); err != nil {
			return ExternalServer{}, err
		}
		r.Private = b2i(*p.Private)
	}
	if err := s.q.UpdateMCPServer(ctx, db.UpdateMCPServerParams{Reach: r.Reach, Enabled: r.Enabled, Private: r.Private, UpdatedAt: s.now().Unix(), ID: id}); err != nil {
		return ExternalServer{}, ErrStorage
	}
	s.reload(ctx)
	return s.Get(ctx, id)
}

// Delete removes a server and what Stash holds for it. left names the provider when an OAuth sign-in may still be
// good there: it offers no revocation, or did not confirm it.
func (s *Service) Delete(ctx context.Context, id string) (left string, err error) {
	release, err := s.hold(ctx, id)
	if err != nil {
		return "", err
	}
	defer release()
	r, err := s.q.GetMCPServer(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", ErrStorage
	}
	end := func() string { return "" }
	if r.Auth == AuthOAuth {
		if end, err = s.ending(ctx, r); err != nil {
			return "", err
		}
	}
	if err := s.q.DeleteMCPServer(ctx, id); err != nil {
		return "", ErrStorage
	}
	if r.SecretID != "" {
		_ = s.secrets.Delete(ctx, r.SecretID)
	}
	s.forget(id)
	s.reload(ctx)
	return end(), nil
}

func (s *Service) SetTool(ctx context.Context, id, name string, p ToolPatch) (ExternalServer, error) {
	tools, err := s.q.ListMCPServerTools(ctx, id)
	if err != nil {
		return ExternalServer{}, ErrStorage
	}
	i := slices.IndexFunc(tools, func(t db.McpServerTool) bool { return t.Name == name })
	if i < 0 {
		return ExternalServer{}, ErrNotFound
	}
	t := tools[i]
	if p.Enabled != nil {
		t.Enabled = b2i(*p.Enabled)
	}
	if p.Mutates != nil {
		t.Mutates = b2i(*p.Mutates)
	}
	if p.Ask != nil {
		t.Ask = b2i(*p.Ask)
	}
	if p.Allow {
		if p.Hash != t.Hash {
			return ExternalServer{}, ErrChanged
		}
		t.ApprovedHash = t.Hash
	}
	if err := s.q.SetMCPServerTool(ctx, db.SetMCPServerToolParams{Enabled: t.Enabled, Mutates: t.Mutates, Ask: t.Ask, ApprovedHash: t.ApprovedHash, ServerID: id, Name: name}); err != nil {
		return ExternalServer{}, ErrStorage
	}
	s.reload(ctx)
	return s.Get(ctx, id)
}

func (s *Service) endpoint(ctx context.Context, r db.McpServer) (Endpoint, error) {
	e := Endpoint{URL: r.Url, Private: r.Private != 0}
	if r.Auth == AuthOAuth {
		token, err := s.access(ctx, r, "")
		if err != nil {
			return Endpoint{}, err
		}
		e.Token = token
	} else if r.SecretID != "" {
		v, err := s.secrets.Value(ctx, r.SecretID, "mcp server "+r.Name)
		if err != nil {
			return Endpoint{}, ErrAuth
		}
		e.Token = v
	}
	return e, nil
}

func (s *Service) Check(ctx context.Context, id string) error {
	return s.check(ctx, id, false)
}

func (s *Service) check(ctx context.Context, id string, adding bool) error {
	s.checking.Lock()
	defer s.checking.Unlock()
	defer s.reload(ctx)
	r, err := s.q.GetMCPServer(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return ErrStorage
	}
	var tools []Tool
	err = s.with(ctx, r, "", func(e Endpoint) (err error) {
		tools, err = s.client.List(ctx, e)
		return err
	})
	if err != nil {
		_ = s.q.SetMCPServerCheck(ctx, db.SetMCPServerCheckParams{CheckedAt: r.CheckedAt, Error: errCode(err), ID: id})
		return err
	}
	old, err := s.q.ListKeptMCPServerTools(ctx, id)
	if err != nil {
		return ErrStorage
	}
	for _, t := range tools {
		approved, on := "", int64(0)
		if adding {
			approved, on = t.Hash, 1
		}
		if err := s.q.UpsertMCPServerTool(ctx, db.UpsertMCPServerToolParams{ServerID: id, Name: t.Name, Title: t.Title, Description: t.Description, Schema: string(t.Schema), Hash: t.Hash, ApprovedHash: approved, Enabled: on}); err != nil {
			return ErrStorage
		}
	}
	now := s.now()
	for _, o := range old {
		if slices.ContainsFunc(tools, func(t Tool) bool { return t.Name == o.Name }) {
			continue
		}
		switch {
		case o.ApprovedHash == "" || o.MissingSince != 0 && now.Sub(time.Unix(o.MissingSince, 0)) >= KeepMissing:
			err = s.q.DeleteMCPServerTool(ctx, db.DeleteMCPServerToolParams{ServerID: id, Name: o.Name})
		case o.MissingSince == 0:
			err = s.q.SetMCPServerToolMissing(ctx, db.SetMCPServerToolMissingParams{MissingSince: now.Unix(), ServerID: id, Name: o.Name})
		}
		if err != nil {
			return ErrStorage
		}
	}
	return s.q.SetMCPServerCheck(ctx, db.SetMCPServerCheckParams{CheckedAt: now.Unix(), ID: id})
}

func (s *Service) CheckAll(ctx context.Context) {
	rows, err := s.q.ListMCPServers(ctx)
	if err != nil {
		return
	}
	for _, r := range rows {
		if r.Enabled != 0 && ctx.Err() == nil {
			_ = s.Check(ctx, r.ID)
		}
	}
}

func (s *Service) Run(ctx context.Context) {
	s.reload(ctx)
	t := time.NewTicker(CheckEvery)
	defer t.Stop()
	for {
		s.CheckAll(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (s *Service) reload(ctx context.Context) {
	rows, err := s.q.ListMCPServers(ctx)
	if err != nil {
		return
	}
	tools, err := s.q.ListAllMCPServerTools(ctx)
	if err != nil {
		return
	}
	names := map[string]db.McpServer{}
	for _, r := range rows {
		names[r.ID] = r
	}
	var all []Offer
	for _, t := range tools {
		r, ok := names[t.ServerID]
		if !ok || r.Enabled == 0 || r.Reach == ReachRuntime || t.Enabled == 0 || state(t) != StateOK {
			continue
		}
		all = append(all, Offer{Server: r.Name, Tool: t.Name, Description: t.Description, Schema: json.RawMessage(t.Schema), Mutates: t.Mutates != 0, Ask: t.Ask != 0})
	}
	slices.SortFunc(all, func(a, b Offer) int {
		return cmp.Or(strings.Compare(a.Server, b.Server), strings.Compare(a.Tool, b.Tool))
	})
	var out []Offer
	size := 0
	for _, o := range all {
		n := len(o.Description) + len(o.Schema)
		if len(out) == MaxOffered || size+n > MaxOfferedBytes {
			continue
		}
		out, size = append(out, o), size+n
	}
	s.mu.Lock()
	s.offers = out
	s.mu.Unlock()
}

func (s *Service) Offers() []Offer {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Clone(s.offers)
}

func (s *Service) Call(ctx context.Context, server, tool string, args json.RawMessage) (string, error) {
	s.mu.RLock()
	ok := slices.ContainsFunc(s.offers, func(o Offer) bool { return o.Server == server && o.Tool == tool })
	s.mu.RUnlock()
	rows, err := s.q.ListMCPServers(ctx)
	if err != nil {
		return "", ErrStorage
	}
	i := slices.IndexFunc(rows, func(r db.McpServer) bool { return r.Name == server })
	if i < 0 {
		return "", ErrGone
	}
	if !ok || rows[i].Enabled == 0 {
		return "", ErrOff
	}
	return s.call(ctx, rows[i], tool, args)
}

func (s *Service) call(ctx context.Context, r db.McpServer, tool string, args json.RawMessage) (text string, err error) {
	err = s.with(ctx, r, tool, func(e Endpoint) (err error) {
		text, err = s.client.Call(ctx, e, tool, args)
		return err
	})
	return text, err
}

func runtimeReach(r db.McpServer) bool {
	return r.Enabled != 0 && (r.Reach == ReachRuntime || r.Reach == ReachBoth)
}

func (s *Service) RuntimeTools(ctx context.Context) ([]RuntimeTool, error) {
	rows, err := s.q.ListMCPServers(ctx)
	if err != nil {
		return nil, ErrStorage
	}
	var out []RuntimeTool
	for _, r := range rows {
		if !runtimeReach(r) {
			continue
		}
		tools, err := s.q.ListMCPServerTools(ctx, r.ID)
		if err != nil {
			return nil, ErrStorage
		}
		for _, t := range tools {
			if t.Enabled != 0 && state(t) == StateOK {
				out = append(out, RuntimeTool{Server: r.Name, Tool: t.Name, Title: t.Title, Description: t.Description, Schema: json.RawMessage(t.Schema), Mutates: t.Mutates != 0, Ask: t.Ask != 0})
			}
		}
	}
	slices.SortFunc(out, func(a, b RuntimeTool) int {
		return cmp.Or(strings.Compare(a.Server, b.Server), strings.Compare(a.Tool, b.Tool))
	})
	return out, nil
}

// missing says why a server has no such tool: before its first listing, that is what keeps it from being listed.
func missing(r db.McpServer) error {
	switch {
	case r.CheckedAt != 0:
		return ErrNoTool
	case r.Error == "" && r.Auth == AuthOAuth:
		return ErrSignIn
	case r.Error == "":
		return ErrReach
	}
	for e, code := range errCodes {
		if code == r.Error && e != ErrTooLarge { //nolint:errorlint // a key of the table, not an error that happened
			return e
		}
	}
	return ErrAnswer
}

func (s *Service) runtime(ctx context.Context, server, tool string) (db.McpServer, RuntimeTool, error) {
	rows, err := s.q.ListMCPServers(ctx)
	if err != nil {
		return db.McpServer{}, RuntimeTool{}, ErrStorage
	}
	i := slices.IndexFunc(rows, func(r db.McpServer) bool { return r.Name == server })
	if i < 0 {
		return db.McpServer{}, RuntimeTool{}, ErrGone
	}
	if !runtimeReach(rows[i]) {
		return db.McpServer{}, RuntimeTool{}, ErrOff
	}
	tools, err := s.q.ListMCPServerTools(ctx, rows[i].ID)
	if err != nil {
		return db.McpServer{}, RuntimeTool{}, ErrStorage
	}
	j := slices.IndexFunc(tools, func(t db.McpServerTool) bool { return t.Name == tool })
	if j < 0 {
		err := missing(rows[i])
		if errors.Is(err, ErrSignIn) {
			if o, rerr := s.signInRow(ctx, rows[i].ID); rerr == nil {
				err = signInError(o.State)
			}
		}
		return db.McpServer{}, RuntimeTool{}, err
	}
	if tools[j].Enabled == 0 || state(tools[j]) != StateOK {
		return db.McpServer{}, RuntimeTool{}, ErrOff
	}
	t := tools[j]
	return rows[i], RuntimeTool{Server: server, Tool: tool, Title: t.Title, Description: t.Description, Schema: json.RawMessage(t.Schema), Mutates: t.Mutates != 0, Ask: t.Ask != 0}, nil
}

func (s *Service) RuntimeTool(ctx context.Context, server, tool string) (RuntimeTool, error) {
	_, t, err := s.runtime(ctx, server, tool)
	return t, err
}

// RuntimeCall is how skill code took the tool: as one that changes things, and asked the owner about.
type RuntimeCall struct {
	Mutating bool
	Asked    bool
}

// CallRuntime calls a tool for skill code. The tool is looked up again, so one switched off, changed, marked as
// changing things or set to ask since RuntimeTool answered is refused.
func (s *Service) CallRuntime(ctx context.Context, server, tool string, args json.RawMessage, c RuntimeCall) (string, error) {
	r, t, err := s.runtime(ctx, server, tool)
	if err != nil {
		return "", err
	}
	if t.Mutates && !c.Mutating {
		return "", ErrMutates
	}
	if t.Ask && !c.Asked {
		return "", ErrAsks
	}
	return s.call(ctx, r, tool, args)
}
