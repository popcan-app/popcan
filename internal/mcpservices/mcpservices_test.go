package mcpservices

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/closedlist"
	"github.com/popcan-app/popcan/internal/sendlimits"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/toolbox"
)

type world struct {
	now    time.Time
	idle   time.Duration
	grants map[string]skills.Grant
	limits map[string]sendlimits.SendLimitSet
}

func (w *world) Offer(_ context.Context, ref string) (skills.Grant, error) {
	g, ok := w.grants[ref]
	if !ok {
		return skills.Grant{}, skills.ErrNotApproved
	}
	return g, nil
}

func (w *world) Ready() []toolbox.ReadyTool {
	return []toolbox.ReadyTool{{Name: "calendar_list", Description: "Events", Fixes: []string{"calendar"}}}
}

func (w *world) ReadyInput(_ string, fixed map[string]json.RawMessage) (json.RawMessage, error) {
	return toolbox.FixInput(json.RawMessage(`{"type":"object","properties":{"calendar":{"type":"string"}},"additionalProperties":false}`), fixed, nil)
}

func (w *world) SetTask(_ context.Context, id string, l sendlimits.SendLimitSet) error {
	w.limits[id] = l
	return nil
}

func (w *world) TaskGone(_ context.Context, id string) error {
	delete(w.limits, id)
	return nil
}

func grant(needs ...string) skills.Grant {
	g := skills.Grant{Needs: needs}
	g.Function.Why = "Search the library"
	g.Function.Params = json.RawMessage(`{"type":"object","properties":{"branch":{"type":"string"},"q":{"type":"string"}},"required":["branch","q"],"additionalProperties":false}`)
	return g
}

func open(t *testing.T) (*Service, *world) {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	w := &world{now: time.Unix(1_800_000_000, 0), idle: time.Hour, grants: map[string]skills.Grant{"library#search": grant("kv")}, limits: map[string]sendlimits.SendLimitSet{}}
	return New(Deps{
		Q: st.Q, Functions: w, Box: w, Limits: w, Lists: closedlist.New(closedlist.Deps{Now: func() time.Time { return w.now }}),
		MaxIdle: func(context.Context) time.Duration { return w.idle }, Now: func() time.Time { return w.now },
	}), w
}

func search(rights ...string) McpServiceToolInput {
	in := McpServiceToolInput{Name: "search", Function: "library#search", Fixed: map[string]json.RawMessage{"branch": json.RawMessage(`"North"`)}}
	if rights != nil {
		in.Rights = &skills.FunctionRights{Needs: rights}
	}
	return in
}

func library(tools ...McpServiceToolInput) McpServiceInput {
	return McpServiceInput{Title: "Library", Tools: tools}
}

func TestOnlyNewRightsAreAskedFor(t *testing.T) {
	t.Parallel()
	s, w := open(t)
	ctx := t.Context()
	var r *RightsError
	if _, err := s.Create(ctx, "library", library(search())); !errors.As(err, &r) || r.Tool != "search" || len(r.More) != 1 || r.More[0] != "kv" {
		t.Fatal(err)
	}
	v, err := s.Create(ctx, "library", library(search("kv")))
	if err != nil || v.Path != "/mcp/library" || !v.Enabled || v.Tools[0].State != StateReady || v.Tools[0].Description != "Search the library" || strings.Contains(string(v.Tools[0].Input), "branch") {
		t.Fatalf("%+v %v", v, err)
	}
	if v.Limits != (McpServiceLimits{PerMinute: DefaultPerMinute, PerDay: DefaultPerDay, SendsPerDay: DefaultSends}) || len(w.limits) != 1 {
		t.Fatalf("%+v %v", v.Limits, w.limits)
	}
	in := library(search())
	in.Title = "City library"
	if v, err = s.Update(ctx, "library", in); err != nil || v.Title != "City library" {
		t.Fatal("the same rights were asked for again:", err)
	}
	w.grants["library#search"] = grant("kv", "sms.send")
	if v, err = s.Get(ctx, "library"); err != nil || v.Tools[0].State != StateWaiting || len(v.Tools[0].New) != 1 || v.Tools[0].New[0] != "sms.send" || v.Tools[0].Asks == nil {
		t.Fatalf("%+v %v", v, err)
	}
	in.Tools = append(in.Tools, McpServiceToolInput{Name: "events", Ready: "calendar_list"})
	if v, err = s.Update(ctx, "library", in); err != nil || v.Tools[0].State != StateWaiting || v.Tools[1].State != StateReady {
		t.Fatalf("%+v %v", v, err)
	}
	if _, err = s.Update(ctx, "library", library(search("kv"))); !errors.As(err, &r) {
		t.Fatal(err)
	}
	seen := search()
	seen.Rights = v.Tools[0].Asks
	w.grants["library#search"] = grant("kv", "mail.send", "sms.send")
	if _, err = s.Update(ctx, "library", library(seen)); !errors.As(err, &r) || len(r.More) != 1 || r.More[0] != "mail.send" {
		t.Fatal("rights the owner did not see were accepted:", err)
	}
	w.grants["library#search"] = grant("kv", "sms.send")
	if v, err = s.Update(ctx, "library", library(seen)); err != nil || v.Tools[0].State != StateReady || v.Tools[0].Asks != nil {
		t.Fatalf("%+v %v", v, err)
	}
	delete(w.grants, "library#search")
	if v, err = s.Get(ctx, "library"); err != nil || v.Tools[0].State != StateWaiting {
		t.Fatalf("%+v %v", v, err)
	}
	if _, err = s.Create(ctx, "second", library(search("kv"))); !errors.Is(err, skills.ErrNotApproved) {
		t.Fatal(err)
	}
}

func TestTheSameFixedValueNeedsNoNewRights(t *testing.T) {
	t.Parallel()
	s, w := open(t)
	in := search("kv")
	in.Fixed["branch"] = json.RawMessage(`"R&D <North>"`)
	if _, err := s.Create(t.Context(), "library", library(in)); err != nil {
		t.Fatal(err)
	}
	in.Rights = nil
	if _, err := s.Update(t.Context(), "library", library(in)); err != nil {
		t.Fatal(err)
	}
	g := grant("kv")
	g.Function.Params = json.RawMessage(`{"type":"object","properties":{"place":{"type":"string"},"q":{"type":"string"}}}`)
	w.grants["library#search"] = g
	if v, err := s.Get(t.Context(), "library"); err != nil || v.Tools[0].State != StateWaiting {
		t.Fatalf("%+v %v", v, err)
	}
}

func TestAServiceIsRefused(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	ctx := t.Context()
	if _, err := s.Create(ctx, "library", library()); err != nil {
		t.Fatal(err)
	}
	tool := func(f func(*McpServiceToolInput)) McpServiceInput {
		in := search("kv")
		f(&in)
		return library(in)
	}
	limits := library()
	limits.Limits = &McpServiceLimits{PerMinute: 0, PerDay: 1}
	for name, tc := range map[string]struct {
		name string
		in   McpServiceInput
		err  error
	}{
		"its name is taken":     {"library", library(), ErrTaken},
		"a path for a name":     {"a/b", library(), ErrInvalid},
		"no title":              {"x", McpServiceInput{}, ErrInvalid},
		"one name twice":        {"x", library(search("kv"), search("kv")), ErrInvalid},
		"the waiting tool":      {"x", tool(func(i *McpServiceToolInput) { i.Name = WaitTool }), ErrInvalid},
		"both kinds":            {"x", tool(func(i *McpServiceToolInput) { i.Ready = "calendar_list" }), ErrInvalid},
		"neither kind":          {"x", tool(func(i *McpServiceToolInput) { i.Function = "" }), ErrInvalid},
		"no such ready tool":    {"x", library(McpServiceToolInput{Name: "stash", Ready: "stash_get"}), ErrInvalid},
		"no such argument":      {"x", tool(func(i *McpServiceToolInput) { i.Fixed = map[string]json.RawMessage{"shelf": json.RawMessage(`1`)} }), ErrInvalid},
		"a value it can't take": {"x", tool(func(i *McpServiceToolInput) { i.Fixed["branch"] = json.RawMessage(`1`) }), ErrInvalid},
		"no calls a minute":     {"x", limits, ErrInvalid},
	} {
		if _, err := s.Create(ctx, tc.name, tc.in); !errors.Is(err, tc.err) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAKeyOpensItsServiceOnly(t *testing.T) {
	t.Parallel()
	s, w := open(t)
	ctx := t.Context()
	for _, n := range []string{"library", "garden"} {
		if _, err := s.Create(ctx, n, library(search("kv"))); err != nil {
			t.Fatal(err)
		}
	}
	key, k, err := s.CreateKey(ctx, "library", "Claude")
	if err != nil || !strings.HasPrefix(key, KeyPrefix) || k.Lapses != w.now.Add(time.Hour).Unix() {
		t.Fatal(k, err)
	}
	if rows, err := s.d.Q.MCPServiceByKeyID(ctx, k.ID); err != nil || strings.Contains(rows.McpServiceKey.KeyHash, strings.TrimPrefix(key, KeyPrefix)) {
		t.Fatal("the key itself is kept", err)
	}
	d, err := s.Open(ctx, "library", key)
	if err != nil || d.ID() != k.ID || d.Label() != "Library (Claude)" || len(d.Tools()) != 2 || d.Tools()[1].Name != WaitTool {
		t.Fatalf("%+v %v", d, err)
	}
	refused := func(what, service, key string) {
		t.Helper()
		if _, err := s.Open(ctx, service, key); !errors.Is(err, ErrUnauthorized) {
			t.Errorf("%s: %v", what, err)
		}
	}
	refused("another service", "garden", key)
	refused("no service", "nothing", key)
	refused("a wrong key", "library", key+"x")
	refused("no key", "library", "")
	if err := s.DeleteKey(ctx, "garden", k.ID); !errors.Is(err, ErrNoKey) {
		t.Fatal(err)
	}
	w.now = w.now.Add(50 * time.Minute)
	if _, err := s.Open(ctx, "library", key); err != nil {
		t.Fatal(err)
	}
	w.now = w.now.Add(50 * time.Minute)
	if _, err := s.Open(ctx, "library", key); err != nil {
		t.Fatal("a used key lapsed:", err)
	}
	off, on := library(search()), library(search())
	no, yes := false, true
	off.Enabled, on.Enabled = &no, &yes
	if _, err := s.Update(ctx, "library", off); err != nil {
		t.Fatal(err)
	}
	refused("switched off", "library", key)
	if _, err := s.CallerOf(ctx, k.ID); !errors.Is(err, ErrUnauthorized) {
		t.Fatal(err)
	}
	if _, err := s.Update(ctx, "library", on); err != nil {
		t.Fatal(err)
	}
	if c, err := s.CallerOf(ctx, k.ID); err != nil || len(c.Tools) != 1 || c.Kind != skills.CallerService {
		t.Fatalf("%+v %v", c, err)
	}
	w.now = w.now.Add(time.Hour)
	refused("not used for long", "library", key)
	w.idle = 0
	if key, k, err = s.CreateKey(ctx, "library", "Claude"); err != nil || k.Lapses != 0 {
		t.Fatal(k, err)
	}
	if err := s.DeleteKey(ctx, "library", k.ID); err != nil {
		t.Fatal(err)
	}
	refused("a removed key", "library", key)
	if key, _, err = s.CreateKey(ctx, "library", "Claude"); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, "library"); err != nil {
		t.Fatal(err)
	}
	refused("a removed service", "library", key)
	if len(w.limits) != 1 {
		t.Fatal(w.limits)
	}
	if _, err := s.Create(ctx, "library", library()); err != nil {
		t.Fatal(err)
	}
	refused("a new service with the old name", "library", key)
}
