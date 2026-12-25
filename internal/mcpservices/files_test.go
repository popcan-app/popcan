package mcpservices

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/closedlist"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/sources"
	"github.com/popcan-app/popcan/internal/wallet"
)

type shelf struct {
	list []skills.Skill
	asks []runs.Request
	end  runs.SkillRun
	// drafts, plans and gone are what the skills and the sources answer, and the skills that were deleted.
	drafts []skills.ServiceDraft
	plans  map[string][]sources.SourceStatus
	gone   []string
}

func (s *shelf) ServiceDrafts(context.Context) ([]skills.ServiceDraft, error) { return s.drafts, nil }

func (s *shelf) Delete(_ context.Context, slug, _ string) error {
	s.gone = append(s.gone, slug)
	s.list = slices.DeleteFunc(s.list, func(sk skills.Skill) bool { return sk.Slug == slug })
	return nil
}

type plans struct{ s *shelf }

func (p plans) List(_ context.Context, slug string) ([]sources.SourceStatus, error) {
	return p.s.plans[slug], nil
}

func (s *shelf) List(context.Context) ([]skills.Skill, error) { return s.list, nil }

func (s *shelf) Submit(_ context.Context, r runs.Request) (runs.SkillRun, error) {
	s.asks = append(s.asks, r)
	return runs.SkillRun{ID: "run_1", Status: runs.StatusQueued}, nil
}

func (s *shelf) Wait(context.Context, string, time.Duration) (runs.SkillRun, error) {
	s.end.ID = "run_1"
	return s.end, nil
}

func toolFn(name, status string) skills.Function {
	return skills.Function{Status: status, Name: name, Tool: true}
}

func fileService(fns ...skills.Function) skills.Skill {
	return skills.Skill{Slug: "city", Functions: fns, Meta: skills.Meta{Name: "City library", Description: "Books", Service: &skills.ServiceMeta{Check: &skills.ServiceCheck{Tool: "search", Input: json.RawMessage(`{"branch":"North","q":"atlas"}`)}}}}
}

func openFiles(t *testing.T, sk ...skills.Skill) (*Service, *world, *shelf) {
	t.Helper()
	s, w := open(t)
	sh := &shelf{list: sk, end: runs.SkillRun{Status: runs.StatusDone}}
	s.d.Files, s.d.Runs, s.d.Schedules = sh, sh, plans{sh}
	w.grants["city#search"], w.grants["city#loans"] = grant("net"), grant()
	return s, w, sh
}

func names(v McpService) string {
	var out []string
	for _, x := range v.Tools {
		out = append(out, x.Name+":"+x.State)
	}
	return strings.Join(out, " ")
}

func TestAServiceFollowsItsApprovedCode(t *testing.T) {
	t.Parallel()
	s, w, sh := openFiles(t, fileService(toolFn("search", skills.StatusPending)))
	ctx := t.Context()
	delete(w.grants, "city#search")
	if err := s.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, "city"); !errors.Is(err, ErrNotFound) {
		t.Fatal("a service nobody approved has an address", err)
	}
	w.grants["city#search"] = grant("net")
	sh.list = []skills.Skill{fileService(toolFn("search", skills.StatusApproved), toolFn("loans", skills.StatusApproved), skills.Function{Status: skills.StatusApproved, Name: "refresh"})}
	if err := s.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	v, err := s.Get(ctx, "city")
	if err != nil || v.Title != "City library" || v.Path != "/mcp/city" || v.File != "services/city" || names(v) != "loans:ready search:ready" || len(w.limits) != 1 {
		t.Fatalf("%+v %v", v, err)
	}
	if _, _, err := s.CreateKey(ctx, "city", "Claude"); err != nil {
		t.Fatal(err)
	}

	delete(w.grants, "city#search")
	next := fileService(toolFn("search", skills.StatusPending))
	next.Meta.Name = "Another name"
	sh.list = []skills.Skill{next}
	if err := s.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if v, err = s.Get(ctx, "city"); err != nil || v.Title != "City library" || !strings.Contains(names(v), "search:waiting") || !strings.Contains(names(v), "loans:") {
		t.Fatalf("%+v %v", v, err)
	}

	w.grants["city#search"] = grant("net", "kv")
	next.Functions = []skills.Function{toolFn("search", skills.StatusApproved)}
	sh.list = []skills.Skill{next}
	if err := s.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if v, err = s.Get(ctx, "city"); err != nil || v.Title != "Another name" || names(v) != "search:ready" || len(v.Keys) != 1 {
		t.Fatalf("%+v %v", v, err)
	}

	sh.list = nil
	if err := s.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, "city"); !errors.Is(err, ErrNotFound) || len(w.limits) != 0 {
		t.Fatal(err, w.limits)
	}
}

func TestAServiceFromCodeChangesInItsCode(t *testing.T) {
	t.Parallel()
	s, _, _ := openFiles(t, fileService(toolFn("search", skills.StatusApproved)))
	ctx := t.Context()
	if err := s.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Update(ctx, "city", library(search("kv"))); !errors.Is(err, ErrFile) {
		t.Fatal(err)
	}
	v, err := s.Update(ctx, "city", McpServiceInput{Title: "x", Enabled: new(false), Limits: &McpServiceLimits{PerMinute: 1, PerDay: 2}})
	if err != nil || v.Enabled || v.Limits.PerDay != 2 || v.Title != "City library" || len(v.Tools) != 1 {
		t.Fatalf("%+v %v", v, err)
	}
	if err := s.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if v, _ = s.Get(ctx, "city"); v.Enabled || v.Limits.PerDay != 2 {
		t.Fatalf("%+v", v)
	}
}

func TestAServiceMadeByHandKeepsItsName(t *testing.T) {
	t.Parallel()
	s, _, _ := openFiles(t, fileService(toolFn("search", skills.StatusApproved)))
	ctx := t.Context()
	if _, err := s.Create(ctx, "city", library(search("kv"))); err != nil {
		t.Fatal(err)
	}
	if err := s.Sync(ctx); !errors.Is(err, ErrTaken) {
		t.Fatal(err)
	}
	if v, err := s.Get(ctx, "city"); err != nil || v.File != "" || v.Title != "Library" {
		t.Fatalf("%+v %v", v, err)
	}
}

func TestTheDailyCheck(t *testing.T) {
	t.Parallel()
	s, w, sh := openFiles(t, fileService(toolFn("search", skills.StatusApproved)))
	ctx := t.Context()
	look := func(want int) McpServiceCheck {
		t.Helper()
		if err := s.CheckDue(ctx); err != nil {
			t.Fatal(err)
		}
		if len(sh.asks) != want {
			t.Fatalf("%d checks, not %d", len(sh.asks), want)
		}
		v, err := s.Get(ctx, "city")
		if err != nil || v.Check == nil {
			t.Fatal(v, err)
		}
		return *v.Check
	}
	if err := s.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if c := look(1); !c.OK || c.Tool != "search" || c.Next != w.now.Add(CheckEvery).Unix() {
		t.Fatalf("%+v", c)
	}
	if r := sh.asks[0]; r.Ref != "city#search" || r.Caller.Kind != skills.CallerCheck || skills.Outside(r.Caller.Kind) || !strings.Contains(string(r.Params), "atlas") {
		t.Fatalf("%+v", r)
	}
	look(1)
	w.now = w.now.Add(CheckEvery)
	sh.end = runs.SkillRun{Status: runs.StatusFailed, Error: "boom", Failure: &skills.Failure{Kind: "error", Class: skills.ClassTransient, Host: "library.example.com"}}
	if c := look(2); c.OK || !strings.Contains(c.Error, "library.example.com does not answer now") || c.At != w.now.Unix() || c.Next != w.now.Add(time.Hour).Unix() {
		t.Fatalf("%+v", c)
	}
	w.now = w.now.Add(time.Hour)
	sh.end.Failure = &skills.Failure{Kind: scripthost.FailReturn, Class: skills.ClassBreak}
	if c := look(3); c.OK || !strings.Contains(c.Error, "no longer fits") || c.Next != w.now.Add(CheckEvery).Unix() {
		t.Fatalf("%+v", c)
	}
	w.now = w.now.Add(CheckEvery)
	delete(w.grants, "city#search")
	look(3)
}

func TestAFailureTellsAProgramWhatToDo(t *testing.T) {
	t.Parallel()
	for want, f := range map[string]*skills.Failure{
		"try again":        {Kind: "error", Class: skills.ClassTransient},
		"no longer fits":   {Kind: scripthost.FailReturn, Class: skills.ClassBreak},
		"the shop is shut": {Kind: "error", Class: skills.ClassBreak},
	} {
		if got := failure(f, "the shop is shut", false); !strings.Contains(got, want) {
			t.Errorf("%q has no %q", got, want)
		}
	}
	if failure(nil, "", false) != "the tool failed" || failure(nil, "x", false) != "x" {
		t.Fatal("a failure without a kind lost its words")
	}
}

func TestAProgramIsNotToldToRepeatAChange(t *testing.T) {
	t.Parallel()
	f := &skills.Failure{Kind: "error", Class: skills.ClassTransient}
	if got := failure(f, "", true); strings.Contains(got, "in a few minutes") || !strings.Contains(got, "may have been made") {
		t.Fatal(got)
	}
}

func TestAServiceWhoseCodeCannotBeReadKeepsItsKeys(t *testing.T) {
	t.Parallel()
	s, w, sh := openFiles(t, fileService(toolFn("search", skills.StatusApproved)))
	ctx := t.Context()
	if err := s.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.CreateKey(ctx, "city", "Claude"); err != nil {
		t.Fatal(err)
	}
	delete(w.grants, "city#search")
	sh.list = []skills.Skill{{Slug: "city", Meta: skills.Meta{Name: "city"}}}
	if err := s.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	v, err := s.Get(ctx, "city")
	if err != nil || len(v.Keys) != 1 || names(v) != "search:waiting" {
		t.Fatalf("%+v %v", v, err)
	}
}

func TestACheckThatWaitsNamesItsRequest(t *testing.T) {
	t.Parallel()
	s, _, sh := openFiles(t, fileService(toolFn("search", skills.StatusApproved)))
	ctx := t.Context()
	open := "inb_1"
	s.d.RequestOf = func(_ context.Context, run string) string {
		if run != "run_1" {
			t.Errorf("asked about %q", run)
		}
		return open
	}
	sh.end = runs.SkillRun{Status: runs.StatusWaiting}
	if err := errors.Join(s.Sync(ctx), s.CheckDue(ctx)); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"inb_1", ""} {
		open = want
		if v, err := s.Get(ctx, "city"); err != nil || v.Check.Class != CheckOwner || v.Check.Request != want {
			t.Fatalf("%+v %v", v.Check, err)
		}
	}
}

func TestAChangedServiceIsCheckedSoon(t *testing.T) {
	t.Parallel()
	s, w, sh := openFiles(t, fileService(toolFn("search", skills.StatusApproved)))
	ctx := t.Context()
	sh.end = runs.SkillRun{Status: runs.StatusFailed, Error: "scripthost: script error: the library is closed"}
	check := func(want int, ok bool, next time.Time) {
		t.Helper()
		if err := s.CheckDue(ctx); err != nil {
			t.Fatal(err)
		}
		v, err := s.Get(ctx, "city")
		if err != nil || len(sh.asks) != want || v.Check.OK != ok || v.Check.Next != next.Unix() {
			t.Fatalf("%d checks, %+v %v", len(sh.asks), v.Check, err)
		}
	}
	if err := s.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	check(1, false, w.now.Add(CheckEvery))
	for i, change := range []func(){
		func() { sh.list[0].UpdatedAt = w.now.Unix() },
		func() { sh.list[0].Functions[0].ApprovedAt = w.now.Unix() },
	} {
		w.now = w.now.Add(time.Minute)
		change()
		if v, err := s.Get(ctx, "city"); err != nil || v.Check.Next != w.now.Unix() {
			t.Fatalf("%+v %v", v.Check, err)
		}
		sh.end = runs.SkillRun{Status: runs.StatusDone}
		check(i+2, true, w.now.Add(CheckEvery))
		check(i+2, true, w.now.Add(CheckEvery))
	}
}

func TestNoPackageNameReachesAProgram(t *testing.T) {
	t.Parallel()
	for want, err := range map[string]error{
		"too many calls this minute; try again in a minute": closedlist.ErrTooFast,
		"invalid arguments: q is missing":                   fmt.Errorf("%w: q is missing", closedlist.ErrArgs),
		"not found":                                         fmt.Errorf("calendar: read: %w", wallet.ErrNotFound),
	} {
		if got := message(err); !strings.HasSuffix(got, want) || strings.Contains(got, "closedlist") || strings.Contains(got, "wallet") || strings.Contains(got, "calendar") {
			t.Errorf("%q, want %q", got, want)
		}
	}
	if got := failure(nil, "scripthost: script error: the garden is closed", false); got != "the garden is closed" {
		t.Error(got)
	}
}
