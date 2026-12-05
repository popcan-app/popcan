package toolbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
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
)

type Caller struct {
	Kind  string
	ID    string
	Label string
	Can   func(scope string) bool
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
	return skills.Caller{Kind: c.Kind, ID: c.ID, Allow: func(need string) bool { return c.can(skills.NeedScope(need)) }}
}

func (c Caller) widgetOwner() string { return c.Kind + ":" + c.ID }

type Image struct {
	MIME string
	Data []byte
}

type Result struct {
	Text   string
	Images []Image
}

type Tool struct {
	Name        string
	Description string
	Scope       string
	Mutates     bool
	Schema      json.RawMessage
	Call        func(ctx context.Context, c Caller, args json.RawMessage) (Result, error)
}

type Box struct {
	tools []Tool
}

func New(tools ...Tool) (*Box, error) {
	seen := map[string]bool{}
	for _, t := range tools {
		if seen[t.Name] || t.Call == nil {
			return nil, fmt.Errorf("toolbox: duplicate or empty tool %s", t.Name)
		}
		if _, err := scripthost.ParseSchema(t.Schema); err != nil {
			return nil, fmt.Errorf("toolbox: schema of %s: %w", t.Name, err)
		}
		seen[t.Name] = true
	}
	sorted := slices.Clone(tools)
	slices.SortFunc(sorted, func(a, b Tool) int { return strings.Compare(a.Name, b.Name) })
	return &Box{tools: sorted}, nil
}

func (b *Box) List(c Caller) []Tool {
	out := make([]Tool, 0, len(b.tools))
	for _, t := range b.tools {
		if c.can(t.Scope) {
			out = append(out, t)
		}
	}
	return out
}

func (b *Box) Find(name string) (Tool, bool) {
	i := slices.IndexFunc(b.tools, func(t Tool) bool { return t.Name == name })
	if i < 0 {
		return Tool{}, false
	}
	return b.tools[i], true
}

func (b *Box) Call(ctx context.Context, c Caller, name string, args json.RawMessage) (res Result, err error) {
	t, ok := b.Find(name)
	if !ok {
		return Result{}, ErrUnknownTool
	}
	if !c.can(t.Scope) {
		return Result{}, ErrDenied
	}
	if len(args) == 0 || string(args) == "null" {
		args = json.RawMessage("{}")
	}
	if len(args) > MaxArgsBytes {
		return Result{}, ErrArgs
	}
	if err := scripthost.Validate(t.Schema, args, MaxArgsBytes); err != nil {
		return Result{}, fmt.Errorf("%w: %s", ErrArgs, strings.TrimPrefix(err.Error(), scripthost.ErrInvalid.Error()+": "))
	}
	defer func() {
		if r := recover(); r != nil {
			res, err = Result{}, errors.New("toolbox: tool failed")
		}
	}()
	res, err = t.Call(ctx, c, args)
	if err != nil {
		return Result{}, err
	}
	res.Text = capText(res.Text, MaxTextBytes)
	if len(res.Images) > MaxImages {
		res.Images = res.Images[:MaxImages]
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
	for _, known := range []error{
		ErrUnknownTool, ErrDenied, agenttools.ErrUnavailable, agenttools.ErrUnsupported, agenttools.ErrNotFound,
		agenttools.ErrInvalid, agenttools.ErrDenied, agenttools.ErrTooLarge, skills.ErrNotApproved, skills.ErrNotFound, skills.ErrDenied,
	} {
		if errors.Is(err, known) {
			return err.Error()
		}
	}
	if errors.Is(err, ErrArgs) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return err.Error()
	}
	for _, sh := range []error{scripthost.ErrScript, scripthost.ErrTimeout, scripthost.ErrCapability, scripthost.ErrTooLarge} {
		if errors.Is(err, sh) {
			return err.Error()
		}
	}
	return "the tool failed"
}

func decode[T any](args json.RawMessage) (T, error) {
	var v T
	if err := json.Unmarshal(args, &v); err != nil {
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
