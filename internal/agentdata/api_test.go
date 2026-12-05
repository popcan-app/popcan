package agentdata_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agentdata"
	"github.com/popcan-app/popcan/internal/api/apitest"
)

func TestPolicyAndAPI(t *testing.T) {
	e := apitest.New(t)
	st := agentdata.New(t.TempDir(), func() time.Time { return time.Unix(1000, 0) }).WithPolicies(e.Store.Q)
	t.Cleanup(func() { _ = st.Close() })
	agentdata.Register(e.API, st)
	e.Start()
	e.Owner()
	ctx := t.Context()
	o := agentdata.Owner{Kind: "skill", ID: "greenleaf"}
	if _, err := st.Exec(ctx, o, "main", "CREATE TABLE offers (id INTEGER PRIMARY KEY, title TEXT)", nil, agentdata.ModeWrite); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Exec(ctx, o, "main", "INSERT INTO offers (title) VALUES (?)", []any{"Milk"}, agentdata.ModeWrite); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		method, path, body string
		code               int
		contains           string
	}{
		{http.MethodGet, "/api/v1/agentdata", "", 200, `"greenleaf"`},
		{http.MethodGet, "/api/v1/agentdata/skill/greenleaf/files/main/tables", "", 200, `"offers"`},
		{http.MethodGet, "/api/v1/agentdata/skill/greenleaf/files/main/tables/offers/rows?limit=10", "", 200, `"Milk"`},
		{http.MethodGet, "/api/v1/agentdata/skill/greenleaf/files/main/tables/missing/rows", "", 404, ""},
		{http.MethodPost, "/api/v1/agentdata/skill/greenleaf/files/main/query", `{"sql":"SELECT count(*) AS n FROM offers"}`, 200, `"n"`},
		{http.MethodPost, "/api/v1/agentdata/skill/greenleaf/files/main/query", `{"sql":"DELETE FROM offers"}`, 403, ""},
		{http.MethodPost, "/api/v1/agentdata/skill/greenleaf/files/main/query", `{"sql":"ATTACH DATABASE '/etc/x' AS x"}`, 403, ""},
		{http.MethodGet, "/api/v1/agentdata/skill/..%2Fetc/files/main/tables", "", 422, ""},
		{http.MethodGet, "/api/v1/agentdata/skill/greenleaf/files/no-such/tables", "", 422, ""},
		{http.MethodGet, "/api/v1/agentdata/skill/greenleaf/policy", "", 200, `"ownerWrites":true`},
		{http.MethodPut, "/api/v1/agentdata/skill/greenleaf/policy", `{"ownerWrites":true,"ownerSchema":false,"othersRead":false}`, 200, `"ownerSchema":false`},
	}
	for _, c := range cases {
		code, body := e.Do(c.method, c.path, c.body)
		if code != c.code || !strings.Contains(body, c.contains) {
			t.Errorf("%s %s: %d %s", c.method, c.path, code, body)
		}
	}
	if _, err := st.Exec(ctx, o, "main", "DROP TABLE offers", nil, agentdata.ModeWrite); !errors.Is(err, agentdata.ErrDenied) {
		t.Fatal("schema change allowed after the owner turned it off", err)
	}
	if _, err := st.Exec(ctx, o, "main", "INSERT INTO offers (title) VALUES ('Bread')", nil, agentdata.ModeWrite); err != nil {
		t.Fatal(err)
	}
	if err := st.KVSet(ctx, o, "k", json.RawMessage(`1`), "skill:greenleaf"); err != nil {
		t.Fatal("kv broke without schema rights", err)
	}
	if _, err := st.SetPolicy(ctx, o, agentdata.Policy{OwnerWrites: false}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Exec(ctx, o, "main", "INSERT INTO offers (title) VALUES ('Eggs')", nil, agentdata.ModeData); !errors.Is(err, agentdata.ErrDenied) {
		t.Fatal("write allowed after the owner turned writes off", err)
	}
	_, tok, _ := e.Auth.CreateAPIToken(ctx, "t", []string{"data.read", "data.write"})
	e.Token = tok
	if code, _ := e.Do(http.MethodPut, "/api/v1/agentdata/skill/greenleaf/policy", `{"ownerWrites":true,"ownerSchema":true,"othersRead":false}`); code != 403 {
		t.Fatal("a token changed a data policy", code)
	}
	if code, _ := e.Do(http.MethodDelete, "/api/v1/agentdata/skill/greenleaf", ""); code != 403 {
		t.Fatal("a token reset data", code)
	}
}
