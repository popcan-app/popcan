package publish_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/closedlist"
	"github.com/popcan-app/popcan/internal/publish"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/sendlimits"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store/db"
)

type lists struct {
	got    []closedlist.Caller
	answer closedlist.Answer
	err    error
	limits map[string]sendlimits.SendLimitSet
}

func (l *lists) Call(_ context.Context, c closedlist.Caller, _ string, _ json.RawMessage) (closedlist.Answer, error) {
	l.got = append(l.got, c)
	return l.answer, l.err
}

func (l *lists) SetTask(_ context.Context, id string, set sendlimits.SendLimitSet) error {
	l.limits[id] = set
	return nil
}

func (e *env) functions(name, version, functions, hosts string) {
	e.t.Helper()
	if err := e.q.PutPublicPage(e.t.Context(), db.PutPublicPageParams{
		Name: name, Version: version, Title: "T", Functions: functions, Hosts: hosts, Bookings: "{}", Shared: "[]", Browser: "b", Server: "SERVER HALF " + version,
	}); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) post(address, from, body string, head map[string]string) (int, string, http.Header) {
	e.t.Helper()
	r := httptest.NewRequestWithContext(e.t.Context(), http.MethodPost, address, strings.NewReader(body))
	r.RemoteAddr = from
	r.Header.Set("Content-Type", "application/json")
	for k, v := range head {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	e.svc.Handler().ServeHTTP(w, r)
	b, err := io.ReadAll(w.Result().Body)
	if err != nil {
		e.t.Fatal(err)
	}
	return w.Code, string(b), w.Result().Header
}

const visitorAt = "198.51.100.7:4000"

func called(t *testing.T) (*env, *lists, string) {
	t.Helper()
	e := newEnv(t)
	l := &lists{answer: closedlist.Answer{Status: runs.StatusDone, Result: json.RawMessage(`[1]`)}, limits: map[string]sendlimits.SendLimitSet{}}
	e.svc.Open(l, l)
	e.functions("poll", "v1", `[{"name":"vote","needs":["db","net"],"mutates":true},{"name":"read","needs":["db"]}]`, `["api.example.com"]`)
	return e, l, e.publish("poll", "v1", readable("poll")).URL
}

func TestACallCarriesThePublishedRightsAndNothingOfTheRequest(t *testing.T) {
	t.Parallel()
	e, l, at := called(t)
	code, body, head := e.post(at+"/call/vote", visitorAt, `{}`, map[string]string{"Cookie": "popcan_session=x", "Authorization": "Bearer pc_x"})
	if code != http.StatusOK || body != `[1]` || len(head.Values("Set-Cookie")) != 0 || head.Get("Cache-Control") != "no-store" {
		t.Fatalf("%d %s %v", code, body, head)
	}
	c := l.got[0]
	if c.Kind != skills.CallerVisitor || c.List != "page:poll" || strings.Contains(c.ID, "198.51") || len(c.Tools) != 2 || c.Limits.PerCaller != publish.VisitorPerMinute {
		t.Fatalf("%+v", c)
	}
	if r := c.Tools[0].Rights; c.Tools[0].Function != "public/poll#vote" || !slices.Equal(r.Needs, []string{"db", "net"}) || !slices.Equal(r.Hosts, []string{"api.example.com"}) || !r.Mutates {
		t.Fatalf("%+v", c.Tools[0])
	}
	if r := c.Tools[1].Rights; len(r.Hosts) != 0 || r.Mutates {
		t.Fatalf("a function without the network got its sites: %+v", r)
	}
	if set := l.limits["page:poll"]; set.SMS.Day == nil || *set.SMS.Day != publish.PageSends || set.Mail.Day == nil {
		t.Fatalf("%+v", set)
	}
	e.post(at+"/call/vote", "198.51.100.7:9999", `{}`, nil)
	e.post(at+"/call/vote", "198.51.100.8:4000", `{}`, nil)
	if l.got[1].ID != c.ID || l.got[2].ID == c.ID {
		t.Fatal("visitors are not told apart by their address")
	}
}

func TestWhatIsNoCallIsA404(t *testing.T) {
	t.Parallel()
	e, l, at := called(t)
	draft, err := e.svc.Preview(t.Context(), "poll")
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		at   string
		head map[string]string
	}{
		"a page nobody published": {origin + "/none/call/vote", nil},
		"a preview":               {draft + "call/vote", nil},
		"no function":             {at + "/call/", nil},
		"no call at all":          {at + "/", nil},
		"another site":            {at + "/call/vote", map[string]string{"Origin": "https://evil.example"}},
		"an opaque origin":        {at + "/call/vote", map[string]string{"Origin": "null"}},
		"a form":                  {at + "/call/vote", map[string]string{"Content-Type": "text/plain"}},
		"the panel's host":        {"https://panel.example/poll/call/vote", nil},
	} {
		if code, _, _ := e.post(tc.at, visitorAt, `{}`, tc.head); code != http.StatusNotFound || len(l.got) != 0 {
			t.Errorf("%s: %d, %d calls", name, code, len(l.got))
		}
	}
	if err := e.svc.Withdraw(t.Context(), "poll"); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := e.post(at+"/call/vote", visitorAt, `{}`, nil); code != http.StatusNotFound || len(l.got) != 0 {
		t.Error("a withdrawn page still answers", code)
	}
}

func TestFailuresTellAVisitorNothing(t *testing.T) {
	t.Parallel()
	e, l, at := called(t)
	const secret = "the key of api.example.com at /data/popcan.db"
	for name, tc := range map[string]struct {
		answer closedlist.Answer
		err    error
		code   int
		body   string
		after  bool
	}{
		"failed":        {closedlist.Answer{Status: runs.StatusFailed, Error: secret, Run: "run_1", Failure: &skills.Failure{Message: secret}}, nil, 500, "failed", false},
		"still going":   {closedlist.Answer{Status: runs.StatusRunning, Run: "run_1"}, nil, 503, "later", false},
		"timed out":     {closedlist.Answer{Status: runs.StatusTimedOut, Error: secret}, nil, 503, "later", false},
		"waits":         {closedlist.Answer{Status: runs.StatusWaiting, Run: "run_1"}, nil, 503, "later", false},
		"bad input":     {closedlist.Answer{}, errors.Join(closedlist.ErrArgs, errors.New(secret)), 400, "input", false},
		"too often":     {closedlist.Answer{}, closedlist.ErrTooFast, 429, "often", true},
		"day is full":   {closedlist.Answer{}, closedlist.ErrDayFull, 429, "day", true},
		"busy":          {closedlist.Answer{}, closedlist.ErrBusy, 503, "later", false},
		"for the owner": {closedlist.Answer{}, closedlist.ErrOwner, 503, "later", false},
		"any other":     {closedlist.Answer{}, errors.New(secret), 503, "later", false},
	} {
		l.answer, l.err = tc.answer, tc.err
		code, body, head := e.post(at+"/call/vote", visitorAt, `{}`, nil)
		if code != tc.code || body != `{"error":"`+tc.body+`"}` || (head.Get("Retry-After") != "") != tc.after {
			t.Errorf("%s: %d %s %v", name, code, body, head)
		}
	}
	n := len(l.got)
	if code, _, _ := e.post(at+"/call/vote", visitorAt, `"`+strings.Repeat("a", closedlist.MaxArgsBytes)+`"`, nil); code != http.StatusBadRequest || len(l.got) != n {
		t.Error("too much was read", code)
	}
}

func TestOnlyTheVersionTheOwnerPreviewedIsPublished(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.build("poll", "v1")
	if _, err := e.svc.Publish(t.Context(), "poll", "v1", true, nil, nil); !errors.Is(err, publish.ErrUnseen) {
		t.Fatalf("nobody looked at it: %v", err)
	}
	at, err := e.svc.Preview(t.Context(), "poll")
	if err != nil {
		t.Fatal(err)
	}
	e.build("poll", "v2")
	e.shows(at, "v1")
	if _, err := e.svc.Publish(t.Context(), "poll", "v2", true, nil, nil); !errors.Is(err, publish.ErrUnseen) {
		t.Fatalf("the owner saw another version: %v", err)
	}
	if _, err := e.svc.Publish(t.Context(), "poll", "v1", true, nil, nil); !errors.Is(err, publish.ErrChanged) {
		t.Fatalf("the workspace moved on: %v", err)
	}
	if l, err := e.svc.List(t.Context()); err != nil || l.Pages[0].Previewed || l.Pages[0].Published != 0 {
		t.Fatalf("%+v %v", l, err)
	}
	if at, err = e.svc.Preview(t.Context(), "poll"); err != nil {
		t.Fatal(err)
	}
	if e.ask(http.MethodHead, at, nil).StatusCode != http.StatusOK {
		t.Fatal("no preview")
	}
	if l, err := e.svc.List(t.Context()); err != nil || l.Pages[0].Previewed {
		t.Fatalf("nobody opened it: %+v %v", l, err)
	}
	if _, err := e.svc.Publish(t.Context(), "poll", "v2", true, nil, nil); !errors.Is(err, publish.ErrUnseen) {
		t.Fatalf("an address nobody opened: %v", err)
	}
	e.shows(at, "v2")
	if l, err := e.svc.List(t.Context()); err != nil || !l.Pages[0].Previewed {
		t.Fatalf("%+v %v", l, err)
	}
	if _, err := e.svc.Publish(t.Context(), "poll", "v2", true, nil, nil); err != nil {
		t.Fatal(err)
	}
}

func TestNewRightsWaitForTheOwner(t *testing.T) {
	t.Parallel()
	e, l, at := called(t)
	e.functions("poll", "v2", `[{"name":"vote","needs":["db","mail.send","net"],"mutates":true},{"name":"read","needs":["db"]},{"name":"more","needs":["sms.send"]}]`, `["api.example.com","other.example.com"]`)
	list, err := e.svc.List(t.Context())
	if err != nil || !slices.Equal(list.Pages[0].NewNeeds, []string{"mail.send", "sms.send"}) || !slices.Equal(list.Pages[0].NewHosts, []string{"other.example.com"}) {
		t.Fatalf("%+v %v", list, err)
	}
	if code, _, _ := e.post(at+"/call/vote", visitorAt, `{}`, nil); code != http.StatusOK {
		t.Fatal(code)
	}
	if c := l.got[0]; len(c.Tools) != 2 || slices.Contains(c.Tools[0].Rights.Needs, "mail.send") || len(c.Tools[0].Rights.Hosts) != 1 {
		t.Fatalf("visitors got rights nobody accepted: %+v", c.Tools)
	}
	if p, err := e.svc.Program(t.Context(), "poll"); err != nil || p.Version != "v1" || p.Source != "SERVER HALF v1" {
		t.Fatalf("%+v %v", p, err)
	}
	e.now = e.now.Add(time.Minute)
	e.publish("poll", "v2", nil)
	e.post(at+"/call/vote", visitorAt, `{}`, nil)
	if c := l.got[1]; len(c.Tools) != 3 || !slices.Contains(c.Tools[0].Rights.Needs, "mail.send") {
		t.Fatalf("%+v", c.Tools)
	}
}
