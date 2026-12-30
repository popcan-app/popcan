package app

import (
	"bytes"
	"compress/zlib"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// TestAFilledFileShowsItsValueToNobody goes from files an agent writes to the app that runs with them, back to their first
// version, and looks for the password in all that is kept and answered on the way.
func TestAFilledFileShowsItsValueToNobody(t *testing.T) {
	t.Parallel()
	const value = "a-value-nobody-may-see"
	e := newServerAgent(t, serverScopes...)
	said := &strings.Builder{}
	tool := func(name string, args, into any) string {
		t.Helper()
		text := e.tool(name, args, into)
		said.WriteString(text)
		return text
	}
	send := func(method, path, body string, into any) {
		t.Helper()
		code, text := e.send(e.owner, method, "/api/v1/server-apps/notes"+path, body)
		said.WriteString(text)
		if code != http.StatusOK {
			t.Fatal(path, code, text)
		}
		if into != nil {
			if err := json.Unmarshal([]byte(text), into); err != nil {
				t.Fatal(err)
			}
		}
	}
	const compose = `name: notes
services:
  web:
    image: example.org/notes:1
    volumes: ["./files:/etc/notes"]
x-popcan:
  version: 1
  web: {service: web, port: 80}
  secrets: {TOKEN: {ask: "The key of your account"}}
  fill: [files/token.conf]
`
	write := func(files ...string) serverapps.ServerAppPlan {
		t.Helper()
		list := []map[string]string{}
		for i := 0; i < len(files); i += 2 {
			list = append(list, map[string]string{"path": "server/notes/" + files[i], "content": files[i+1]})
		}
		tool("workspace_edit", map[string]any{"files": list}, nil)
		var c struct{ Plan *serverapps.ServerAppPlan }
		if text := tool("server_app_draft", map[string]any{"app": "notes"}, &c); c.Plan == nil {
			t.Fatal(text)
		}
		return *c.Plan
	}
	first := write("compose.yaml", compose, "files/token.conf", "token=$TOKEN\n", "files/page.html", "one\n")
	since := func(want int, patch string) {
		t.Helper()
		var d serverapps.ServerAppDiff
		send(http.MethodGet, "/history/diff?from=runs", "", &d)
		if len(d.Files) != want || !slices.ContainsFunc(d.Files, func(f serverapps.ServerAppFileDiff) bool { return strings.Contains(f.Patch, patch) }) {
			t.Fatalf("%+v", d)
		}
	}
	since(3, "+one\n")
	send(http.MethodPost, "/apply", `{"plan":"`+first.Hash+`","yes":true,"secrets":{"TOKEN":"`+value+`"}}`, nil)
	if is := e.ended("notes"); is.State != serverapps.Running {
		t.Fatalf("%+v", is)
	}

	second := write("files/page.html", "two\n")
	if !second.NeedsMe || len(second.Changes) == 0 {
		t.Fatalf("a changed file of an app with a password needs nobody: %+v", second)
	}
	if out := e.apply("notes", second.Hash); !out.Asks || out.Job != nil {
		t.Fatalf("%+v", out)
	}
	if got := tool("server_apps", map[string]any{"app": "notes", "files": true}, nil); !strings.Contains(got, "token.conf") {
		t.Fatal("an agent does not hear of the files", got)
	}
	tool("server_app_log", map[string]any{"app": "notes"}, nil)

	var h serverapps.ServerAppHistory
	send(http.MethodGet, "/history", "", &h)
	if len(h.Versions) != 2 || !h.Versions[0].Newest || h.Versions[0].Runs || !h.Versions[1].Runs || strings.Join(h.Versions[0].Files, " ") != "files/page.html" {
		t.Fatalf("%+v", h)
	}
	var d serverapps.ServerAppDiff
	send(http.MethodGet, "/history/diff", "", &d)
	if len(d.Files) != 1 || !strings.Contains(d.Files[0].Patch, "-one\n+two\n") {
		t.Fatalf("%+v", d)
	}
	var c serverapps.ServerAppCheck
	send(http.MethodPost, "/history/back", `{"version":"`+h.Versions[1].Version+`"}`, &c)
	if c.Plan == nil || c.Plan.Hash != first.Hash {
		t.Fatalf("%+v", c.Plan)
	}
	var files serverapps.ServerAppOwnFiles
	send(http.MethodGet, "/files", "", &files)
	if len(files.Files) != 2 || !files.Files[1].Fill || !files.Files[0].Used {
		t.Fatalf("%+v", files)
	}
	send(http.MethodPost, "/files/change", `{"base":"`+files.Version+`","changes":[{"do":"rename","path":"page.html","to":"index.html"}]}`, &c)
	if c.Plan == nil || c.Plan.Hash == first.Hash {
		t.Fatalf("%+v", c)
	}
	send(http.MethodGet, "/files", "", &files)
	send(http.MethodPost, "/files/change", `{"base":"`+files.Version+`","changes":[{"do":"put","path":"unused.txt","text":"later\n"}]}`, &c)
	since(3, "+later\n")
	if code, text := e.send(e.owner, http.MethodPost, "/api/v1/server-apps/notes/files/change", `{"base":"`+files.Version+`","changes":[{"do":"remove","path":"index.html"}]}`); code != http.StatusConflict || !strings.Contains(text, "changed") {
		t.Fatal(code, text)
	}
	send(http.MethodGet, "/export?answers=true", "", nil)
	send(http.MethodGet, "/files/content?path=index.html", "", nil)
	if !strings.HasSuffix(said.String(), "one\n") {
		t.Error("the file is another")
	}
	for path, want := range map[string]int{"/files/content?path=../compose.yaml": http.StatusNotFound, "/data?path=../other": http.StatusUnprocessableEntity} {
		if code, text := e.send(e.owner, http.MethodGet, "/api/v1/server-apps/notes"+path, ""); code != want {
			t.Error(path, code, text)
		}
	}
	var u serverapps.ServerAppDataUpload
	send(http.MethodPost, "/data/uploads", `{"path":"films/one","size":3}`, &u)
	if code, text := e.send(e.owner, http.MethodPatch, "/api/v1/server-apps/notes/data/uploads/"+u.ID+"?at=0", "abc"); code != http.StatusOK {
		t.Fatal(code, text)
	}
	send(http.MethodPost, "/data/uploads/"+u.ID+"/finish", "", nil)

	if strings.Contains(said.String(), value) {
		t.Error("an answer has the value")
	}
	for _, f := range d.Files {
		if strings.Contains(f.Patch, value) {
			t.Error("a difference has the value")
		}
	}
	row, err := e.a.Store.Q.ServerAppGet(t.Context(), "notes")
	if err != nil {
		t.Fatal(err)
	}
	p, err := e.a.Store.Q.ServerAppPlansOf(t.Context(), row.Machine)
	if err != nil || len(p) == 0 {
		t.Fatal(p, err)
	}
	for _, plan := range p {
		if _, err := spec.Decode([]byte(plan)); err != nil || strings.Contains(plan, value) {
			t.Error("a plan has the value", err)
		}
	}
	err = filepath.WalkDir(e.a.Config.DataDir, func(name string, f fs.DirEntry, err error) error {
		if err != nil || !f.Type().IsRegular() {
			return err
		}
		b, err := os.ReadFile(name)
		if z, bad := zlib.NewReader(bytes.NewReader(b)); bad == nil {
			b, _ = io.ReadAll(z)
		}
		if err == nil && strings.Contains(string(b), value) {
			t.Error("the value lies in", name)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}
