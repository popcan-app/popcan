package backup

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
)

func TestAPI(t *testing.T) {
	t.Parallel()
	e := apitest.New(t)
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	svc := New(e.Store.DB, e.Store.Q, t.TempDir(), func() time.Time { return now })
	r := onto(t, svc, e.Store, svc.data, &clock{now})
	h := &handset{r: r, dir: t.TempDir(), peers: map[string]*uint32{}}
	r.fake.Volumes = h.dir
	h.write("x")
	r.SetPhone(h)
	si := &signIns{at: now}
	Register(e.API, r.Popcan, si, func(context.Context) time.Duration { return 10 * time.Minute })
	e.Start()
	e.Owner()
	owner := e.Token
	_, token, _ := e.Auth.CreateAPIToken(t.Context(), "agent", []string{"backups.*"})
	do := func(as, method, path, body string, want int) string {
		t.Helper()
		e.Token = as
		c, b := e.Do(method, "/api/v1/"+path, body)
		if c != want && (want != 200 || c != 204) {
			t.Fatalf("%s %s: %d %s", method, path, c, b)
		}
		return b
	}
	do(token, http.MethodPost, "backups", "", 403)

	var it BackupItem
	if b := do(owner, http.MethodPost, "backups", "", 200); json.Unmarshal([]byte(b), &it) != nil || it.Status != "running" {
		t.Fatal(b)
	}
	svc.Wait()
	if b := do(token, http.MethodGet, "backups", "", 200); strings.Count(b, `"trigger":`) != 1 {
		t.Fatal(b)
	}
	if b := do(token, http.MethodGet, "backups-status", "", 200); !strings.Contains(b, `"phoneCount":1`) {
		t.Fatal(b)
	}
	si.at = now.Add(-time.Hour)
	do(owner, http.MethodPost, "backups/"+it.ID+"/restore", "", http.StatusPreconditionRequired)
	si.at = now
	for _, x := range [][3]string{{http.MethodPost, "/restore", ""}, {http.MethodDelete, "", ""}, {http.MethodPut, "/pin", `{"pinned":true}`}} {
		do(token, x[0], "backups/"+it.ID+x[1], x[2], 403)
	}
	do(owner, http.MethodPost, "backups/"+it.ID+"/restore", "", 200)
	svc.Wait()
	if b := do(owner, http.MethodGet, "backups-status", "", 200); !strings.Contains(b, `"lastRestore":{`) || strings.Contains(b, `"restoring"`) {
		t.Fatal(b)
	}
	do(owner, http.MethodPut, "backups/"+it.ID+"/pin", `{"pinned":true}`, 200)
	do(owner, http.MethodDelete, "backups/"+it.ID, "", 409)
	do(owner, http.MethodPut, "backups/"+it.ID+"/pin", `{"pinned":false}`, 200)
	do(owner, http.MethodDelete, "backups/"+it.ID, "", 200)
	do(owner, http.MethodGet, "backups/bk_nope", "", 404)
	do(token, http.MethodPut, "backups-phone-plan", `{"preset":"full","schedule":"","places":["here"]}`, 403)
	do(owner, http.MethodPut, "backups-phone-plan", `{"preset":"full","schedule":"","places":["here"]}`, 200)
	if b := do(token, http.MethodGet, "backups-phone-plan", "", 200); !strings.Contains(b, `"preset":"full"`) {
		t.Fatal(b)
	}
}
