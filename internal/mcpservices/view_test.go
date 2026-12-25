package mcpservices

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/closedlist"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/sources"
	"github.com/popcan-app/popcan/internal/toolbox"
)

func TestTheViewShowsSchedulesAndTheyWaitWithTheService(t *testing.T) {
	t.Parallel()
	morning := skills.Function{Status: skills.StatusApproved, Name: "morning"}
	morning.Why, morning.Source = "Reads your loans", &scripthost.SourceSpec{Every: "daily", Hosts: []string{"library.example"}}
	s, _, sh := openFiles(t, fileService(toolFn("search", skills.StatusApproved), morning))
	sh.plans = map[string][]sources.SourceStatus{"city": {{Source: "morning", Every: "daily around 07:00", TriedAt: 200, UpdatedAt: 100, NextAt: 300, State: sources.StateStale, Reason: sources.ReasonUnreachable}}}
	ctx := t.Context()
	if err := s.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	v, err := s.Get(ctx, "city")
	if err != nil || len(v.Schedules) != 1 {
		t.Fatalf("%+v %v", v, err)
	}
	if x := v.Schedules[0]; x.Description != "Reads your loans" || !slices.Equal(x.Hosts, []string{"library.example"}) || x.Last != 200 || x.Done != 100 || x.Next != 300 || x.Reason != sources.ReasonUnreachable {
		t.Fatalf("%+v", x)
	}
	if off, err := s.Off(ctx); err != nil || len(off) != 0 {
		t.Fatal(off, err)
	}
	no := false
	if _, err := s.Update(ctx, "city", McpServiceInput{Title: "x", Enabled: &no}); err != nil {
		t.Fatal(err)
	}
	if off, err := s.Off(ctx); err != nil || !off["city"] {
		t.Fatal(off, err)
	}
}

func TestTheClassOfACheckThatDidNotWork(t *testing.T) {
	t.Parallel()
	failed := func(kind, class, host string) runs.SkillRun {
		return runs.SkillRun{Status: runs.StatusFailed, Error: "x", Failure: &skills.Failure{Kind: kind, Class: class, Host: host}}
	}
	for name, c := range map[string]struct {
		end         runs.SkillRun
		class, host string
		next        time.Duration
	}{
		"worked":  {runs.SkillRun{Status: runs.StatusDone}, "", "", CheckEvery},
		"answer":  {failed(scripthost.FailReturn, skills.ClassBreak, ""), CheckAnswer, "", CheckEvery},
		"away":    {failed("error", skills.ClassTransient, "ferry.example"), CheckAway, "ferry.example", checkAgain},
		"code":    {failed("error", skills.ClassBreak, ""), CheckBroken, "", CheckEvery},
		"local":   {failed("error", skills.ClassLocal, ""), CheckOwner, "", CheckEvery},
		"slow":    {runs.SkillRun{Status: runs.StatusRunning}, CheckSlow, "", CheckEvery},
		"waiting": {runs.SkillRun{Status: runs.StatusWaiting}, CheckOwner, "", CheckEvery},
		"queue":   {runs.SkillRun{Status: runs.StatusTimedOut}, CheckStart, "", checkAgain},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, w, sh := openFiles(t, fileService(toolFn("search", skills.StatusApproved)))
			if err := s.Sync(t.Context()); err != nil {
				t.Fatal(err)
			}
			sh.end = c.end
			if err := s.CheckDue(t.Context()); err != nil {
				t.Fatal(err)
			}
			v, err := s.Get(t.Context(), "city")
			if err != nil || v.Check == nil || v.Check.Class != c.class || v.Check.Host != c.host || v.Check.OK != (c.class == "") || v.Check.Next != w.now.Add(c.next).Unix() {
				t.Fatalf("%+v %v", v.Check, err)
			}
		})
	}
}

func TestDraftsSayWhatTheyWaitFor(t *testing.T) {
	t.Parallel()
	bins := fileService(toolFn("next", skills.StatusPending))
	bins.Slug = "bins"
	s, w, sh := openFiles(t, bins)
	s.d.ChatOf = func(_ context.Context, actor string) string { return "chat of " + actor }
	sh.drafts = []skills.ServiceDraft{{Slug: "shopping", Actor: "a", At: 5}, {Slug: "tides", Actor: "b", At: 4, Proposal: "ap_1"}}
	states := func() (out []string) {
		t.Helper()
		l, err := s.Drafts(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range l {
			out = append(out, d.Name+":"+d.State+":"+d.Proposal+d.Chat)
		}
		return out
	}
	if got := states(); !slices.Equal(got, []string{"bins:review:", "tides:proposed:ap_1chat of b", "shopping:writing:chat of a"}) {
		t.Fatal(got)
	}
	if _, err := s.Create(t.Context(), "bins", McpServiceInput{Title: "Mine"}); err != nil {
		t.Fatal(err)
	}
	if got := states(); got[0] != "bins:taken:" {
		t.Fatal(got)
	}
	if err := s.Delete(t.Context(), "bins"); err != nil || len(sh.gone) != 0 {
		t.Fatal(err, sh.gone)
	}
	for i := range MaxServices {
		if _, err := s.Create(t.Context(), fmt.Sprintf("s%d", i), McpServiceInput{Title: "Mine"}); err != nil {
			t.Fatal(err)
		}
	}
	if got := states(); got[0] != "bins:full:" {
		t.Fatal(got)
	}
	sh.list[0].Functions[0].Status = skills.StatusApproved
	w.grants["bins#next"] = grant()
	if err := s.Delete(t.Context(), "s0"); err != nil || s.Sync(t.Context()) != nil {
		t.Fatal(err)
	}
	if got := states(); len(got) != 2 {
		t.Fatal(got)
	}
}

func TestAServiceFromCodeIsDeletedWithItsSkill(t *testing.T) {
	t.Parallel()
	s, _, sh := openFiles(t, fileService(toolFn("search", skills.StatusApproved)))
	if err := s.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(t.Context(), "city"); err != nil || !slices.Equal(sh.gone, []string{"city"}) {
		t.Fatal(err, sh.gone)
	}
	if _, err := s.Get(t.Context(), "city"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestAFixedReceiverTakesTheWarningAway(t *testing.T) {
	t.Parallel()
	search, letter := closedlist.Tool{Ready: "mail_search"}, closedlist.Tool{Ready: "mail_send"}
	fixed := closedlist.Tool{Ready: "mail_send", Fixed: map[string]json.RawMessage{"to": json.RawMessage(`["bo@example.net"]`)}}
	text := closedlist.Tool{Rights: skills.FunctionRights{Needs: []string{"sms.send"}}}
	site := closedlist.Tool{Rights: skills.FunctionRights{Needs: []string{"net", "calendar.read"}}}
	cards := closedlist.Tool{Rights: skills.FunctionRights{Needs: []string{"wallet.read"}}}
	for i, c := range []struct {
		tools []closedlist.Tool
		want  bool
	}{
		{[]closedlist.Tool{search, letter}, true},
		{[]closedlist.Tool{search, fixed}, false},
		{[]closedlist.Tool{search, fixed, text}, true},
		{[]closedlist.Tool{site, text}, true},
		{[]closedlist.Tool{cards, text}, true},
		{[]closedlist.Tool{letter, text}, false},
	} {
		if got := readsAndSends(c.tools); got != c.want {
			t.Errorf("%d: %v", i, got)
		}
	}
	if got := readsOf(site); !slices.Equal(got, []string{"events", "site"}) {
		t.Error(got)
	}
	if kinds, to := sendsOf(fixed); len(kinds) != 0 || !slices.Equal(to, []string{"bo@example.net"}) {
		t.Error(kinds, to)
	}
}

type mailWorld struct{ *world }

func (mailWorld) Ready() []toolbox.ReadyTool {
	return []toolbox.ReadyTool{{Name: "mail_search"}, {Name: "mail_read"}}
}

func (mailWorld) ReadyInput(_ string, fixed map[string]json.RawMessage) (json.RawMessage, error) {
	return toolbox.FixInput(json.RawMessage(`{"type":"object","properties":{"mailbox":{"type":"string"}},"additionalProperties":false}`), fixed, nil)
}

func TestTheMailboxOfTheSearchHoldsForReading(t *testing.T) {
	t.Parallel()
	s, w := open(t)
	s.d.Box = mailWorld{w}
	box := func(id string) map[string]json.RawMessage {
		return map[string]json.RawMessage{"mailbox": json.RawMessage(`"` + id + `"`)}
	}
	for name, c := range map[string]struct {
		tools []McpServiceToolInput
		want  string
	}{
		"one":   {[]McpServiceToolInput{{Name: "read", Ready: "mail_read"}, {Name: "find", Ready: "mail_search", Fixed: box("a")}}, `"a"`},
		"all":   {[]McpServiceToolInput{{Name: "read", Ready: "mail_read"}, {Name: "find", Ready: "mail_search"}}, ""},
		"two":   {[]McpServiceToolInput{{Name: "read", Ready: "mail_read"}, {Name: "find", Ready: "mail_search", Fixed: box("a")}, {Name: "other", Ready: "mail_search", Fixed: box("b")}}, ""},
		"other": {[]McpServiceToolInput{{Name: "read", Ready: "mail_read", Fixed: box("b")}, {Name: "find", Ready: "mail_search", Fixed: box("a")}}, `"b"`},
	} {
		v, err := s.Create(t.Context(), name, McpServiceInput{Title: "Mail", Tools: c.tools})
		if err != nil || string(v.Tools[0].Fixed["mailbox"]) != c.want {
			t.Errorf("%s: %+v %v", name, v.Tools, err)
		}
	}
}

func TestTheOwnerHearsOfAKeyThatEndsSoonOnce(t *testing.T) {
	t.Parallel()
	s, w := open(t)
	w.idle = 30 * 24 * time.Hour
	var told []string
	s.d.Ending = func(_ context.Context, service, program string, _ time.Time) error {
		told = append(told, service+"/"+program)
		return nil
	}
	if _, err := s.Create(t.Context(), "mine", McpServiceInput{Title: "Mine"}); err != nil {
		t.Fatal(err)
	}
	key, _, err := s.CreateKey(t.Context(), "mine", "Laptop")
	if err != nil {
		t.Fatal(err)
	}
	warn := func(want int) {
		t.Helper()
		if err := s.WarnDue(t.Context()); err != nil || len(told) != want {
			t.Fatal(told, err)
		}
	}
	warn(0)
	w.now = w.now.Add(28 * 24 * time.Hour)
	warn(1)
	warn(1)
	if _, err := s.Open(t.Context(), "mine", key); err != nil {
		t.Fatal(err)
	}
	warn(1)
	w.now = w.now.Add(28 * 24 * time.Hour)
	warn(2)
	w.now = w.now.Add(5 * 24 * time.Hour)
	warn(2)
}
