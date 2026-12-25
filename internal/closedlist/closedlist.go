// Package closedlist runs tools for callers from outside that have a closed list of them and nothing else.
package closedlist

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/toolbox"
)

var (
	ErrUnknownTool = errors.New("closedlist: unknown tool")
	ErrArgs        = errors.New("closedlist: invalid arguments")
	ErrTooFast     = errors.New("closedlist: too many calls this minute; try again in a minute")
	ErrDayFull     = errors.New("closedlist: the calls of today are used up; try again tomorrow (UTC)")
	ErrOwner       = errors.New("closedlist: this tool waits for the owner, who has to accept a change of it")
	ErrNoRun       = errors.New("closedlist: no such run of yours")
	ErrBusy        = errors.New("closedlist: too much is running already; try again later")
	ErrStorage     = errors.New("closedlist: could not be counted")
)

const (
	MaxArgsBytes = runs.MaxParamsBytes
	// CallWait is how long a call waits for its run before it answers the run's id.
	CallWait = 90 * time.Second
	MaxWait  = 90 * time.Second

	maxFollow = 32
	maxLists  = 4096
)

// Tool is one entry of a list: a skill function, or one of Popcan's ready tools, with what the owner fixed and accepted for it.
type Tool struct {
	Name        string                     `json:"name"`
	Description string                     `json:"description"`
	Function    string                     `json:"function,omitempty"`
	Ready       string                     `json:"ready,omitempty"`
	Fixed       map[string]json.RawMessage `json:"fixed,omitempty"`
	// Input is what the caller may send: without what is fixed.
	Input json.RawMessage `json:"input"`
	// Wrapped inputs hold the function's parameters under "params".
	Wrapped bool                  `json:"wrapped,omitempty"`
	Mutates bool                  `json:"mutates"`
	Rights  skills.FunctionRights `json:"rights"`
}

type Limits struct {
	// PerCaller is how many calls one caller of the list may make in a minute, 0 as many as the list. What it is refused counts for nobody.
	PerCaller int
	PerMinute int
	PerDay    int
}

// Caller is somebody from outside. Kind is one skills.Outside knows; ID sees its own runs only.
type Caller struct {
	Kind  string
	ID    string
	Label string
	// List is the id all callers of one list share: their calls and what they send count together.
	List   string
	Tools  []Tool
	Limits Limits
}

// Today is the day calls are counted on.
func Today(now time.Time) int64 { return now.Unix() / (24 * 60 * 60) }

// Skills is the caller as skill functions see it. It always carries its list.
func (c Caller) Skills() skills.Caller {
	list := map[string]skills.FunctionRights{}
	for _, t := range c.Tools {
		if t.Function != "" {
			list[t.Function] = t.Rights
		}
	}
	return skills.Caller{Kind: c.Kind, ID: c.ID, Unattended: true, List: list, Allow: func(need string) bool { return !skills.NeverOutside(need) }}
}

// Fits says whether the function still takes what the owner fixed: a renamed parameter would leave it open to the caller.
func (t Tool) Fits(g skills.Grant) bool {
	if len(t.Fixed) == 0 {
		return true
	}
	input, wrapped := toolbox.FunctionInput(g.Function.Params)
	if wrapped {
		return false
	}
	_, err := toolbox.FixInput(input, t.Fixed, nil)
	return err == nil
}

func (c Caller) tool(name string) (Tool, bool) {
	i := slices.IndexFunc(c.Tools, func(t Tool) bool { return t.Name == name })
	if i < 0 {
		return Tool{}, false
	}
	return c.Tools[i], true
}

// Answer is what a caller learns: a run is its id, its status and what it answered, never its steps, logs or place on the phone.
type Answer struct {
	Status string
	Run    string
	Result json.RawMessage
	Error  string
	// Function is the reference of the function that ran.
	Function string
	// Failure says what kind of failure it was; its details are the owner's.
	Failure *skills.Failure
}

type Functions interface {
	Authorize(ctx context.Context, c skills.Caller, slug, name string) (skills.Grant, error)
}

type Runs interface {
	Submit(ctx context.Context, req runs.Request) (runs.SkillRun, error)
	Wait(ctx context.Context, id string, max time.Duration) (runs.SkillRun, error)
	Get(ctx context.Context, id string) (runs.SkillRun, error)
}

type Ready interface {
	CallReady(ctx context.Context, c toolbox.Caller, name string, args json.RawMessage) (toolbox.Result, error)
}

// Counted is Days in the server's database.
type Counted struct{ Q *db.Queries }

const keepDays = 30

func (d Counted) Take(ctx context.Context, list string, day int64, max int) (bool, error) {
	if err := d.Q.StartListDay(ctx, db.StartListDayParams{List: list, Day: day}); err != nil {
		return false, err
	}
	n, err := d.Q.TakeListCall(ctx, db.TakeListCallParams{List: list, Day: day, Most: int64(max)})
	if err == nil {
		_ = d.Q.PruneListCalls(ctx, day-keepDays)
	}
	return n == 1, err
}

func (d Counted) Return(ctx context.Context, list string, day int64) error {
	return d.Q.ReturnListCall(ctx, db.ReturnListCallParams{List: list, Day: day})
}

// Days counts the calls of a list on a day (UTC, in days since 1970). Take counts one and answers false when max is reached;
// Return takes back one that did not start.
type Days interface {
	Take(ctx context.Context, list string, day int64, max int) (bool, error)
	Return(ctx context.Context, list string, day int64) error
}

type Deps struct {
	Functions Functions
	Runs      Runs
	Ready     Ready
	Days      Days
	Now       func() time.Time
	// Wait replaces CallWait in tests.
	Wait time.Duration
}

type Service struct {
	d       Deps
	mu      sync.Mutex
	minute  int64
	minutes map[string]int
}

func New(d Deps) *Service {
	if d.Wait <= 0 {
		d.Wait = CallWait
	}
	return &Service{d: d, minutes: map[string]int{}}
}

func (s *Service) fast(c Caller) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if m := s.d.Now().Unix() / 60; m != s.minute {
		s.minute = m
		clear(s.minutes)
	}
	keys := []string{c.List}
	own := c.List + "\x00" + c.ID
	if most := c.Limits.PerCaller; most > 0 {
		if s.minutes[own] >= most {
			return true
		}
		keys = append(keys, own)
	}
	if n, known := s.minutes[c.List]; n >= c.Limits.PerMinute || !known && len(s.minutes) >= maxLists {
		return true
	}
	for _, k := range keys {
		s.minutes[k]++
	}
	return false
}

// Call runs a tool of the caller's list. Every call counts against the minute, and one that passed every check against the day.
func (s *Service) Call(ctx context.Context, c Caller, name string, args json.RawMessage) (Answer, error) {
	if !skills.Outside(c.Kind) || c.ID == "" || c.List == "" {
		return Answer{}, ErrUnknownTool
	}
	if s.fast(c) {
		return Answer{}, ErrTooFast
	}
	t, ok := c.tool(name)
	if !ok {
		return Answer{}, ErrUnknownTool
	}
	args, err := t.arguments(args)
	if err != nil {
		return Answer{}, err
	}
	if t.Function != "" {
		return s.function(ctx, c, t, args)
	}
	if err := s.count(ctx, c, Today(s.d.Now())); err != nil {
		return Answer{}, err
	}
	res, err := s.d.Ready.CallReady(ctx, toolbox.Caller{Kind: c.Kind, ID: c.ID, Label: c.Label, Fixed: t.Fixed, List: c.List}, t.Ready, args)
	if err != nil {
		return Answer{}, err
	}
	out := json.RawMessage(res.Text)
	if !json.Valid(out) {
		out, _ = json.Marshal(res.Text)
	}
	return Answer{Status: runs.StatusDone, Result: out}, nil
}

func (s *Service) count(ctx context.Context, c Caller, day int64) error {
	ok, err := s.d.Days.Take(ctx, c.List, day, c.Limits.PerDay)
	if err != nil {
		return ErrStorage
	}
	if !ok {
		return ErrDayFull
	}
	return nil
}

func (t Tool) arguments(raw json.RawMessage) (json.RawMessage, error) {
	if len(raw) == 0 || string(raw) == "null" {
		raw = json.RawMessage("{}")
	}
	if err := scripthost.ValidateArgs(t.Input, raw, MaxArgsBytes); err != nil {
		return nil, fmt.Errorf("%w: %s", ErrArgs, strings.TrimPrefix(err.Error(), scripthost.ErrInvalid.Error()+": "))
	}
	var in map[string]json.RawMessage
	if json.Unmarshal(raw, &in) != nil {
		return nil, ErrArgs
	}
	if t.Wrapped {
		return in["params"], nil
	}
	for k := range t.Fixed {
		if _, given := in[k]; given {
			return nil, fmt.Errorf("%w: the owner set %q", ErrArgs, k)
		}
	}
	if in == nil {
		in = map[string]json.RawMessage{}
	}
	maps.Copy(in, t.Fixed)
	return json.Marshal(in)
}

func (s *Service) function(ctx context.Context, c Caller, t Tool, args json.RawMessage) (Answer, error) {
	slug, fn, err := skills.CallRef(c.Kind, t.Function)
	if err != nil {
		return Answer{}, ErrUnknownTool
	}
	one := c
	one.Tools = []Tool{t}
	sc := one.Skills()
	g, err := s.d.Functions.Authorize(ctx, sc, slug, fn)
	if err != nil {
		return Answer{}, waits(err)
	}
	if !t.Fits(g) {
		return Answer{}, ErrOwner
	}
	day := Today(s.d.Now())
	if err := s.count(ctx, c, day); err != nil {
		return Answer{}, err
	}
	r, err := s.d.Runs.Submit(ctx, runs.Request{Ref: t.Function, Params: args, Caller: sc, CallerLabel: c.Label, ForTask: c.List})
	if err != nil {
		_ = s.d.Days.Return(context.WithoutCancel(ctx), c.List, day)
	}
	if errors.Is(err, runs.ErrQueueFull) {
		return Answer{}, ErrBusy
	}
	if err != nil {
		return Answer{}, err
	}
	return s.follow(ctx, r, s.d.Wait)
}

func waits(err error) error {
	for _, e := range []error{skills.ErrNotApproved, skills.ErrNewRights, skills.ErrDenied, skills.ErrNotFound} {
		if errors.Is(err, e) {
			return ErrOwner
		}
	}
	return err
}

// Wait answers a run the caller started, once it ended or needs the owner, or as it is after max.
func (s *Service) Wait(ctx context.Context, c Caller, run string, max time.Duration) (Answer, error) {
	if !skills.Outside(c.Kind) || c.ID == "" {
		return Answer{}, ErrNoRun
	}
	if s.fast(c) {
		return Answer{}, ErrTooFast
	}
	r, err := s.d.Runs.Get(ctx, run)
	if err != nil || !c.owns(r) {
		return Answer{}, ErrNoRun
	}
	return s.follow(ctx, r, min(max, MaxWait))
}

func (c Caller) owns(r runs.SkillRun) bool { return r.CallerKind == c.Kind && r.CallerID == c.ID }

// follow goes on with the runs that continue r after the owner answered.
func (s *Service) follow(ctx context.Context, r runs.SkillRun, max time.Duration) (Answer, error) {
	end := time.Now().Add(max)
	for range maxFollow {
		var err error
		switch {
		case r.Status == runs.StatusContinued && r.ContinuedAs != "":
			r, err = s.d.Runs.Get(ctx, r.ContinuedAs)
		case active(r) && time.Until(end) > 0 && ctx.Err() == nil:
			r, err = s.d.Runs.Wait(ctx, r.ID, time.Until(end))
		default:
			return Answer{Status: r.Status, Run: r.ID, Result: r.Result, Error: r.Error, Function: r.Ref, Failure: r.Failure}, nil
		}
		if err != nil {
			return Answer{}, err
		}
	}
	return Answer{Status: r.Status, Run: r.ID}, nil
}

func active(r runs.SkillRun) bool {
	return r.Status == runs.StatusQueued || r.Status == runs.StatusRunning
}
