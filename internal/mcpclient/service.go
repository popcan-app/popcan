package mcpclient

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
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
	ErrStorage  = errors.New("mcpclient: storage failed")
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
)

var serverName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,11}$`)

// ExternalServer is one MCP server as the panel shows it. Its token never leaves the Stash but to the server itself.
type ExternalServer struct {
	ID        string         `json:"id"`
	Name      string         `json:"name" doc:"Short name agents see in tool names"`
	URL       string         `json:"url"`
	Auth      string         `json:"auth" enum:"none,bearer"`
	Private   bool           `json:"private" doc:"The server's own address may be on the home network or this machine"`
	Reach     string         `json:"reach" enum:"chat,runtime,both"`
	Enabled   bool           `json:"enabled"`
	CheckedAt int64          `json:"checkedAt" doc:"Unix seconds of the last listing that worked; 0 before the first"`
	Error     string         `json:"error,omitempty"`
	Tools     []ExternalTool `json:"tools"`
}

// ExternalTool is one tool of a server with the owner's choices for it.
type ExternalTool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Schema      json.RawMessage `json:"schema"`
	Enabled     bool            `json:"enabled"`
	Mutates     bool            `json:"mutates" doc:"The owner's word that the tool changes something; Popcan cannot know"`
	Ask         bool            `json:"ask" doc:"Every call waits for the owner's yes in the Inbox"`
	State       string          `json:"state" enum:"ok,new,changed" doc:"new and changed tools are offered to nobody until the owner allows them"`
}

// Offer is a tool agents may call now.
type Offer struct {
	Server      string
	Tool        string
	Description string
	Schema      json.RawMessage
	Mutates     bool
	Ask         bool
}

type NewServer struct {
	Name    string
	URL     string
	Auth    string
	Token   string
	Private bool
	Reach   string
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
	// Allow takes the tool as the server describes it now.
	Allow bool
}

type Service struct {
	q       *db.Queries
	secrets secrets.Store
	client  *Client
	now     func() time.Time

	mu     sync.RWMutex
	offers []Offer
	// checking serialises listings, so two never write the same rows.
	checking sync.Mutex
}

func New(q *db.Queries, s secrets.Store, version string, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{q: q, secrets: s, client: &Client{Version: version}, now: now}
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

func toServer(r db.McpServer, tools []db.McpServerTool) ExternalServer {
	out := ExternalServer{ID: r.ID, Name: r.Name, URL: r.Url, Auth: r.Auth, Private: r.Private != 0, Reach: r.Reach, Enabled: r.Enabled != 0, CheckedAt: r.CheckedAt, Error: r.Error, Tools: []ExternalTool{}}
	for _, t := range tools {
		out.Tools = append(out.Tools, ExternalTool{Name: t.Name, Description: t.Description, Schema: json.RawMessage(t.Schema), Enabled: t.Enabled != 0, Mutates: t.Mutates != 0, Ask: t.Ask != 0, State: state(t)})
	}
	return out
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
		out = append(out, toServer(r, tools))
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
	return toServer(r, tools), nil
}

func validReach(r string) bool {
	return slices.Contains([]string{ReachChat, ReachRuntime, ReachBoth}, r)
}

// Add saves a server and lists its tools. The tools of the first listing that works are allowed: the owner adds the
// server to use them. Every call asks the owner until they say otherwise per tool.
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
	_ = s.Check(ctx, id)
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

func (s *Service) Delete(ctx context.Context, id string) error {
	r, err := s.q.GetMCPServer(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return ErrStorage
	}
	if err := s.q.DeleteMCPServer(ctx, id); err != nil {
		return ErrStorage
	}
	if r.SecretID != "" {
		_ = s.secrets.Delete(ctx, r.SecretID)
	}
	s.reload(ctx)
	return nil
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
	if r.SecretID != "" {
		v, err := s.secrets.Value(ctx, r.SecretID, "mcp server "+r.Name)
		if err != nil {
			return Endpoint{}, ErrAuth
		}
		e.Token = v
	}
	return e, nil
}

// Check lists a server's tools again. A tool whose words or schema changed stays off until the owner allows it again;
// a new one waits for the owner, except in the first listing that works.
func (s *Service) Check(ctx context.Context, id string) error {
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
	e, err := s.endpoint(ctx, r)
	var tools []Tool
	if err == nil {
		tools, err = s.client.List(ctx, e)
	}
	if err != nil {
		_ = s.q.SetMCPServerCheck(ctx, db.SetMCPServerCheckParams{CheckedAt: r.CheckedAt, Error: err.Error(), ID: id})
		return err
	}
	old, err := s.q.ListMCPServerTools(ctx, id)
	if err != nil {
		return ErrStorage
	}
	first := r.CheckedAt == 0
	for _, t := range tools {
		approved, on := "", int64(0)
		if first {
			approved, on = t.Hash, 1
		}
		if err := s.q.UpsertMCPServerTool(ctx, db.UpsertMCPServerToolParams{ServerID: id, Name: t.Name, Description: t.Description, Schema: string(t.Schema), Hash: t.Hash, ApprovedHash: approved, Enabled: on}); err != nil {
			return ErrStorage
		}
	}
	for _, o := range old {
		if !slices.ContainsFunc(tools, func(t Tool) bool { return t.Name == o.Name }) {
			_ = s.q.DeleteMCPServerTool(ctx, db.DeleteMCPServerToolParams{ServerID: id, Name: o.Name})
		}
	}
	return s.q.SetMCPServerCheck(ctx, db.SetMCPServerCheckParams{CheckedAt: s.now().Unix(), ID: id})
}

// CheckAll lists every switched-on server again.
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

// Run loads the offers and checks every server now and then until ctx ends.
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
	var out []Offer
	for _, t := range tools {
		r, ok := names[t.ServerID]
		if !ok || r.Enabled == 0 || r.Reach == ReachRuntime || t.Enabled == 0 || state(t) != StateOK {
			continue
		}
		out = append(out, Offer{Server: r.Name, Tool: t.Name, Description: t.Description, Schema: json.RawMessage(t.Schema), Mutates: t.Mutates != 0, Ask: t.Ask != 0})
	}
	s.mu.Lock()
	s.offers = out
	s.mu.Unlock()
}

// Offers are the tools chats may call now.
func (s *Service) Offers() []Offer {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Clone(s.offers)
}

// Call runs a tool that is offered now. Its answer is the server's, untrusted.
func (s *Service) Call(ctx context.Context, server, tool string, args json.RawMessage) (string, error) {
	s.mu.RLock()
	ok := slices.ContainsFunc(s.offers, func(o Offer) bool { return o.Server == server && o.Tool == tool })
	s.mu.RUnlock()
	if !ok {
		return "", ErrOff
	}
	rows, err := s.q.ListMCPServers(ctx)
	if err != nil {
		return "", ErrStorage
	}
	i := slices.IndexFunc(rows, func(r db.McpServer) bool { return r.Name == server })
	if i < 0 || rows[i].Enabled == 0 {
		return "", ErrOff
	}
	e, err := s.endpoint(ctx, rows[i])
	if err != nil {
		return "", err
	}
	return s.client.Call(ctx, e, tool, args)
}
