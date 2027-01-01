package toolbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/agentdata"
	"github.com/popcan-app/popcan/internal/agentpolicy"
	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/assets"
	"github.com/popcan-app/popcan/internal/barcode"
	"github.com/popcan-app/popcan/internal/calendar"
	"github.com/popcan-app/popcan/internal/calls"
	"github.com/popcan-app/popcan/internal/contacts"
	"github.com/popcan-app/popcan/internal/errtext"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/mail"
	"github.com/popcan-app/popcan/internal/mcpclient"
	"github.com/popcan-app/popcan/internal/pages"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/signals"
	"github.com/popcan-app/popcan/internal/signin"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/slots"
	"github.com/popcan-app/popcan/internal/tasks"
	"github.com/popcan-app/popcan/internal/wallet"
	"github.com/popcan-app/popcan/internal/widgets"
	"github.com/popcan-app/popcan/internal/work"
	"github.com/popcan-app/popcan/internal/workspace"
)

var (
	ErrUnknownTool = errors.New("toolbox: unknown tool")
	ErrDenied      = errors.New("toolbox: scope missing")
	ErrArgs        = errors.New("toolbox: invalid arguments")
	ErrScreenText  = errors.New("toolbox: the owner does not let agents read screen text")
)

const (
	MaxArgsBytes = 8 << 20
	MaxTextBytes = 96 << 10
	MaxImages    = 4
	MaxCardBytes = 512 << 10
)

type Caller struct {
	Kind  string
	ID    string
	Label string
	// Draft keeps the drafts of one chat apart from the caller's others.
	Draft string
	Can   func(scope string) bool
	// Unattended callers have no person at the other end: a schedule, or a token the owner marked autonomous.
	Unattended bool
	// ShowsCards is the owner's word that the client shows cards, for one that does not say so itself.
	ShowsCards bool
	// Lite callers get only tools with a Lite view, and approved functions as tools of their own.
	Lite bool
	// Holds is what the caller's scopes say before its mode narrows them. It limits what runs for the caller: approved
	// functions, and the tools a lite caller is offered. Nil means Can.
	Holds func(scope string) bool
	// Task is the task whose chat this is; its snapshots and its database are open to it.
	Task string
	// Client is the API token whose words an agent acts on here.
	Client string
	// Fixed are arguments the owner set for this caller; a tool keeps to them also where an id could lead elsewhere.
	Fixed map[string]json.RawMessage
	// List is the closed list of a caller from outside; what it sends counts for the list.
	List string
	// App is the app on the server this chat sets up. Such a caller has the tools for that app and no other.
	App string
	// Room is how many bytes of one answer the program in between passes on whole, zero when it does not cut.
	Room int
	// ready names the one ready tool this call is for.
	ready string
}

func (c Caller) holds(scope string) bool {
	if c.Holds == nil || scope == "" || c.Kind == "owner" {
		return c.can(scope)
	}
	return c.Holds(scope)
}

// offered is the tool as this caller gets it. False is the same as no such tool.
func (c Caller) offered(t Tool) (Tool, bool) {
	if t.Name == MoreTool {
		return t, c.List == "" && c.ready == ""
	}
	if c.App != "" {
		t, ok := inApp(t)
		return inParts(t), ok
	}
	if t.OfApp {
		return Tool{}, false
	}
	if t.OfTask && (c.Task == "" || c.Lite || c.Client != "") || t.OfChat && (c.Kind != "agent" || c.Lite || c.Client != "") || t.NoClients && c.Client != "" {
		return Tool{}, false
	}
	if !c.Lite {
		return t, t.Lite == nil || !t.Lite.Only
	}
	if t.Lite == nil {
		return t, c.ready != "" && c.ready == t.Name
	}
	if t.Lite.Description != "" {
		t.Description = t.Lite.Description
	}
	if t.Lite.Schema != nil {
		t.Schema = t.Lite.Schema
	}
	t.Leased, t.Digest = false, false
	return t, true
}

// allowed is whether the caller's rights cover the tool it is offered.
func (c Caller) allowed(t Tool) bool {
	if c.Lite {
		return c.holds(t.Scope)
	}
	return c.can(t.Scope)
}

func (c Caller) can(scope string) bool {
	if scope == "" {
		return true
	}
	if c.Kind == "owner" {
		return true
	}
	return c.Can != nil && c.Can(scope)
}

func (c Caller) Skills() skills.Caller {
	if c.Kind == "owner" {
		return skills.Caller{Kind: "owner"}
	}
	return skills.Caller{Kind: c.Kind, ID: c.ID, Draft: c.Draft, Unattended: c.Unattended, Allow: func(need string) bool {
		return c.holds(skills.NeedScope(need)) && (need != "notifications" || !c.Lite && c.Client == "")
	}}
}

func (c Caller) widgetOwner() string { return c.Kind + ":" + c.ID }

type Image struct {
	MIME string
	Data []byte
}

// Card is what a tool shows the owner in a chat next to its text, which always says everything the card does.
type Card struct {
	Name string
	Data json.RawMessage
	// Brief goes to a client in place of Data, which then travels where no model reads it. For data too long for a model
	// or not meant for one.
	Brief json.RawMessage
	// Private makes what only the card may see, never the model or the stored chat. It runs when a client shows the card.
	Private func(ctx context.Context) map[string]any
	// Confirms cards carry a code that allows something. They need a client known to show cards; a guess is not enough.
	Confirms bool
}

type Result struct {
	Text   string
	Images []Image
	Card   *Card
	// First is how long the parts of a long text are at most, when the tool wants them shorter than the caller takes.
	First int
}

// CardSpec names the card a tool's results are shown in and the tools that card may call.
type CardSpec struct {
	Name  string
	Calls []string
}

type Tool struct {
	Name        string
	Description string
	Scope       string
	Mutates     bool
	// Leased tools reach the phone: they run inside a work and take an optional "work" id.
	Leased bool
	// Group is empty for the base set; other tools are listed only when their group is asked for.
	Group  string
	Schema json.RawMessage
	// Mend puts arguments that models often get wrong into the form of the schema, before they are checked.
	Mend func(args json.RawMessage) json.RawMessage
	Call func(ctx context.Context, c Caller, args json.RawMessage) (Result, error)

	// Kept says that a call is answered from memory. Nil never is.
	Kept func(ctx context.Context, c Caller, args json.RawMessage) bool

	Card *CardSpec

	// Digest tools act on the phone and append a report of what changed to their result.
	Digest bool
	// OfTask tools exist only in the chat of a prompt task.
	OfTask bool
	// OfChat tools exist only in the owner's chats with an agent and work on the chat they are called in.
	OfChat bool
	// Function is the approved skill function this tool calls, for tools made of functions.
	Function string
	// Lite offers the tool to lite callers. A tool without it does not exist for them, so a new tool starts hidden.
	Lite *Lite
	// On is false while the owner has this part of Popcan off: the tool does not exist then. Nil is always on.
	On func(ctx context.Context) bool
	// Asks tools wait for the owner's yes before every call.
	Asks bool
	// NoClients tools do not exist in the chat of a client: they show the owner's widgets and pages (DECISIONS 145).
	NoClients bool
	// OfApp tools exist only in the chat that sets an app up.
	OfApp bool
}

func (t Tool) on(ctx context.Context) bool { return t.On == nil || t.On(ctx) }

// Lite is a tool as lite callers get it: never leased, and in other words or with fewer arguments where set.
type Lite struct {
	Description string
	Schema      json.RawMessage
	// Only hides the tool from everyone else.
	Only bool
}

// Rules are the owner's answers about agents.
type Rules interface {
	// May refuses a scope the answers close.
	May(ctx context.Context, scope string) error
	// Step answers whether a call that needs an answer of its own goes ahead now. It asks the owner when it has to.
	Step(ctx context.Context, c Caller, tool string, args json.RawMessage) error
}

// SetRules is called before the first call. Nobody but the owner's own session is free of them.
func (b *Box) SetRules(r Rules) { b.rules = r }

// narrowed is the caller with the rights the owner's answers leave.
func (b *Box) narrowed(ctx context.Context, c Caller) Caller {
	if b.rules == nil || c.Kind == "owner" {
		return c
	}
	narrow := func(f func(string) bool) func(string) bool {
		if f == nil {
			return nil
		}
		return func(scope string) bool { return f(scope) && b.rules.May(ctx, scope) == nil }
	}
	c.Can, c.Holds = narrow(c.Can), narrow(c.Holds)
	return c
}

type Box struct {
	deps      Deps
	tools     []Tool
	takesWork map[string]bool
	works     *work.Service
	obs       *observer
	mask      *signin.Mask
	rules     Rules
	external  External
	extMu     sync.Mutex
	extOffers []mcpclient.Offer
	extTools  []Tool
	held      *answers
}

func New(tools ...Tool) (*Box, error) {
	seen, takesWork := map[string]bool{}, map[string]bool{}
	sorted := slices.Clone(tools)
	for i, t := range sorted {
		if seen[t.Name] || t.Call == nil {
			return nil, fmt.Errorf("toolbox: duplicate or empty tool %s", t.Name)
		}
		if t.Leased {
			sorted[i].Schema = withWork(t.Schema)
		}
		if t.Digest {
			sorted[i].Schema = withObserve(sorted[i].Schema)
		}
		sch, err := scripthost.ParseSchema(sorted[i].Schema)
		if err != nil {
			return nil, fmt.Errorf("toolbox: schema of %s: %w", t.Name, err)
		}
		if t.Lite != nil && t.Lite.Schema != nil {
			if _, err := scripthost.ParseSchema(t.Lite.Schema); err != nil {
				return nil, fmt.Errorf("toolbox: lite schema of %s: %w", t.Name, err)
			}
		}
		_, takesWork[t.Name] = sch.Properties["work"]
		seen[t.Name] = true
	}
	slices.SortFunc(sorted, func(a, b Tool) int { return strings.Compare(a.Name, b.Name) })
	return &Box{tools: sorted, takesWork: takesWork, held: &answers{}}, nil
}

func withWork(schema json.RawMessage) json.RawMessage {
	var m map[string]any
	if json.Unmarshal(schema, &m) != nil {
		return schema
	}
	props, _ := m["properties"].(map[string]any)
	if props == nil {
		props = map[string]any{}
	}
	props["work"] = workProp()
	m["properties"] = props
	b, err := json.Marshal(m)
	if err != nil {
		return schema
	}
	return b
}

func withoutWork(args json.RawMessage) json.RawMessage {
	var m map[string]json.RawMessage
	if json.Unmarshal(args, &m) != nil {
		return args
	}
	if _, ok := m["work"]; !ok {
		return args
	}
	delete(m, "work")
	b, err := json.Marshal(m)
	if err != nil {
		return args
	}
	return b
}

// withoutDevice drops the "device" id clients sent while a server had several devices. No
// tool declares one. Where the id alone meant something, its replacement takes its place:
// lease_request asked for the main display, assets_save and image_codes for a screenshot.
func withoutDevice(tool string, args json.RawMessage) json.RawMessage {
	var m map[string]json.RawMessage
	if json.Unmarshal(args, &m) != nil {
		return args
	}
	raw, ok := m["device"]
	var id *string
	if !ok || json.Unmarshal(raw, &id) != nil {
		return args
	}
	delete(m, "device")
	if id != nil && *id != "" {
		key, value := "", ""
		switch tool {
		case "lease_request":
			key, value = "display", "0"
		case "assets_save", "image_codes":
			key, value = "screen", "true"
		}
		if _, set := m[key]; key != "" && !set {
			m[key] = json.RawMessage(value)
		}
	}
	b, err := json.Marshal(m)
	if err != nil {
		return args
	}
	return b
}

const (
	GroupSkill = "skill"
	// GroupCard holds tools only a card calls. Listing apart hides them from models and protects nothing: Call checks the scope.
	GroupCard = "card"
	// GroupMore holds the tools that reach the functions past MaxFunctionTools.
	GroupMore = "more"
)

func (b *Box) List(c Caller, groups ...string) []Tool {
	c = b.narrowed(context.Background(), c)
	out := make([]Tool, 0, len(b.tools))
	for _, t := range b.tools {
		if v, ok := c.offered(t); ok && t.on(context.Background()) && c.allowed(v) && (t.Group == "" || slices.Contains(groups, t.Group)) {
			out = append(out, v)
		}
	}
	if slices.Contains(groups, GroupExternal) && c.ReachesExternal() {
		for _, t := range b.externalTools() {
			if c.allowed(t) {
				out = append(out, t)
			}
		}
	}
	return out
}

func (b *Box) Find(name string) (Tool, bool) {
	i := slices.IndexFunc(b.tools, func(t Tool) bool { return t.Name == name })
	if i < 0 {
		return b.findExternal(name)
	}
	return b.tools[i], true
}

// Call runs a tool. Secrets the server typed are hidden in whatever it answers, errors included.
func (b *Box) Call(ctx context.Context, c Caller, name string, args json.RawMessage) (Result, error) {
	res, err := b.call(ctx, c, name, args)
	if b.mask.Active() {
		res.Text = string(b.mask.Bytes([]byte(res.Text)))
		if res.Card != nil {
			res.Card.Data, res.Card.Brief = b.mask.Bytes(res.Card.Data), b.mask.Bytes(res.Card.Brief)
		}
		if err != nil {
			if text := Message(err); b.mask.Text(text) != text {
				err = &maskedError{text: b.mask.Text(text)}
			}
		}
	}
	if err == nil {
		res.Text = b.fits(ctx, c, name, res)
	}
	return res, err
}

type maskedError struct{ text string }

func (e *maskedError) Error() string { return e.text }

func (b *Box) call(ctx context.Context, c Caller, name string, args json.RawMessage) (res Result, err error) {
	t, ok := b.Find(name)
	switch {
	case ok && t.Group == GroupExternal:
		ok = c.ReachesExternal()
	case ok:
		if t, ok = c.offered(t); ok {
			ok = t.on(ctx)
		}
	case c.Lite:
		t, ok = b.function(ctx, c, name)
	}
	if !ok {
		return Result{}, ErrUnknownTool
	}
	if !c.allowed(t) {
		return Result{}, ErrDenied
	}
	if b.rules != nil && c.Kind != "owner" {
		if err := b.rules.May(ctx, t.Scope); err != nil {
			return Result{}, err
		}
		c = b.narrowed(ctx, c)
	}
	if len(args) == 0 || string(args) == "null" {
		args = json.RawMessage("{}")
	}
	if len(args) > MaxArgsBytes {
		return Result{}, ErrArgs
	}
	if t.Function == "" && t.Group != GroupExternal {
		if c.Lite || !b.takesWork[t.Name] {
			args = withoutWork(args)
		}
		args = withoutDevice(t.Name, args)
		if t.Mend != nil {
			args = t.Mend(args)
		}
	}
	if args, err = c.forApp(t, args); err != nil {
		return Result{}, err
	}
	if err := scripthost.ValidateArgs(t.Schema, args, MaxArgsBytes); err != nil {
		return Result{}, fmt.Errorf("%w: %s", ErrArgs, strings.TrimPrefix(err.Error(), scripthost.ErrInvalid.Error()+": "))
	}
	if b.rules != nil && c.Kind != "owner" && t.Function == "" {
		if err := b.rules.Step(ctx, c, t.Name, args); err != nil {
			return Result{}, err
		}
	}
	if !b.mayRead(ctx, c, t, args) {
		return Result{Text: manyPages}, nil
	}
	defer func() {
		if r := recover(); r != nil {
			res, err = Result{}, errors.New("toolbox: tool failed")
		}
	}()
	once := false
	if t.Leased && b.works != nil {
		_, joined := work.From(ctx)
		once = !joined && namedWork(args) == ""
		wctx, done, err := b.inWork(ctx, c, args)
		if err != nil {
			return Result{}, err
		}
		defer done()
		ctx = wctx
	} else if _, ok := work.From(ctx); ok && b.works != nil {
		_, _ = b.works.Renew(ctx)
	}
	res, err = t.Call(ctx, c, args)
	if q, ok := errors.AsType[*work.Queued](err); ok {
		if once {
			q.Once()
		}
		return jsonText(q)
	}
	if err != nil {
		return Result{}, err
	}
	if t.Digest && b.obs != nil {
		if r := b.obs.report(ctx, args); r != "" {
			res.Text += "\n\n" + r
		}
	}
	if len(res.Text) > maxHeld {
		res.Text = capText(res.Text, maxHeld)
	}
	if len(res.Images) > MaxImages {
		res.Images = res.Images[:MaxImages]
	}
	if res.Card != nil && (t.Card == nil || res.Card.Name != t.Card.Name || len(res.Card.Data) > MaxCardBytes) {
		res.Card = nil
	}
	return res, nil
}

func capText(s string, n int) string {
	if len(s) <= n {
		return s
	}
	s = s[:n]
	for !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s + "\n[truncated]"
}

func Message(err error) string {
	if m, ok := errors.AsType[*maskedError](err); ok {
		return m.text
	}
	if text, ok := signInMessage(err); ok {
		return text
	}
	if e, ok := errors.AsType[*ChatError](err); ok {
		return e.Text
	}
	if text, ok := askMessage(err); ok {
		return text
	}
	for _, lease := range []error{work.ErrNoLease, work.ErrNotFound, work.ErrEnded, slots.ErrRevoked, slots.ErrPreempted, slots.ErrDisplayLost, slots.ErrQueueFull} {
		if errors.Is(err, lease) {
			return errtext.Of(lease)
		}
	}
	for _, known := range []error{
		ErrUnknownTool, ErrDenied, ErrTrafficHidden, ErrScreenText, agentpolicy.ErrPaused, agentpolicy.ErrRefused, agentpolicy.ErrAsked, agentpolicy.ErrDenied, agentpolicy.ErrNothing, agenttools.ErrUnavailable, agenttools.ErrUnsupported, agenttools.ErrNotFound,
		agenttools.ErrInvalid, agenttools.ErrDenied, agenttools.ErrTooLarge, agenttools.ErrLease, agenttools.ErrRejected, skills.ErrNotApproved, skills.ErrNotFound, skills.ErrDenied,
		skills.ErrStale, skills.ErrChanged, skills.ErrInvalid, workspace.ErrEditing, ErrResume, ErrQuestion,
		signals.ErrDenied, signals.ErrInvalid, signals.ErrNoLink, signals.ErrOpened, mail.ErrForbidden, mail.ErrNotFound, mail.ErrInvalid, mail.ErrNoSMTP, mail.ErrNoSender, mail.ErrSend, mail.ErrUnsure, calls.ErrDenied, calls.ErrNotFound, calls.ErrInvalid, calls.ErrNoVoice, calls.ErrPaused, calls.ErrFull, ErrCallWait,
		assets.ErrInvalid, assets.ErrTooLarge, assets.ErrNotFound, assets.ErrTooMany,
		widgets.ErrInvalid, widgets.ErrNotFound, widgets.ErrForbidden, widgets.ErrTooMany,
		wallet.ErrInvalid, wallet.ErrNotFound, wallet.ErrFull, wallet.ErrOwnerOnly, wallet.ErrUnavailable,
		tasks.ErrNotFound, tasks.ErrInvalid, tasks.ErrTooMany, tasks.ErrTooOften, tasks.ErrPromptTooOften, tasks.ErrDenied, tasks.ErrAgentDenied, tasks.ErrNoToken, tasks.ErrCron, tasks.ErrOwned, tasks.ErrFile,
		calendar.ErrInvalid, calendar.ErrNotFound, calendar.ErrFull, calendar.ErrChanged, contacts.ErrInvalid, contacts.ErrNotFound, contacts.ErrFull, contacts.ErrChanged, contacts.ErrForbidden,
		inbox.ErrInvalid, inbox.ErrNotFound, inbox.ErrNotPending, errClientButton, ErrNoChat, ErrChatBusy, ErrNoRepair,
		ErrOwnerPresses, ErrNoAttachment, widgets.ErrPaused, widgets.ErrKeyUsed, pages.ErrNotFound, pages.ErrParams, pages.ErrLink, pages.ErrNotDrawn, pages.ErrInvalid, pages.ErrKeyUsed,
		serverapps.ErrNotFound, serverapps.ErrInvalid, serverapps.ErrBusy, serverapps.ErrState, serverapps.ErrNoData, run.ErrAway, serverapps.ErrTaken, serverapps.ErrChanged, serverapps.ErrYes, serverapps.ErrValue, serverapps.ErrFull, serverapps.ErrOften, serverapps.ErrUnavailable, serverapps.ErrNotBuilt, serverapps.ErrNoPage, serverapps.ErrSecure, serverapps.ErrBroken, serverapps.ErrFit, serverapps.ErrParts, serverapps.ErrPack, serverapps.ErrNotice, serverapps.ErrFilesFull, serverapps.ErrName, serverapps.ErrFileThere, serverapps.ErrNoText,
		agentdata.ErrInvalid, agentdata.ErrDenied, agentdata.ErrTooLarge, agentdata.ErrNotFound, agentdata.ErrFailed,
	} {
		if errors.Is(err, known) {
			return errtext.Of(err)
		}
	}
	if _, ok := errors.AsType[*serverapps.RecipeError](err); ok {
		return errtext.Of(err)
	}
	if _, ok := errors.AsType[*barcode.Error](err); ok {
		return errtext.Of(err)
	}
	if errors.Is(err, ErrArgs) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return errtext.Of(err)
	}
	for _, sh := range []error{scripthost.ErrScript, scripthost.ErrTimeout, scripthost.ErrCapability, scripthost.ErrTooLarge, scripthost.ErrUnavailable} {
		if errors.Is(err, sh) {
			return errtext.Of(err)
		}
	}
	return "the tool failed"
}

func decode[T any](args json.RawMessage) (T, error) {
	var v T
	if err := json.Unmarshal(args, &v); err != nil {
		if path, want, got, ok := scripthost.TypeMismatch(err); ok {
			return v, fmt.Errorf("%w: %s must be %s; got %s", ErrArgs, path, want, got)
		}
		return v, ErrArgs
	}
	return v, nil
}

func jsonText(v any) (Result, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return Result{}, err
	}
	return Result{Text: string(b)}, nil
}
