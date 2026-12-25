package agent

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/agentcli/host"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/modelhttp"
	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
	"github.com/popcan-app/popcan/internal/usage"
)

var (
	ErrConnNotFound = errors.New("agent: connection not found")
	ErrConnInvalid  = errors.New("agent: invalid connection")
	ErrConnLimit    = errors.New("agent: too many connections")
	ErrConnExists   = errors.New("agent: this agent is already connected")
	ErrNoKey        = errors.New("agent: the connection's API key cannot be read")
	// ErrPickModel: the provider lists no model Popcan would start with, or several and none of them is known.
	ErrPickModel = errors.New("agent: choose a model for this connection")
)

const (
	MaxConnections    = 16
	ProviderAnthropic = "anthropic"
	ProviderOpenAI    = "openai"
	// ProviderCompatible is any server that speaks OpenAI's API at an address of the owner; it may have no key.
	ProviderCompatible = "compatible"
	ProviderGemini     = "gemini"
	KeyReader          = "Agent"
	testPrompt         = "Reply with the single word OK."
	LegacyKeySetting   = "agent.apiKey"
	listTimeout        = 20 * time.Second
)

var ProviderKinds = []string{ProviderAnthropic, ProviderOpenAI, ProviderCompatible, ProviderGemini}

var legacySettings = []string{"agent.provider", "agent.model", LegacyKeySetting, "agent.baseUrl"}

type ModelConnection struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Kind      string `json:"kind" enum:"model,external" doc:"model is an API key for a model; external is an agent CLI with its own sign-in"`
	Provider  string `json:"provider" doc:"anthropic, openai, compatible (any server with OpenAI's API), gemini, or the id of the external agent"`
	Model     string `json:"model" doc:"Empty when the external agent picks its own"`
	BaseURL   string `json:"baseUrl,omitempty"`
	Local     bool   `json:"local,omitempty" doc:"The address is on this server or the home network, and nothing else is reached through this connection; the server there may pass on what it gets"`
	KeySet    bool   `json:"keySet"`
	Default   bool   `json:"default"`
	TestedAt  int64  `json:"testedAt,omitempty"`
	TestOK    bool   `json:"testOk"`
	TestError string `json:"testError,omitempty"`
	CreatedAt int64  `json:"createdAt"`

	State         string `json:"state,omitempty" enum:"off,installing,sign-in,ready,error" doc:"Of an external agent"`
	SignInFailed  bool   `json:"signInFailed,omitempty" doc:"The last sign-in of an external agent with a code for the vendor's page did not work or ran out of time"`
	SignInCommand string `json:"signInCommand,omitempty" doc:"Signs in to the external agent from a terminal on the server instead of the panel"`
	LimitUntil    int64  `json:"limitUntil,omitempty" doc:"When the limit of the owner's plan resets"`
}

type NewConnection struct {
	Name     string
	Provider string
	Model    string
	BaseURL  string
	APIKey   string
	// Aside never becomes the default, even as the first connection: a server for one kind of work, such as speech.
	Aside bool
}

// Target is what a chat runs on: a model behind the built-in loop, or an external agent.
type Target struct {
	Provider   Provider
	External   string
	Name       string
	Model      string
	Connection string
}

func connFromRow(r db.AgentConnection) ModelConnection {
	return ModelConnection{ID: r.ID, Name: r.Name, Kind: r.Kind, Provider: r.Provider, Model: r.Model, BaseURL: r.BaseUrl, Local: r.BaseUrl != "" && modelhttp.Local(r.BaseUrl), KeySet: r.SecretID != "", Default: r.IsDefault == 1, TestedAt: r.TestedAt, TestOK: r.TestOk == 1, TestError: r.TestError, CreatedAt: r.CreatedAt}
}

func (s *Service) conn(ctx context.Context, r db.AgentConnection) ModelConnection {
	c := connFromRow(r)
	if r.Kind != KindExternal || s.d.External == nil {
		return c
	}
	if a, ok := s.d.External.Registry().Find(r.Provider); ok {
		st := s.d.External.Status(ctx, r.Provider)
		c.State, c.LimitUntil, c.SignInFailed, c.SignInCommand = string(st.State), st.LimitUntil, st.SignInFailed, host.SignInCommand(a)
	}
	return c
}

func ValidModel(m string) bool {
	if m == "" || len(m) > 128 {
		return false
	}
	for _, r := range m {
		ok := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._:/@-", r)
		if !ok {
			return false
		}
	}
	return true
}

func ValidBaseURL(s string) bool {
	if s == "" {
		return true
	}
	if len(s) > 512 || strings.ContainsAny(s, " \t\r\n") {
		return false
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
		return false
	}
	return true
}

func validKey(k string) bool {
	if k == "" || len(k) > 4096 {
		return false
	}
	for _, r := range k {
		if r < 0x21 || r == 0x7f {
			return false
		}
	}
	return true
}

// keyFits: only a server of the owner may go without a key, and it has to have an address.
func keyFits(provider, base, key string) bool {
	if provider == ProviderCompatible {
		return base != "" && (key == "" || validKey(key))
	}
	return validKey(key)
}

func keyless(r db.AgentConnection) bool { return r.Provider == ProviderCompatible && r.SecretID == "" }

func (s *Service) Connections(ctx context.Context) ([]ModelConnection, error) {
	rows, err := s.d.Q.ListAgentConnections(ctx)
	if err != nil {
		return nil, ErrStorage
	}
	out := make([]ModelConnection, 0, len(rows))
	for _, r := range rows {
		out = append(out, s.conn(ctx, r))
	}
	return out, nil
}

func (s *Service) connectionRow(ctx context.Context, id string) (db.AgentConnection, error) {
	r, err := s.d.Q.GetAgentConnection(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrConnNotFound
	}
	if err != nil {
		return r, ErrStorage
	}
	return r, nil
}

func (s *Service) Connection(ctx context.Context, id string) (ModelConnection, error) {
	r, err := s.connectionRow(ctx, id)
	if err != nil {
		return ModelConnection{}, err
	}
	return s.conn(ctx, r), nil
}

func (s *Service) Connect(ctx context.Context, n NewConnection) (ModelConnection, error) {
	name := textcap.Line(n.Name, 60)
	base := strings.TrimRight(strings.TrimSpace(n.BaseURL), "/")
	key := strings.TrimSpace(n.APIKey)
	if name == "" || !slices.Contains(ProviderKinds, n.Provider) || n.Model != "" && !ValidModel(n.Model) || !ValidBaseURL(base) || !keyFits(n.Provider, base, key) {
		return ModelConnection{}, ErrConnInvalid
	}
	if s.d.Secrets == nil {
		return ModelConnection{}, ErrNoKey
	}
	picked := n.Model == ""
	if picked {
		var err error
		if n.Model, err = s.firstModel(ctx, n.Provider, base, key); err != nil {
			return ModelConnection{}, err
		}
	}
	c, err := s.keep(ctx, name, n, base, key)
	if err != nil || !picked {
		return c, err
	}
	return s.Test(ctx, c.ID)
}

// firstModel asks the provider what the key opens, so a key it refuses is never stored.
func (s *Service) firstModel(ctx context.Context, provider, base, key string) (string, error) {
	p, err := s.d.Providers(ModelConnection{Kind: KindModel, Provider: provider, BaseURL: base, KeySet: key != ""}, key)
	if err != nil {
		return "", err
	}
	l, ok := p.(ModelLister)
	if !ok {
		return "", ErrPickModel
	}
	ctx, cancel := context.WithTimeout(ctx, listTimeout)
	defer cancel()
	m, err := l.FirstModel(ctx)
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "", ErrProvider
	case err != nil:
		return "", err
	case !ValidModel(m):
		return "", ErrPickModel
	}
	return m, nil
}

func (s *Service) keep(ctx context.Context, name string, n NewConnection, base, key string) (ModelConnection, error) {
	s.connecting.Lock()
	defer s.connecting.Unlock()
	count, err := s.d.Q.CountAgentConnections(ctx)
	if err != nil {
		return ModelConnection{}, ErrStorage
	}
	if count >= MaxConnections {
		return ModelConnection{}, ErrConnLimit
	}
	return s.insertConnection(ctx, name, n.Provider, n.Model, base, key, n.Aside)
}

func (s *Service) insertConnection(ctx context.Context, name, provider, model, base, key string, aside bool) (ModelConnection, error) {
	secretID := ""
	if key != "" {
		var err error
		if secretID, err = s.d.Secrets.Put(ctx, "", secrets.Secret{Kind: secrets.KindKey, Name: "Agent: " + name, Value: key, Private: true}); err != nil {
			return ModelConnection{}, ErrNoKey
		}
	}
	id, err := s.insertRow(ctx, db.InsertAgentConnectionParams{Name: name, Kind: KindModel, Provider: provider, Model: model, BaseUrl: base, SecretID: secretID}, "conn_", aside)
	if err != nil {
		if secretID != "" {
			_ = s.d.Secrets.Delete(ctx, secretID)
		}
		return ModelConnection{}, err
	}
	return s.Connection(ctx, id)
}

// insertRow makes the first connection the default; later ones never take that over.
func (s *Service) insertRow(ctx context.Context, p db.InsertAgentConnectionParams, prefix string, aside bool) (string, error) {
	n, err := s.d.Q.CountDefaultAgentConnections(ctx)
	if err != nil {
		return "", ErrStorage
	}
	p.ID, p.CreatedAt = ids.New(prefix), s.d.Now().Unix()
	p.UpdatedAt = p.CreatedAt
	if n == 0 && !aside {
		p.IsDefault = 1
	}
	if err := s.d.Q.InsertAgentConnection(ctx, p); err != nil {
		return "", ErrStorage
	}
	return p.ID, nil
}

// Disconnect removes a connection. dropSignIn also deletes an external agent's sign-in.
// Nothing takes over from a removed external default: an API key is never used in its place unasked.
func (s *Service) Disconnect(ctx context.Context, id string, dropSignIn bool) error {
	r, err := s.connectionRow(ctx, id)
	if err != nil {
		return err
	}
	if r.Kind == KindExternal && s.d.External != nil {
		s.stopConnection(ctx, id)
		if err := s.d.External.Disable(ctx, r.Provider, dropSignIn); err != nil && !errors.Is(err, host.ErrUnknown) {
			return host.ErrUnavailable
		}
	}
	if _, err := s.d.Q.DeleteAgentConnection(ctx, id); err != nil {
		return ErrStorage
	}
	if r.SecretID != "" && s.d.Secrets != nil {
		_ = s.d.Secrets.Delete(ctx, r.SecretID)
	}
	if r.Kind == KindModel {
		_ = s.d.Q.PromoteOldestAgentConnection(ctx)
	}
	return nil
}

func (s *Service) MakeDefault(ctx context.Context, id string) (ModelConnection, error) {
	n, err := s.d.Q.SetAgentConnectionDefault(ctx, db.SetAgentConnectionDefaultParams{Pick: id, UpdatedAt: s.d.Now().Unix()})
	if err != nil {
		return ModelConnection{}, ErrStorage
	}
	if n == 0 {
		return ModelConnection{}, ErrConnNotFound
	}
	return s.Connection(ctx, id)
}

func (s *Service) pick(ctx context.Context, id string) (db.AgentConnection, error) {
	if id != "" {
		r, err := s.d.Q.GetAgentConnection(ctx, id)
		if err == nil {
			return r, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return db.AgentConnection{}, ErrStorage
		}
		if strings.HasPrefix(id, externalPrefix) {
			return db.AgentConnection{}, ErrConnNotFound
		}
	}
	rows, err := s.d.Q.ListAgentConnections(ctx)
	if err != nil {
		return db.AgentConnection{}, ErrStorage
	}
	for _, r := range rows {
		if r.IsDefault == 1 {
			return r, nil
		}
	}
	return db.AgentConnection{}, ErrNoProvider
}

func (s *Service) target(ctx context.Context, r db.AgentConnection) (Target, error) {
	if r.Kind == KindExternal {
		return Target{External: r.Provider, Name: r.Name, Model: r.Model, Connection: r.ID}, nil
	}
	key := ""
	if !keyless(r) {
		if r.SecretID == "" || s.d.Secrets == nil {
			return Target{}, ErrNoKey
		}
		var err error
		if key, err = s.d.Secrets.Value(ctx, r.SecretID, KeyReader); err != nil || key == "" {
			return Target{}, ErrNoKey
		}
	}
	p, err := s.d.Providers(connFromRow(r), key)
	if err != nil {
		return Target{}, err
	}
	return Target{Provider: p, Model: r.Model, Connection: r.ID}, nil
}

// ModelTarget opens a model connection for a caller with its own consent, budget and usage checks, such as the router
// of models. It never opens an external agent: the owner's plan is for the owner's chats.
func (s *Service) ModelTarget(ctx context.Context, id string) (Target, error) {
	r, err := s.connectionRow(ctx, id)
	if err != nil {
		return Target{}, err
	}
	if r.Kind == KindExternal {
		return Target{}, ErrOwnerOnly
	}
	return s.target(ctx, r)
}

func (s *Service) Test(ctx context.Context, id string) (ModelConnection, error) {
	r, err := s.connectionRow(ctx, id)
	if err != nil {
		return ModelConnection{}, err
	}
	result := ""
	t, err := s.target(ctx, r)
	switch {
	case err != nil:
	case t.External != "":
		err = s.testExternal(ctx, r)
	default:
		var resp Response
		resp, err = t.Provider.Complete(ctx, Request{Model: t.Model, MaxTokens: 16, Messages: []Message{{Role: "user", Content: []Block{{Type: BlockText, Text: testPrompt}}}}})
		if err == nil && s.d.Usage != nil {
			_ = s.d.Usage.RecordTokens(context.WithoutCancel(ctx), usage.Tokens{Provider: t.Provider.Name(), Model: t.Model, Input: resp.Usage.Input, Written: resp.Usage.CacheWrite, Output: resp.Usage.Output, Cached: resp.Usage.CacheRead})
		}
	}
	ok := int64(1)
	if err != nil {
		ok, result = 0, publicError(err)
	}
	if err := s.d.Q.SetAgentConnectionTest(context.WithoutCancel(ctx), db.SetAgentConnectionTestParams{TestedAt: s.d.Now().Unix(), TestOk: ok, TestError: result, ID: id}); err != nil {
		return ModelConnection{}, ErrStorage
	}
	return s.Connection(ctx, id)
}

func (s *Service) ImportLegacy(ctx context.Context) error {
	key, _ := s.d.Q.GetSetting(ctx, LegacyKeySetting)
	if key != "" {
		if s.d.Secrets == nil {
			return ErrNoKey
		}
		n, err := s.d.Q.CountAgentConnections(ctx)
		if err != nil {
			return ErrStorage
		}
		if n == 0 {
			model, _ := s.d.Q.GetSetting(ctx, "agent.model")
			if !ValidModel(model) {
				model = firstModel
			}
			base, _ := s.d.Q.GetSetting(ctx, "agent.baseUrl")
			if !ValidBaseURL(base) {
				base = ""
			}
			if _, err := s.insertConnection(ctx, "Anthropic API", ProviderAnthropic, model, base, strings.TrimSpace(key), false); err != nil {
				return err
			}
		}
	}
	for _, k := range legacySettings {
		if err := s.d.Q.DeleteSetting(ctx, k); err != nil {
			return ErrStorage
		}
	}
	return nil
}
