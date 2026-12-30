package vault

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
)

func TestTheOwnerGetsBackWhatATokenOverwroteOrDeleted(t *testing.T) {
	t.Parallel()
	e := apitest.New(t)
	signedIn := &signIns{time.Now()}
	svc := New(e.Store, NewKeyring(KeyPath(t.TempDir())), time.Now, func(string) string { return "" })
	Register(e.API, svc, signedIn, func(context.Context) time.Duration { return time.Minute }, time.Now)
	e.Start()
	owner := e.Owner()
	do := func(want int, method, path, body string, out any) string {
		t.Helper()
		code, b := e.Do(method, "/api/v1/"+path, body)
		if code != want {
			t.Fatalf("%s %s: %d %s", method, path, code, b)
		}
		if out != nil {
			if err := json.Unmarshal([]byte(b), out); err != nil {
				t.Fatal(err)
			}
		}
		return b
	}
	var shop, theirs StashEntry
	do(200, http.MethodPost, "stash", `{"kind":"login","name":"Shop","value":"first-password"}`, &shop)
	_, tok, err := e.Auth.CreateAPIToken(t.Context(), "bot", []string{"*"})
	if err != nil {
		t.Fatal(err)
	}
	e.Token = tok
	do(200, http.MethodPost, "stash", `{"kind":"login","name":"Forum","value":"forum-password"}`, &theirs)
	do(200, http.MethodPut, "stash/"+shop.ID, `{"kind":"login","version":1,"name":"Shop","value":"second-password"}`, nil)
	do(204, http.MethodDelete, "stash/"+theirs.ID, "", nil)

	e.Token = owner
	earlier := "stash/" + shop.ID + "/earlier"
	var list struct {
		Items []StashEarlier `json:"items"`
	}
	b := do(200, http.MethodGet, earlier, "", &list)
	if len(list.Items) != 1 || list.Items[0].By.Kind != byClient || strings.Join(list.Items[0].Parts, " ") != PartPassword || strings.Contains(b, "first-password") {
		t.Fatal(b)
	}
	one := earlier + "/" + list.Items[0].ID
	calls := []struct{ method, path string }{{http.MethodPost, one + "/reveal"}, {http.MethodPost, one + "/restore"}, {http.MethodDelete, one}}

	e.Token = tok
	for _, c := range append(calls, struct{ method, path string }{http.MethodGet, earlier}) {
		if b := do(403, c.method, c.path, "", nil); strings.Contains(b, "first-password") {
			t.Fatal(b)
		}
	}
	if b := do(200, http.MethodGet, "stash/"+shop.ID, "", nil); strings.Contains(b, "first-password") || strings.Contains(b, list.Items[0].ID) {
		t.Fatal(b)
	}
	e.Token = owner
	signedIn.at = time.Now().Add(-time.Hour)
	for _, c := range calls {
		do(428, c.method, c.path, "", nil)
	}
	signedIn.at = time.Now()

	var sec StashSecret
	do(200, http.MethodPost, one+"/reveal", "", &sec)
	if sec.Value != "first-password" {
		t.Fatal("another value")
	}
	do(200, http.MethodPost, one+"/restore", "", nil)
	do(200, http.MethodPost, "stash/"+shop.ID+"/reveal", "", &sec)
	if sec.Value != "first-password" {
		t.Fatal("not brought back")
	}
	var gone struct {
		Items []StashDeleted `json:"items"`
	}
	do(200, http.MethodGet, "stash-deleted", "", &gone)
	if len(gone.Items) != 1 || gone.Items[0].GoneAt-gone.Items[0].DeletedAt != 30*24*3600 {
		t.Fatalf("%+v", gone.Items)
	}
	do(200, http.MethodPost, "stash-deleted/"+theirs.ID+"/restore", "", nil)
	do(200, http.MethodPost, "stash/"+theirs.ID+"/reveal", "", &sec)
	if sec.Value != "forum-password" {
		t.Fatal("a deleted login came back without its password")
	}
}
