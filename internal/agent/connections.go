package agent

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
	"github.com/popcan-app/popcan/internal/usage"
)

var (
	ErrConnNotFound = errors.New("agent: connection not found")
	ErrConnInvalid  = errors.New("agent: invalid connection")
	ErrConnLimit    = errors.New("agent: too many connections")
	ErrNoKey        = errors.New("agent: the connection's API key cannot be read")
)

const (
	MaxConnections    = 16
	ProviderAnthropic = "anthropic"
	KeyReader         = "Agent"
	testPrompt        = "Reply with the single word OK."
	LegacyKeySetting  = "agent.apiKey"
)

var ProviderKinds = []string{ProviderAnthropic}

var legacySettings = []string{"agent.provider", "agent.model", LegacyKeySetting, "agent.baseUrl"}

type ModelConnection struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Provider  string `json:"provider" enum:"anthropic"`
	Model     string `json:"model"`
	BaseURL   string `json:"baseUrl,omitempty"`
	KeySet    bool   `json:"keySet"`
	Default   bool   `json:"default"`
	TestedAt  int64  `json:"testedAt,omitempty"`
	TestOK    bool   `json:"testOk"`
	TestError string `json:"testError,omitempty"`
	CreatedAt int64  `json:"createdAt"`
}

type NewConnection struct {
	Name     string
	Provider string
	Model    string
	BaseURL  string
	APIKey   string
}

type Target struct {
	Provider   Provider
	Model      string
	Connection string
}

func connFromRow(r db.AgentConnection) ModelConnection {
	return ModelConnection{ID: r.ID, Name: r.Name, Provider: r.Provider, Model: r.Model, BaseURL: r.BaseUrl, KeySet: r.SecretID != "", Default: r.IsDefault == 1, TestedAt: r.TestedAt, TestOK: r.TestOk == 1, TestError: r.TestError, CreatedAt: r.CreatedAt}
}

func validModel(m string) bool {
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

func (s *Service) Connections(ctx context.Context) ([]ModelConnection, error) {
	rows, err := s.d.Q.ListAgentConnections(ctx)
	if err != nil {
		return nil, ErrStorage
	}
	out := make([]ModelConnection, 0, len(rows))
	for _, r := range rows {
		out = append(out, connFromRow(r))
	}
	return out, nil
}

func (s *Service) Connection(ctx context.Context, id string) (ModelConnection, error) {
	r, err := s.d.Q.GetAgentConnection(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return ModelConnection{}, ErrConnNotFound
	}
	if err != nil {
		return ModelConnection{}, ErrStorage
	}
	return connFromRow(r), nil
}

func (s *Service) Connect(ctx context.Context, n NewConnection) (ModelConnection, error) {
	name := textcap.Line(n.Name, 60)
	base := strings.TrimRight(strings.TrimSpace(n.BaseURL), "/")
	key := strings.TrimSpace(n.APIKey)
	if name == "" || !slices.Contains(ProviderKinds, n.Provider) || !validModel(n.Model) || !ValidBaseURL(base) || !validKey(key) {
		return ModelConnection{}, ErrConnInvalid
	}
	if s.d.Secrets == nil {
		return ModelConnection{}, ErrNoKey
	}
	count, err := s.d.Q.CountAgentConnections(ctx)
	if err != nil {
		return ModelConnection{}, ErrStorage
	}
	if count >= MaxConnections {
		return ModelConnection{}, ErrConnLimit
	}
	return s.insertConnection(ctx, name, n.Provider, n.Model, base, key, count == 0)
}

func (s *Service) insertConnection(ctx context.Context, name, provider, model, base, key string, isDefault bool) (ModelConnection, error) {
	secretID, err := s.d.Secrets.Put(ctx, "", secrets.Secret{Kind: secrets.KindKey, Name: "Agent: " + name, Value: key, Private: true})
	if err != nil {
		return ModelConnection{}, ErrNoKey
	}
	id := ids.New("conn_")
	now := s.d.Now().Unix()
	def := int64(0)
	if isDefault {
		def = 1
	}
	if err := s.d.Q.InsertAgentConnection(ctx, db.InsertAgentConnectionParams{ID: id, Name: name, Provider: provider, Model: model, BaseUrl: base, SecretID: secretID, IsDefault: def, CreatedAt: now, UpdatedAt: now}); err != nil {
		_ = s.d.Secrets.Delete(ctx, secretID)
		return ModelConnection{}, ErrStorage
	}
	_ = s.d.Q.PromoteOldestAgentConnection(ctx)
	return s.Connection(ctx, id)
}

func (s *Service) Disconnect(ctx context.Context, id string) error {
	r, err := s.d.Q.GetAgentConnection(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrConnNotFound
	}
	if err != nil {
		return ErrStorage
	}
	if _, err := s.d.Q.DeleteAgentConnection(ctx, id); err != nil {
		return ErrStorage
	}
	if r.SecretID != "" && s.d.Secrets != nil {
		_ = s.d.Secrets.Delete(ctx, r.SecretID)
	}
	_ = s.d.Q.PromoteOldestAgentConnection(ctx)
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
	if r.SecretID == "" || s.d.Secrets == nil {
		return Target{}, ErrNoKey
	}
	key, err := s.d.Secrets.Value(ctx, r.SecretID, KeyReader)
	if err != nil || key == "" {
		return Target{}, ErrNoKey
	}
	p, err := s.d.Providers(connFromRow(r), key)
	if err != nil {
		return Target{}, err
	}
	return Target{Provider: p, Model: r.Model, Connection: r.ID}, nil
}

func (s *Service) Test(ctx context.Context, id string) (ModelConnection, error) {
	r, err := s.d.Q.GetAgentConnection(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return ModelConnection{}, ErrConnNotFound
	}
	if err != nil {
		return ModelConnection{}, ErrStorage
	}
	result := ""
	t, err := s.target(ctx, r)
	if err == nil {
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
			if !validModel(model) {
				model = "claude-sonnet-5-5"
			}
			base, _ := s.d.Q.GetSetting(ctx, "agent.baseUrl")
			if !ValidBaseURL(base) {
				base = ""
			}
			if _, err := s.insertConnection(ctx, "Anthropic API", ProviderAnthropic, model, base, strings.TrimSpace(key), true); err != nil {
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
