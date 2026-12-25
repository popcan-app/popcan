package app

import (
	"net/http"
	"testing"

	"github.com/popcan-app/popcan/internal/home"
	"github.com/popcan-app/popcan/internal/shell"
	"github.com/popcan-app/popcan/internal/tasks"
)

func TestTheShellTellsATokenOnlyWhatItMayRead(t *testing.T) {
	t.Parallel()
	e := newAccessEnv(t)
	e.approve()
	var task tasks.Task
	if c := e.do(e.owner, http.MethodPost, "/api/v1/tasks", `{"name":"A private task","kind":"script","ref":"parcel#plain","enabled":true,"cron":"0 3 * * *"}`, &task); c != http.StatusOK {
		t.Fatal(c)
	}
	read := func(token string) shell.Status {
		t.Helper()
		var st shell.Status
		if c := e.do(token, http.MethodGet, "/api/v1/shell", "", &st); c != http.StatusOK {
			t.Fatal(c)
		}
		return st
	}
	if st := read(e.owner); len(st.Counts) != 7 || len(st.Activity.Scheduled) != 1 {
		t.Fatalf("the owner: %+v", st)
	}
	_, bare := e.token("shell.read", "widgets.read")
	if st := read(bare); len(st.Counts) != 0 || len(st.Activity.Scheduled) != 0 {
		t.Errorf("a token that may read the shell alone: %+v", st)
	}
	_, some := e.token("shell.read", "inbox.read", "tasks.read", "widgets.read")
	if st := read(some); len(st.Counts) != 2 || len(st.Activity.Scheduled) != 1 {
		t.Errorf("a token with the Inbox and tasks: %+v", st)
	}
	for name, c := range map[string]struct {
		token string
		want  int
	}{"bare": {bare, 0}, "some": {some, 1}} {
		var w home.HomeWidgets
		if code := e.do(c.token, http.MethodGet, "/api/v1/home/widgets", "", &w); code != http.StatusOK || len(w.Items)+len(w.Hidden) != c.want {
			t.Errorf("%s: %d %+v", name, code, w)
		}
	}
}
