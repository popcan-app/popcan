package apitest

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/auth"
	_ "github.com/popcan-app/popcan/internal/auth/authtest" // passwords cost seconds under the race detector
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

type Env struct {
	T      *testing.T
	Store  *store.Store
	Auth   *auth.Service
	API    *api.Server
	Server *httptest.Server
	Token  string
}

func New(t *testing.T) *Env {
	t.Helper()
	return open(t, ":memory:")
}

func NewFile(t *testing.T) *Env {
	t.Helper()
	return open(t, filepath.Join(t.TempDir(), "popcan.db"))
}

func open(t *testing.T, path string) *Env {
	t.Helper()
	st, err := store.Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	a := auth.New(st.Q, time.Now)
	e := &Env{T: t, Store: st, Auth: a, API: api.New(a)}
	t.Cleanup(func() {
		if e.Server != nil {
			e.Server.Close()
		}
		_ = st.Close()
	})
	return e
}

func (e *Env) Start() {
	e.Server = httptest.NewServer(e.API.Mux)
}

type owner struct {
	row     db.Owner
	session db.Session
	token   string
}

// setUp makes the owner once per process.
var setUp = sync.OnceValues(func() (owner, error) {
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		return owner{}, err
	}
	defer func() { _ = st.Close() }()
	a := auth.New(st.Q, time.Now)
	setup, err := a.NewSetupToken(ctx, auth.PurposeSetup, time.Hour)
	if err != nil {
		return owner{}, err
	}
	var o owner
	if o.token, err = a.Setup(ctx, setup, "Owner", Password, ""); err != nil {
		return owner{}, err
	}
	if o.row, err = st.Q.GetOwner(ctx); err != nil {
		return owner{}, err
	}
	o.session, err = st.Q.GetSession(ctx, auth.HashToken(o.token))
	return o, err
})

const Password = "correct horse battery"

// Owner signs in an owner with Password.
func (e *Env) Owner() string {
	e.T.Helper()
	e.Token = SetUp(e.T, e.Store)
	return e.Token
}

// SetUp puts the owner into st and answers the token of his session.
func SetUp(t *testing.T, st *store.Store) string {
	t.Helper()
	o, err := setUp()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := st.Q.CreateOwner(ctx, db.CreateOwnerParams{Name: o.row.Name, PasswordHash: o.row.PasswordHash, WebauthnID: o.row.WebauthnID, CreatedAt: o.row.CreatedAt}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	if err := st.Q.CreateSession(ctx, db.CreateSessionParams{TokenHash: o.session.TokenHash, CreatedAt: now, ExpiresAt: now + o.session.ExpiresAt - o.session.CreatedAt, UserAgent: o.session.UserAgent}); err != nil {
		t.Fatal(err)
	}
	return o.token
}

func (e *Env) Do(method, path, body string) (int, string) {
	e.T.Helper()
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(e.T.Context(), method, e.Server.URL+path, r)
	if err != nil {
		e.T.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if e.Token != "" {
		req.Header.Set("Authorization", "Bearer "+e.Token)
	}
	res, err := e.Server.Client().Do(req)
	if err != nil {
		e.T.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}
