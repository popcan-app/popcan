//go:build it

package shelf_test

import (
	"fmt"
	"net/http"
	"net/url"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/packs"
	"github.com/popcan-app/popcan/internal/serverapps"
)

// TestITMore installs an app of the public list as the owner does: from the shop, through the check, with a yes. It says
// that the app starts, shows its page through the door, starts again and goes away, and nothing of what the app does.
func TestITMore(t *testing.T) {
	m := &machine{t: t}
	m.open(place{*homeAt, ""})
	m.call(http.MethodPost, "/packs/notice", map[string]int{"version": packs.NoticeVersion}, nil)
	var offer serverapps.ServerAppMoreOffered
	m.call(http.MethodGet, "/server-shelf/more/"+*app, nil, &offer)
	if offer.Checked || len(offer.Missing) > 0 {
		t.Fatalf("%+v", offer.ServerAppMore)
	}
	m.until("the engine", time.Minute, func() (bool, string) {
		out, err := exec.CommandContext(t.Context(), "podman", "--url", appsEngine, "info").CombinedOutput()
		return err == nil, string(out)
	})
	m.began = m.holds()
	var c serverapps.ServerAppCheck
	m.call(http.MethodPut, "/server-apps/"+*app+"/draft", offer.Files, &c)
	if len(c.Unanswered) > 0 {
		offer.Files.Answers = map[string]string{}
		for _, name := range c.Unanswered {
			t.Logf("asks for %s", name)
			offer.Files.Answers[name] = "x"
		}
		m.call(http.MethodPut, "/server-apps/"+*app+"/draft", offer.Files, &c)
	}
	if c.Plan == nil {
		t.Fatalf("no plan: %+v %v", c.Lines, c.Unanswered)
	}
	var done serverapps.ServerAppApplied
	m.call(http.MethodPost, "/server-apps/"+*app+"/apply", serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: true}, &done)
	m.job(*done.Job)
	m.shows(offer.Page, "after the installation")
	var j serverapps.ServerJob
	m.call(http.MethodPost, "/server-apps/"+*app+"/restart", nil, &j)
	m.job(j)
	m.shows(offer.Page, "after a restart")
	for line := range strings.SplitSeq(m.run("podman", "--url", appsEngine, "stats", "--no-stream", "--format", "{{.Name}} {{.MemUsage}}"), "\n") {
		t.Log(line)
	}
	m.signIn()
	m.call(http.MethodDelete, "/server-apps/"+*app+"?data=true", nil, &j)
	m.job(j)
	m.nothingLeft()
}

// shows waits until the page of the app answers with a page of its own, followed through its redirects.
func (m *machine) shows(page bool, when string) {
	m.t.Helper()
	m.whole(when)
	if !page {
		return
	}
	v := m.enter(map[string]string{})
	m.until("the page "+when, 3*time.Minute, func() (bool, string) {
		at := m.detail().Opens
		for range 6 {
			res, b := v.do(http.MethodGet, at, nil, "")
			next, err := url.Parse(res.Header.Get("Location"))
			if res.StatusCode >= 300 && res.StatusCode < 400 && err == nil {
				at = res.Request.URL.ResolveReference(next).String()
				continue
			}
			said := fmt.Sprintf("%d %s, %d bytes, %.80q", res.StatusCode, res.Header.Get("Content-Type"), len(b), title(b))
			if res.StatusCode == http.StatusOK && strings.HasPrefix(strings.ToLower(res.Header.Get("Content-Type")), "text/html") {
				m.t.Log("the page " + when + ": " + said)
				return true, said
			}
			return false, said
		}
		return false, "it leads around in circles"
	})
}

func title(page string) string {
	_, after, _ := strings.Cut(page, "<title")
	_, after, _ = strings.Cut(after, ">")
	in, _, _ := strings.Cut(after, "</title>")
	return strings.TrimSpace(in)
}
