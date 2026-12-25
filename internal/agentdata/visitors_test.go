package agentdata_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agentdata"
	"github.com/popcan-app/popcan/internal/api/apitest"
)

func TestRowsSayWhenVisitorsWroteThem(t *testing.T) {
	t.Parallel()
	e := apitest.New(t)
	st := agentdata.New(t.TempDir(), time.Now).WithPolicies(e.Store.Q)
	t.Cleanup(func() { _ = st.Close() })
	agentdata.Register(e.API, st)
	e.Start()
	e.Owner()
	for kind, marked := range map[string]bool{agentdata.KindPage: true, "skill": false} {
		o := agentdata.Owner{Kind: kind, ID: "poll"}
		for _, q := range []string{"CREATE TABLE votes (name TEXT)", "INSERT INTO votes VALUES ('Sam')"} {
			if _, err := st.Exec(t.Context(), o, "main", q, nil, agentdata.ModeWrite); err != nil {
				t.Fatal(err)
			}
		}
		file := "/api/v1/agentdata/" + kind + "/poll/files/main"
		for path, body := range map[string]string{file + "/tables/votes/rows": "", file + "/query": `{"sql":"SELECT name FROM votes"}`} {
			method := http.MethodGet
			if body != "" {
				method = http.MethodPost
			}
			c, b := e.Do(method, path, body)
			if c != http.StatusOK || !strings.Contains(b, `"rows":[["Sam"]]`) || strings.Contains(b, `"fromVisitors":true`) != marked {
				t.Errorf("%s: %d %s", path, c, b)
			}
		}
		r, err := http.NewRequestWithContext(t.Context(), http.MethodGet, e.Server.URL+file+"/export", nil)
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Authorization", "Bearer "+e.Token)
		res, err := e.Server.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != http.StatusOK || (res.Header.Get("X-From-Visitors") == "true") != marked {
			t.Errorf("%s export: %d %v", kind, res.StatusCode, res.Header)
		}
	}
}
