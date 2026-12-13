package apitest

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/store"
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

func (e *Env) Owner() string {
	e.T.Helper()
	ctx := context.Background()
	tok, err := e.Auth.NewSetupToken(ctx, auth.PurposeSetup, time.Hour)
	if err != nil {
		e.T.Fatal(err)
	}
	s, err := e.Auth.Setup(ctx, tok, "Owner", "correct horse battery", "")
	if err != nil {
		e.T.Fatal(err)
	}
	e.Token = s
	return s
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
