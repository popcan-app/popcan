package skills

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/fetch"
	"github.com/popcan-app/popcan/internal/ai"
	"github.com/popcan-app/popcan/internal/errtext"
	"github.com/popcan-app/popcan/internal/scripthost"
)

func TestHostErrorsKeepTheirClassAndText(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		err   error
		class string
		text  string
	}{
		{fmt.Errorf("%w: api.example.com did not answer in time", agenttools.ErrUnavailable), ClassTransient, "unavailable: api.example.com did not answer in time"},
		{errors.Join(agenttools.ErrUnavailable, errors.New("slots: display lost")), ClassTransient, "unavailable"},
		{agenttools.ErrNotFound, "", "not found"},
		{agenttools.ErrDenied, "", ""},
		{errors.New("something else"), "", "host call failed"},
	} {
		got := toolErr(c.err)
		if !errors.Is(got, scripthost.ErrScript) {
			t.Fatalf("%v: %v is no script error", c.err, got)
		}
		if ClassOf(causeOf(got)) != c.class {
			t.Errorf("%v: class %q, want %q", c.err, ClassOf(causeOf(got)), c.class)
		}
		if c.text != "" && got.Error() != scripthost.ErrScript.Error()+": "+c.text {
			t.Errorf("%v: the script reads %q", c.err, got.Error())
		}
	}
	for _, c := range []struct {
		err   error
		class string
	}{
		{ai.ErrBusy, ClassTransient},
		{ai.ErrFailed, ClassTransient},
		{ai.ErrTimeout, ClassTransient},
		{ai.ErrBudget, ClassLocal},
		{ai.ErrConsent, ClassLocal},
		{ai.ErrUnset, ClassLocal},
		{ai.ErrAuth, ClassLocal},
		{ai.ErrShape, ""},
		{ai.ErrRefused, ""},
	} {
		got := aiErr(fmt.Errorf("provider: %w", c.err))
		if ClassOf(causeOf(got)) != c.class || got.Error() != scripthost.ErrScript.Error()+": "+errtext.Of(c.err) || strings.Contains(got.Error(), "ai: ") {
			t.Errorf("%v: %q class %q, want %q", c.err, got, ClassOf(causeOf(got)), c.class)
		}
	}
}

func TestNoPackageNameReachesAScript(t *testing.T) {
	t.Parallel()
	for _, err := range []error{ErrCommDenied, ErrCommNotFound, ErrCommInvalid, ErrCommEmergency, ErrCommLimit, ErrCommVisitor, ErrCommFailed, ErrCommUnsure, ErrCommUnavailable} {
		if got := errtext.Of(commErr(err)); strings.Contains(got, "skills: ") || strings.Contains(got, "scripthost: ") {
			t.Errorf("%v reads %q", err, got)
		}
	}
}

func TestTransientStatus(t *testing.T) {
	t.Parallel()
	for code, want := range map[int]bool{200: false, 302: false, 400: false, 401: false, 404: false, 408: true, 429: true, 500: true, 502: true, 503: true, 599: true, 600: false} {
		if TransientStatus(code) != want {
			t.Errorf("%d: %v", code, !want)
		}
	}
}

func TestARunIsClassedByItsLastCalls(t *testing.T) {
	t.Parallel()
	fetchArgs := func(u string) []any { return []any{u} }
	down := fmt.Errorf("%w: refused", agenttools.ErrUnavailable)
	type call struct {
		module, fn string
		args       []any
		v          any
		err        error
	}
	for _, c := range []struct {
		name  string
		calls []call
		kind  string
		class string
		host  string
	}{
		{"nothing failed", []call{{"devices", "tap", nil, nil, nil}}, "assert", ClassBreak, ""},
		{"a 503", []call{{"http", "fetch", fetchArgs("https://API.example.com/x"), fetch.Response{Status: 503}, nil}}, "error", ClassTransient, "api.example.com"},
		{"a 404 is the code's", []call{{"http", "fetch", fetchArgs("https://api.example.com/x"), fetch.Response{Status: 404}, nil}}, "error", ClassBreak, ""},
		{"the host answered later", []call{
			{"http", "fetch", fetchArgs("https://api.example.com/x"), nil, toolErr(down)},
			{"http", "fetch", fetchArgs("https://api.example.com/y"), fetch.Response{Status: 200}, nil},
		}, "shape", ClassBreak, ""},
		{"another host answered", []call{
			{"http", "fetch", fetchArgs("https://api.example.com/x"), nil, toolErr(down)},
			{"http", "fetch", fetchArgs("https://cdn.example.com/y"), fetch.Response{Status: 200}, nil},
		}, "shape", ClassBreak, ""},
		{"a swallowed 503, then the phone answered", []call{
			{"http", "fetch", fetchArgs("https://api.example.com/x"), fetch.Response{Status: 503}, nil},
			{"devices", "tap", nil, nil, nil},
		}, "ui-timeout", ClassBreak, ""},
		{"no model, then a fallback that broke", []call{
			{"ai", "ask", nil, nil, aiErr(ai.ErrUnset)},
			{"devices", "tap", nil, nil, nil},
		}, "ui-timeout", ClassBreak, ""},
		{"an outage, then a refusal of the code's", []call{
			{"http", "fetch", fetchArgs("https://api.example.com/x"), nil, toolErr(down)},
			{"devices", "tap", nil, nil, toolErr(agenttools.ErrNotFound)},
		}, "error", ClassBreak, ""},
		{"an answer, then an outage", []call{
			{"devices", "tap", nil, nil, nil},
			{"http", "fetch", fetchArgs("https://api.example.com/x"), nil, toolErr(down)},
		}, "error", ClassTransient, "api.example.com"},
		{"an answer, then no model", []call{
			{"devices", "tap", nil, nil, nil},
			{"ai", "ask", nil, nil, aiErr(ai.ErrUnset)},
		}, "error", ClassLocal, ""},
		{"the phone went away", []call{{"devices", "tap", nil, nil, toolErr(down)}}, "ui-timeout", ClassTransient, ""},
		{"the phone came back", []call{{"devices", "tap", nil, nil, toolErr(down)}, {"devices", "tap", nil, nil, nil}}, "ui-timeout", ClassBreak, ""},
		{"the budget is spent", []call{{"http", "fetch", fetchArgs("https://api.example.com/x"), nil, toolErr(down)}, {"ai", "ask", nil, nil, aiErr(ai.ErrBudget)}}, "error", ClassLocal, ""},
		{"a handoff is always a break", []call{{"devices", "tap", nil, nil, toolErr(down)}}, FailedHandoff, ClassBreak, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			var heard []string
			s := &Service{}
			s.OnReach(func(host string, ok bool) { heard = append(heard, fmt.Sprint(host, ok)) })
			st := &runState{s: s}
			for _, x := range c.calls {
				st.observe(x.module, x.fn, x.args, x.v, x.err)
			}
			if class, host := st.class(c.kind); class != c.class || host != c.host {
				t.Fatalf("%s %q, want %s %q (heard %v)", class, host, c.class, c.host, heard)
			}
		})
	}
}

func TestReachHearsHostsOnly(t *testing.T) {
	t.Parallel()
	var heard []string
	s := &Service{}
	s.OnReach(func(host string, ok bool) { heard = append(heard, fmt.Sprint(host, " ", ok)) })
	st := &runState{s: s}
	st.observe("http", "fetch", []any{"https://a.example.com/"}, nil, toolErr(agenttools.ErrUnavailable))
	st.observe("http", "fetch", []any{"https://b.example.com/"}, fetch.Response{Status: 429}, nil)
	st.observe("http", "fetch", []any{"https://c.example.com/"}, fetch.Response{Status: 404}, nil)
	st.observe("http", "fetch", []any{"https://d.example.com/"}, nil, toolErr(agenttools.ErrDenied))
	st.observe("devices", "tap", nil, nil, toolErr(agenttools.ErrUnavailable))
	want := []string{"a.example.com false", "b.example.com true", "c.example.com true"}
	if fmt.Sprint(heard) != fmt.Sprint(want) {
		t.Fatalf("%v", heard)
	}
}

func TestASourceIsClassedByEveryCallThatStillFails(t *testing.T) {
	t.Parallel()
	down := toolErr(fmt.Errorf("%w: refused", agenttools.ErrUnavailable))
	ok, busy := fetch.Response{Status: 200}, fetch.Response{Status: 503}
	type call struct {
		module, fn string
		arg        string
		v          any
		err        error
	}
	get := func(u string, v any, err error) call { return call{"http", "fetch", u, v, err} }
	for _, c := range []struct {
		name  string
		calls []call
		kind  string
		class string
		host  string
	}{
		{"another host answered after a 503", []call{get("https://a.example.com/x", busy, nil), get("https://b.example.com/y", ok, nil)}, "error", ClassTransient, "a.example.com"},
		{"another host answered before a refusal", []call{get("https://b.example.com/y", ok, nil), get("https://a.example.com/x", nil, down)}, "error", ClassTransient, "a.example.com"},
		{"another address of the host answered", []call{get("https://a.example.com/x", busy, nil), get("https://a.example.com/y", ok, nil)}, "error", ClassTransient, "a.example.com"},
		{"the address answered when tried again", []call{get("https://a.example.com/x", busy, nil), get("https://b.example.com/y", ok, nil), get("https://a.example.com/x", ok, nil)}, "error", ClassBreak, ""},
		{"all answered", []call{get("https://a.example.com/x", ok, nil), get("https://b.example.com/y", ok, nil)}, "error", ClassBreak, ""},
		{"an MCP server is down, a host is not", []call{{"mcp", "__read", "notes", nil, down}, get("https://b.example.com/y", ok, nil)}, "error", ClassTransient, ""},
		{"the phone came back", []call{{"devices", "tap", "", nil, down}, {"devices", "uiTree", "", nil, nil}}, "ui-timeout", ClassBreak, ""},
		{"a handoff during an outage", []call{get("https://a.example.com/x", busy, nil), get("https://b.example.com/y", ok, nil)}, FailedHandoff, ClassTransient, "a.example.com"},
		{"the owner is needed", []call{get("https://a.example.com/x", busy, nil), {"ai", "ask", "", nil, aiErr(ai.ErrBudget)}}, "error", ClassLocal, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			st := &runState{s: &Service{}, source: true}
			for _, x := range c.calls {
				st.observe(x.module, x.fn, []any{x.arg}, x.v, x.err)
			}
			if class, host := st.class(c.kind); class != c.class || host != c.host {
				t.Fatalf("%s %q, want %s %q", class, host, c.class, c.host)
			}
		})
	}
}
