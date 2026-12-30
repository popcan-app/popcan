package app

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/packs"
)

func TestAPackOfAServerAppIsAddedWithoutAModel(t *testing.T) {
	t.Parallel()
	s, k := newOwnEnv(t, usual(nil))
	s.set("serverapps.shopNotice", "0")
	at := packsAt + "/community/" + mealApp
	view := func() (v packs.View) {
		t.Helper()
		if err := json.Unmarshal([]byte(s.get(s.owner, at)), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	v := view()
	if v.State != packs.Free || v.Fits != "" && v.Fits != "processor" {
		t.Fatalf("%+v", v)
	}
	if v.Fits != "" {
		t.Skip("the app does not run on this processor")
	}
	if c, b := s.signInEnv.ask(s.owner, http.MethodPost, packsAt+"/notice", `{"version":1}`); c != http.StatusOK {
		t.Fatal(c, b)
	}
	yes, _ := json.Marshal(packs.Yes{Digest: v.Digest, CardHash: v.CardHash})
	if c, b := s.signInEnv.ask(s.owner, http.MethodPost, at+"/add", string(yes)); c != http.StatusOK {
		t.Fatal(c, b)
	}
	for end := time.Now().Add(40 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if v = view(); v.State != packs.Adding {
			break
		}
	}
	if v.State != packs.Added || v.Installed != v.Header.Version {
		t.Fatalf("%+v\n%s", v, s.log)
	}
	if heard := s.agent.all(); len(heard) != 0 || k.password == "MyPassword" {
		t.Errorf("a model was called %d times, password %q", len(heard), k.password)
	}
	if c, b := s.signInEnv.ask(s.owner, http.MethodDelete, at+"?data=true", ""); c >= 300 {
		t.Fatal(c, b)
	}
	if v = view(); v.State != packs.Free {
		t.Fatalf("%+v", v)
	}
}
