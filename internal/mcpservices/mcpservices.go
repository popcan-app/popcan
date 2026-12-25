// Package mcpservices keeps the owner's MCP services: a name, a closed list of tools, limits, and one key per program.
package mcpservices

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/closedlist"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/sendlimits"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
	"github.com/popcan-app/popcan/internal/toolbox"
)

var (
	ErrNotFound = errors.New("mcpservices: no such service")
	ErrNoKey    = errors.New("mcpservices: no such key")
	ErrInvalid  = errors.New("mcpservices: invalid service")
	ErrTaken    = errors.New("mcpservices: another service has this name")
	ErrTooMany  = errors.New("mcpservices: too many")
	ErrStorage  = errors.New("mcpservices: could not be saved")
	// ErrUnauthorized is the same for a wrong key, another service's key and a service that does not exist.
	ErrUnauthorized = errors.New("mcpservices: the key is not valid here")
)

// RightsError says what a function may do that the request did not accept.
type RightsError struct {
	Tool string
	More []string
}

func (e *RightsError) Error() string {
	return "mcpservices: accept what " + e.Tool + " may do first: " + strings.Join(e.More, ", ")
}

const (
	// KeyPrefix starts a service's key. auth.Authenticate knows no such prefix, so a key is nobody anywhere else.
	KeyPrefix = "pck_"

	MaxServices = 50
	MaxKeys     = 20
	MaxTools    = 32
	// WaitTool is the name of the tool that waits for a run; no other tool may have it.
	WaitTool = "runs_wait"

	DefaultPerMinute = 60
	DefaultPerDay    = 2000
	DefaultSends     = 20

	// KeyWarning is how long before its end the owner hears of a key that is not used.
	KeyWarning = 3 * 24 * time.Hour

	maxTitle  = 80
	maxText   = 500
	maxFixed  = 8 << 10
	keyTouch  = time.Minute
	maxKeyLen = 128
)

var (
	validName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)
	validTool = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]{0,47}$`)
)

type McpServiceLimits struct {
	PerMinute   int `json:"perMinute" minimum:"1" maximum:"600" doc:"Calls of all its keys in one minute"`
	PerDay      int `json:"perDay" minimum:"1" maximum:"100000" doc:"Calls of all its keys in one day (UTC)"`
	SendsPerDay int `json:"sendsPerDay" minimum:"0" maximum:"1000" doc:"SMS, and apart from them mail recipients, in 24 hours; above it the owner is asked"`
}

func (l McpServiceLimits) valid() bool {
	return l.PerMinute >= 1 && l.PerMinute <= 600 && l.PerDay >= 1 && l.PerDay <= 100_000 && l.SendsPerDay >= 0 && l.SendsPerDay <= 1000
}

type McpServiceToolInput struct {
	Name        string                     `json:"name" minLength:"1" maxLength:"48" pattern:"^[a-zA-Z][a-zA-Z0-9_-]{0,47}$"`
	Description string                     `json:"description,omitempty" maxLength:"600" doc:"By default the function's or the ready tool's own"`
	Function    string                     `json:"function,omitempty" maxLength:"130" doc:"An approved skill function, slug#function; either this or ready"`
	Ready       string                     `json:"ready,omitempty" maxLength:"48" doc:"One of mcp-service-ready"`
	Fixed       map[string]json.RawMessage `json:"fixed,omitempty" doc:"Arguments the owner sets; the program neither sees nor changes them"`
	Rights      *skills.FunctionRights     `json:"rights,omitempty" doc:"What the owner saw that the function may do, and accepts for this service"`
}

type McpServiceInput struct {
	Title       string                `json:"title" minLength:"1" maxLength:"80"`
	Description string                `json:"description,omitempty" maxLength:"500"`
	Enabled     *bool                 `json:"enabled,omitempty"`
	Tools       []McpServiceToolInput `json:"tools" maxItems:"32"`
	Limits      *McpServiceLimits     `json:"limits,omitempty"`
}

const (
	StateReady   = "ready"
	StateWaiting = "waiting"
)

type McpServiceTool struct {
	Name        string                     `json:"name"`
	Description string                     `json:"description"`
	Function    string                     `json:"function,omitempty"`
	Ready       string                     `json:"ready,omitempty"`
	Fixed       map[string]json.RawMessage `json:"fixed,omitempty"`
	Input       json.RawMessage            `json:"input"`
	Mutates     bool                       `json:"mutates"`
	Rights      skills.FunctionRights      `json:"rights"`
	Asks        *skills.FunctionRights     `json:"asks,omitempty" doc:"All the function may do now, while new names something: sent back as rights, it is accepted"`
	State       string                     `json:"state" enum:"ready,waiting" doc:"waiting: the function is not approved now, may do more than was accepted here, or no longer takes what is fixed"`
	New         []string                   `json:"new" doc:"What the function may do now and was not accepted here"`
	Reads       []string                   `json:"reads" enum:"mail,sms,calls,events,wallet,site,apps,mcp" doc:"Where it reads text that others wrote"`
	Sends       []string                   `json:"sends" enum:"mail,sms" doc:"What it sends to a receiver the program chooses"`
	SendsTo     []string                   `json:"sendsTo,omitempty" doc:"The only receivers of its mail, when the owner fixed them"`
}

type McpServiceKey struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Created  int64  `json:"created"`
	LastUsed int64  `json:"lastUsed,omitempty"`
	Lapses   int64  `json:"lapses,omitempty" doc:"When it ends if it is not used before"`
}

type McpService struct {
	Name          string               `json:"name"`
	Path          string               `json:"path" doc:"Its address on this server"`
	Title         string               `json:"title"`
	Description   string               `json:"description,omitempty"`
	Enabled       bool                 `json:"enabled"`
	Tools         []McpServiceTool     `json:"tools"`
	Limits        McpServiceLimits     `json:"limits"`
	Keys          []McpServiceKey      `json:"keys"`
	CallsToday    int                  `json:"callsToday"`
	ReadsAndSends bool                 `json:"readsAndSends" doc:"It reads text of others and can send: that text may contain orders for the program that calls it"`
	Updated       int64                `json:"updated"`
	File          string               `json:"file,omitempty" doc:"Its folder in the workspace when it is made from code there: title, description and tools follow the approved code, and it goes when the folder goes"`
	Schedules     []McpServiceSchedule `json:"schedules" doc:"What the service does by itself, from its code"`
	Check         *McpServiceCheck     `json:"check,omitempty" doc:"The harmless call Popcan makes once a day, when the code names one"`
}

type McpReadyTool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Input       json.RawMessage `json:"input"`
	Mutates     bool            `json:"mutates"`
	Fixes       []string        `json:"fixes" doc:"Arguments that can be set with fixed"`
}

type Functions interface {
	Offer(ctx context.Context, ref string) (skills.Grant, error)
}

type Box interface {
	Ready() []toolbox.ReadyTool
	ReadyInput(name string, fixed map[string]json.RawMessage) (json.RawMessage, error)
}

type SendLimits interface {
	SetTask(ctx context.Context, id string, l sendlimits.SendLimitSet) error
	TaskGone(ctx context.Context, id string) error
}

type Deps struct {
	Q         *db.Queries
	Functions Functions
	Box       Box
	Lists     *closedlist.Service
	Limits    SendLimits
	// Files makes services from the code in services/, and Runs calls their daily checks.
	Files Files
	Runs  Runs
	// Schedules may be nil, and so may the functions below it.
	Schedules Schedules
	// RequestOf is the item of the Inbox a waiting run asks the owner with, or nothing.
	RequestOf func(ctx context.Context, run string) string
	// Ended is told after a key or a service went or was turned off.
	Ended func(ctx context.Context)
	// Repairing says that an agent repairs the function ref now.
	Repairing func(ctx context.Context, ref string) bool
	// ChatOf is the agent chat whose drafts an actor holds, empty when it is none.
	ChatOf func(ctx context.Context, actor string) string
	// Ending tells the owner that the key of a program ends soon.
	Ending func(ctx context.Context, service, program string, at time.Time) error
	// MaxIdle is how long a key lives without being used, 0 for as long as it is not removed.
	MaxIdle func(ctx context.Context) time.Duration
	Now     func() time.Time
}

type Service struct {
	d  Deps
	mu sync.Mutex
}

func New(d Deps) *Service { return &Service{d: d} }

func (s *Service) row(ctx context.Context, name string) (db.McpService, error) {
	r, err := s.d.Q.GetMCPService(ctx, name)
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	if err != nil {
		return r, ErrStorage
	}
	return r, nil
}

func toolsOf(r db.McpService) []closedlist.Tool {
	var out []closedlist.Tool
	_ = json.Unmarshal([]byte(r.Tools), &out)
	return out
}

func (s *Service) List(ctx context.Context) ([]McpService, error) {
	rows, err := s.d.Q.ListMCPServices(ctx)
	if err != nil {
		return nil, ErrStorage
	}
	out := make([]McpService, 0, len(rows))
	all := s.modules(ctx, rows...)
	for _, r := range rows {
		v, err := s.view(ctx, r, all)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

func (s *Service) Get(ctx context.Context, name string) (McpService, error) {
	r, err := s.row(ctx, name)
	if err != nil {
		return McpService{}, err
	}
	return s.view(ctx, r, s.modules(ctx, r))
}

// modules are the skills when one of the services is made from code. Without them such a service shows what is stored of it.
func (s *Service) modules(ctx context.Context, rows ...db.McpService) []skills.Skill {
	if s.d.Files == nil || !slices.ContainsFunc(rows, func(r db.McpService) bool { return r.Module != "" }) {
		return nil
	}
	all, err := s.d.Files.List(ctx)
	if err != nil {
		return nil
	}
	return all
}

func (s *Service) view(ctx context.Context, r db.McpService, all []skills.Skill) (McpService, error) {
	tools := toolsOf(r)
	v := McpService{
		Name: r.Name, Path: "/mcp/" + r.Name, Title: r.Title, Description: r.Description, Enabled: r.Enabled == 1, Tools: make([]McpServiceTool, 0, len(tools)), Keys: []McpServiceKey{},
		Limits: McpServiceLimits{PerMinute: int(r.PerMinute), PerDay: int(r.PerDay), SendsPerDay: int(r.SendsPerDay)}, ReadsAndSends: readsAndSends(tools), Updated: r.UpdatedAt, File: folder(r),
	}
	v.Schedules = []McpServiceSchedule{}
	if i := slices.IndexFunc(all, func(sk skills.Skill) bool { return r.Module != "" && sk.Slug == r.Module }); i >= 0 {
		v.Check = s.checkView(ctx, r, all[i])
		var err error
		if v.Schedules, err = s.schedules(ctx, all[i]); err != nil {
			return v, err
		}
	}
	for _, t := range tools {
		w := McpServiceTool{Name: t.Name, Description: t.Description, Function: t.Function, Ready: t.Ready, Fixed: t.Fixed, Input: t.Input, Mutates: t.Mutates, Rights: t.Rights, State: StateReady, New: []string{}, Reads: readsOf(t), Sends: []string{}}
		w.Sends, w.SendsTo = sendsOf(t)
		if t.Function != "" {
			g, err := s.d.Functions.Offer(ctx, t.Function)
			if err == nil {
				w.New = append(w.New, t.Rights.Beyond(g.Rights())...)
				if len(w.New) > 0 {
					all := g.Rights()
					w.Asks = &all
				}
			}
			if err != nil || len(w.New) > 0 || !t.Fits(g) {
				w.State = StateWaiting
			}
		}
		v.Tools = append(v.Tools, w)
	}
	keys, err := s.d.Q.ListMCPServiceKeys(ctx, r.ID)
	if err != nil {
		return v, ErrStorage
	}
	for _, k := range keys {
		if !s.lapsed(k) {
			v.Keys = append(v.Keys, keyOf(k))
		}
	}
	n, err := s.d.Q.ListCallsOn(ctx, db.ListCallsOnParams{List: r.ID, Day: closedlist.Today(s.d.Now())})
	if err != nil {
		return v, ErrStorage
	}
	v.CallsToday = int(n)
	return v, nil
}

var readySources = map[string]string{"calendar_list": "events", "mail_read": "mail", "mail_search": "mail", "wallet_list": "wallet"}

var needSources = map[string]string{"mail": "mail", "sms": "sms", "calls": "calls", "web": "site", "net": "site", "traffic": "site", "devices": "apps", "apps": "apps", "appdata": "apps", "mcp": "mcp"}

// readsOf names where a tool gets text that others wrote.
func readsOf(t closedlist.Tool) []string {
	out := []string{}
	if from := readySources[t.Ready]; from != "" {
		out = append(out, from)
	}
	for _, n := range t.Rights.Needs {
		kind, _, _ := strings.Cut(n, ":")
		switch n {
		case "mail.send", "sms.send":
			continue
		case "calendar.read":
			out = append(out, "events")
		case "wallet.read":
			out = append(out, "wallet")
		}
		area, _, _ := strings.Cut(kind, ".")
		if from := needSources[area]; from != "" {
			out = append(out, from)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// sendsOf is what a tool sends to whom the program likes, or to whom alone when the owner fixed the receivers.
func sendsOf(t closedlist.Tool) (kinds, to []string) {
	kinds = []string{}
	if t.Ready == "mail_send" {
		if json.Unmarshal(t.Fixed["to"], &to) == nil && len(to) > 0 {
			return kinds, to
		}
		return []string{"mail"}, nil
	}
	for _, n := range t.Rights.Needs {
		if kind, ok := strings.CutSuffix(n, ".send"); ok && (kind == "mail" || kind == "sms") {
			kinds = append(kinds, kind)
		}
	}
	return kinds, nil
}

func readsAndSends(tools []closedlist.Tool) bool {
	return slices.ContainsFunc(tools, func(t closedlist.Tool) bool { return len(readsOf(t)) > 0 }) && slices.ContainsFunc(tools, func(t closedlist.Tool) bool {
		kinds, _ := sendsOf(t)
		return len(kinds) > 0 || slices.Contains(t.Rights.Risk, "sends")
	})
}

// Ready are Popcan's own tools that a service can have without code.
func (s *Service) Ready() []McpReadyTool {
	out := []McpReadyTool{}
	for _, t := range s.d.Box.Ready() {
		out = append(out, McpReadyTool{Name: t.Name, Description: t.Description, Input: t.Schema, Mutates: t.Mutates, Fixes: t.Fixes})
	}
	return out
}

func (s *Service) tool(ctx context.Context, in McpServiceToolInput, old []closedlist.Tool) (closedlist.Tool, error) {
	bad := func(why string) (closedlist.Tool, error) {
		return closedlist.Tool{}, fmt.Errorf("%w: tool %s %s", ErrInvalid, textcap.Line(in.Name, 48), why)
	}
	if !validTool.MatchString(in.Name) || in.Name == WaitTool {
		return bad("needs another name")
	}
	if (in.Function == "") == (in.Ready == "") {
		return bad("needs either function or ready")
	}
	b, err := json.Marshal(in.Fixed)
	if err != nil || len(b) > maxFixed {
		return bad("fixes too much")
	}
	// As they are stored, so that the same values compare equal below.
	in.Fixed = nil
	if json.Unmarshal(b, &in.Fixed) != nil {
		return bad("cannot fix these arguments")
	}
	if len(in.Fixed) == 0 {
		in.Fixed = nil
	}
	t := closedlist.Tool{Name: in.Name, Description: textcap.Line(in.Description, 600), Function: in.Function, Ready: in.Ready, Fixed: in.Fixed}
	if in.Ready != "" {
		i := slices.IndexFunc(s.d.Box.Ready(), func(r toolbox.ReadyTool) bool { return r.Name == in.Ready })
		if i < 0 {
			return bad("names no ready tool")
		}
		r := s.d.Box.Ready()[i]
		input, err := s.d.Box.ReadyInput(in.Ready, in.Fixed)
		if err != nil {
			return bad("cannot fix these arguments")
		}
		if t.Description == "" {
			t.Description = r.Description
		}
		t.Input, t.Mutates = input, r.Mutates
		t.Rights = skills.FunctionRights{Needs: []string{}, Hosts: []string{}, Risk: []string{}, Mutates: r.Mutates}
		return t, nil
	}
	slug, fn, err := skills.ParseRef(in.Function)
	if err != nil {
		return bad("names no function")
	}
	t.Function = slug + "#" + fn
	i := slices.IndexFunc(old, func(o closedlist.Tool) bool {
		return o.Name == t.Name && o.Function == t.Function && reflect.DeepEqual(o.Fixed, t.Fixed)
	})
	accepted := skills.FunctionRights{}
	switch {
	case in.Rights != nil:
		accepted = *in.Rights
	case i >= 0:
		accepted = old[i].Rights
	}
	g, err := s.d.Functions.Offer(ctx, t.Function)
	var more []string
	if err == nil {
		more = accepted.Beyond(g.Rights())
	}
	if (err != nil || len(more) > 0) && i >= 0 && in.Rights == nil {
		// It goes on waiting for the owner; the rest of the service can change meanwhile.
		kept := old[i]
		if t.Description != "" {
			kept.Description = t.Description
		}
		return kept, nil
	}
	if err != nil {
		return closedlist.Tool{}, err
	}
	if len(more) > 0 {
		return closedlist.Tool{}, &RightsError{Tool: t.Name, More: more}
	}
	input, wrapped := toolbox.FunctionInput(g.Function.Params)
	if wrapped && len(t.Fixed) > 0 {
		return bad("takes no named arguments that could be fixed")
	}
	if input, err = toolbox.FixInput(input, t.Fixed, nil); err != nil {
		return bad("cannot fix these arguments")
	}
	if t.Description == "" {
		t.Description = textcap.Line(g.Function.Why, 600)
	}
	t.Input, t.Wrapped, t.Rights = input, wrapped, g.Rights()
	t.Mutates = t.Rights.Mutates || len(t.Rights.Risk) > 0
	return t, nil
}

func (s *Service) build(ctx context.Context, in McpServiceInput, r *db.McpService) error {
	in.Title, in.Description = textcap.Line(in.Title, maxTitle), textcap.Line(in.Description, maxText)
	if in.Title == "" || len(in.Tools) > MaxTools {
		return ErrInvalid
	}
	old := toolsOf(*r)
	tools := make([]closedlist.Tool, 0, len(in.Tools))
	for _, ti := range in.Tools {
		if slices.ContainsFunc(tools, func(t closedlist.Tool) bool { return t.Name == ti.Name }) {
			return fmt.Errorf("%w: two tools have one name", ErrInvalid)
		}
		t, err := s.tool(ctx, ti, old)
		if err != nil {
			return err
		}
		tools = append(tools, t)
	}
	if err := s.settings(in, r); err != nil {
		return err
	}
	if err := s.keepToMailbox(tools); err != nil {
		return err
	}
	b, err := json.Marshal(tools)
	if err != nil {
		return ErrInvalid
	}
	r.Title, r.Description, r.Tools, r.UpdatedAt = in.Title, in.Description, string(b), s.d.Now().Unix()
	return nil
}

// keepToMailbox makes the one mailbox that the owner fixed for searching hold for reading as well.
func (s *Service) keepToMailbox(tools []closedlist.Tool) error {
	var box json.RawMessage
	for _, t := range tools {
		if t.Ready != "mail_search" {
			continue
		}
		at := t.Fixed["mailbox"]
		if len(at) == 0 || len(box) > 0 && string(at) != string(box) {
			return nil
		}
		box = at
	}
	if len(box) == 0 {
		return nil
	}
	for i, t := range tools {
		if t.Ready != "mail_read" || len(t.Fixed["mailbox"]) > 0 {
			continue
		}
		fixed := map[string]json.RawMessage{"mailbox": box}
		input, err := s.d.Box.ReadyInput(t.Ready, fixed)
		if err != nil {
			return fmt.Errorf("%w: tool %s cannot be kept to the mailbox", ErrInvalid, t.Name)
		}
		tools[i].Fixed, tools[i].Input = fixed, input
	}
	return nil
}

func (s *Service) settings(in McpServiceInput, r *db.McpService) error {
	if l := in.Limits; l != nil {
		if !l.valid() {
			return fmt.Errorf("%w: limits", ErrInvalid)
		}
		r.PerMinute, r.PerDay, r.SendsPerDay = int64(l.PerMinute), int64(l.PerDay), int64(l.SendsPerDay)
	}
	if in.Enabled != nil {
		r.Enabled = 0
		if *in.Enabled {
			r.Enabled = 1
		}
	}
	return nil
}

func (s *Service) limit(ctx context.Context, r db.McpService) error {
	n := int(r.SendsPerDay)
	l := sendlimits.SendLimits{Day: &n}
	if err := s.d.Limits.SetTask(ctx, r.ID, sendlimits.SendLimitSet{SMS: l, Mail: l}); err != nil {
		return ErrStorage
	}
	return nil
}

func (s *Service) Create(ctx context.Context, name string, in McpServiceInput) (McpService, error) {
	if !validName.MatchString(name) {
		return McpService{}, fmt.Errorf("%w: name", ErrInvalid)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.row(ctx, name); err == nil {
		return McpService{}, ErrTaken
	} else if !errors.Is(err, ErrNotFound) {
		return McpService{}, err
	}
	if n, err := s.d.Q.CountMCPServices(ctx); err != nil {
		return McpService{}, ErrStorage
	} else if n >= MaxServices {
		return McpService{}, ErrTooMany
	}
	r := db.McpService{ID: ids.New("svc_"), Name: name, Enabled: 1, PerMinute: DefaultPerMinute, PerDay: DefaultPerDay, SendsPerDay: DefaultSends, CreatedAt: s.d.Now().Unix()}
	if err := s.build(ctx, in, &r); err != nil {
		return McpService{}, err
	}
	if err := s.limit(ctx, r); err != nil {
		return McpService{}, err
	}
	if err := s.d.Q.InsertMCPService(ctx, db.InsertMCPServiceParams(r)); err != nil {
		return McpService{}, ErrStorage
	}
	return s.view(ctx, r, s.modules(ctx, r))
}

// Update replaces a service. A tool whose function may do more than was accepted needs the owner's rights anew.
func (s *Service) Update(ctx context.Context, name string, in McpServiceInput) (McpService, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.row(ctx, name)
	if err != nil {
		return McpService{}, err
	}
	if r.Module != "" {
		if len(in.Tools) > 0 {
			return McpService{}, fmt.Errorf("%w; change its tools there", ErrFile)
		}
		if err := s.settings(in, &r); err != nil {
			return McpService{}, err
		}
		r.UpdatedAt = s.d.Now().Unix()
	} else if err := s.build(ctx, in, &r); err != nil {
		return McpService{}, err
	}
	if err := s.save(ctx, r); err != nil {
		return McpService{}, err
	}
	return s.view(ctx, r, s.modules(ctx, r))
}

func (s *Service) save(ctx context.Context, r db.McpService) error {
	if err := s.limit(ctx, r); err != nil {
		return err
	}
	n, err := s.d.Q.UpdateMCPService(ctx, db.UpdateMCPServiceParams{
		Title: r.Title, Description: r.Description, Enabled: r.Enabled, Tools: r.Tools, PerMinute: r.PerMinute, PerDay: r.PerDay, SendsPerDay: r.SendsPerDay, UpdatedAt: r.UpdatedAt, ID: r.ID,
	})
	if err != nil || n != 1 {
		return ErrStorage
	}
	if r.Enabled != 1 {
		s.ended(ctx)
	}
	return nil
}

// Delete removes a service and its keys. One made from code goes with its skill and everything the skill keeps.
func (s *Service) Delete(ctx context.Context, name string) error {
	r, err := s.row(ctx, name)
	if err != nil {
		return err
	}
	if r.Module != "" {
		if s.d.Files == nil {
			return ErrFile
		}
		if err := s.d.Files.Delete(ctx, r.Module, "Owner"); err != nil && !errors.Is(err, skills.ErrNotFound) {
			return err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.drop(ctx, r)
}

func keyOf(k db.McpServiceKey) McpServiceKey {
	return McpServiceKey{ID: k.ID, Name: k.Name, Created: k.CreatedAt, LastUsed: k.LastUsedAt, Lapses: k.ExpiresAt}
}

func (s *Service) lapsed(k db.McpServiceKey) bool {
	return k.ExpiresAt > 0 && k.ExpiresAt <= s.d.Now().Unix()
}

func (s *Service) lapse(ctx context.Context) int64 {
	if idle := s.d.MaxIdle(ctx); idle > 0 {
		return s.d.Now().Add(idle).Unix()
	}
	return 0
}

// CreateKey makes a key for one program. Only its hash is kept.
func (s *Service) CreateKey(ctx context.Context, service, name string) (string, McpServiceKey, error) {
	if name = textcap.Line(name, 80); name == "" {
		return "", McpServiceKey{}, fmt.Errorf("%w: the key needs a name", ErrInvalid)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.row(ctx, service)
	if err != nil {
		return "", McpServiceKey{}, err
	}
	keys, err := s.d.Q.ListMCPServiceKeys(ctx, r.ID)
	if err != nil {
		return "", McpServiceKey{}, ErrStorage
	}
	live := 0
	for _, k := range keys {
		if s.lapsed(k) {
			_, _ = s.d.Q.DeleteMCPServiceKey(ctx, db.DeleteMCPServiceKeyParams{ID: k.ID, Service: r.ID})
			continue
		}
		live++
	}
	if live >= MaxKeys {
		return "", McpServiceKey{}, ErrTooMany
	}
	token, err := auth.NewToken(KeyPrefix)
	if err != nil {
		return "", McpServiceKey{}, err
	}
	k := db.McpServiceKey{ID: ids.New("svk_"), Service: r.ID, Name: name, KeyHash: auth.HashToken(token), CreatedAt: s.d.Now().Unix(), ExpiresAt: s.lapse(ctx)}
	if err := s.d.Q.InsertMCPServiceKey(ctx, db.InsertMCPServiceKeyParams{ID: k.ID, Service: k.Service, Name: k.Name, KeyHash: k.KeyHash, CreatedAt: k.CreatedAt, ExpiresAt: k.ExpiresAt}); err != nil {
		return "", McpServiceKey{}, ErrStorage
	}
	return token, keyOf(k), nil
}

func (s *Service) DeleteKey(ctx context.Context, service, id string) error {
	r, err := s.row(ctx, service)
	if err != nil {
		return err
	}
	n, err := s.d.Q.DeleteMCPServiceKey(ctx, db.DeleteMCPServiceKeyParams{ID: id, Service: r.ID})
	if err != nil {
		return ErrStorage
	}
	if n == 0 {
		return ErrNoKey
	}
	s.ended(ctx)
	return nil
}

func (s *Service) caller(k db.McpServiceKey, r db.McpService) (closedlist.Caller, error) {
	if r.Enabled != 1 || s.lapsed(k) {
		return closedlist.Caller{}, ErrUnauthorized
	}
	return closedlist.Caller{
		Kind: skills.CallerService, ID: k.ID, Label: textcap.Line(r.Title, 40) + " (" + textcap.Line(k.Name, 30) + ")", List: r.ID, Tools: toolsOf(r),
		Limits: closedlist.Limits{PerMinute: int(r.PerMinute), PerDay: int(r.PerDay)},
	}, nil
}

// Open checks a key at the address of one service.
func (s *Service) Open(ctx context.Context, name, key string) (*Door, error) {
	if !strings.HasPrefix(key, KeyPrefix) || len(key) > maxKeyLen {
		return nil, ErrUnauthorized
	}
	row, err := s.d.Q.MCPServiceByKey(ctx, auth.HashToken(key))
	if err != nil || row.McpService.Name != name {
		return nil, ErrUnauthorized
	}
	c, err := s.caller(row.McpServiceKey, row.McpService)
	if err != nil {
		return nil, err
	}
	if now := s.d.Now(); now.Unix()-row.McpServiceKey.LastUsedAt >= int64(keyTouch/time.Second) {
		_ = s.d.Q.UseMCPServiceKey(ctx, db.UseMCPServiceKeyParams{LastUsedAt: now.Unix(), ExpiresAt: s.lapse(ctx), ID: row.McpServiceKey.ID})
	}
	return &Door{lists: s.d.Lists, c: c, title: row.McpService.Title, text: row.McpService.Description}, nil
}

// CallerOf is the caller a kept run belongs to, with what is left of its list now.
func (s *Service) CallerOf(ctx context.Context, keyID string) (closedlist.Caller, error) {
	row, err := s.d.Q.MCPServiceByKeyID(ctx, keyID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return closedlist.Caller{}, ErrStorage
	}
	if err != nil {
		return closedlist.Caller{}, ErrUnauthorized
	}
	return s.caller(row.McpServiceKey, row.McpService)
}

// WarnDue tells the owner about keys that end within KeyWarning because no program uses them, once for each time they lapse.
func (s *Service) WarnDue(ctx context.Context) error {
	if s.d.Ending == nil {
		return nil
	}
	now := s.d.Now()
	keys, err := s.d.Q.MCPServiceKeysEnding(ctx, db.MCPServiceKeysEndingParams{Now: now.Unix(), Until: now.Add(KeyWarning).Unix()})
	if err != nil {
		return ErrStorage
	}
	for _, k := range keys {
		if err := s.d.Ending(ctx, k.McpService.Title, k.McpServiceKey.Name, time.Unix(k.McpServiceKey.ExpiresAt, 0)); err != nil {
			return err
		}
		if s.d.Q.WarnedMCPServiceKey(ctx, k.McpServiceKey.ID) != nil {
			return ErrStorage
		}
	}
	return nil
}
