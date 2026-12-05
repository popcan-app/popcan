package agenttools

import (
	"context"
	"errors"
)

var (
	ErrUnavailable = errors.New("agenttools: devices unavailable")
	ErrUnsupported = errors.New("agenttools: operation unsupported")
	ErrNotFound    = errors.New("agenttools: not found")
	ErrInvalid     = errors.New("agenttools: invalid request")
	ErrDenied      = errors.New("agenttools: denied by policy")
	ErrTooLarge    = errors.New("agenttools: limit exceeded")
)

type Device struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	State    string    `json:"state"`
	Displays []Display `json:"displays"`
}

type Display struct {
	ID     int    `json:"id"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Holder string `json:"holder,omitempty"`
}

type Image struct {
	Format string `json:"format"`
	Data   []byte `json:"data"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

type Selector struct {
	Text     string `json:"text,omitempty"`
	Resource string `json:"resource,omitempty"`
	Desc     string `json:"desc,omitempty"`
	Class    string `json:"class,omitempty"`
	Index    int    `json:"index,omitempty"`
}

type Action struct {
	Kind      string `json:"kind" enum:"click,longClick,setText,scroll,focus"`
	Text      string `json:"text,omitempty"`
	Direction string `json:"direction,omitempty" enum:",up,down,left,right"`
}

type UINode struct {
	Class     string   `json:"class,omitempty"`
	Text      string   `json:"text,omitempty"`
	Desc      string   `json:"desc,omitempty"`
	Resource  string   `json:"resource,omitempty"`
	Package   string   `json:"package,omitempty"`
	Bounds    [4]int   `json:"bounds"`
	Clickable bool     `json:"clickable,omitempty"`
	Enabled   bool     `json:"enabled,omitempty"`
	Focused   bool     `json:"focused,omitempty"`
	Checked   bool     `json:"checked,omitempty"`
	Children  []UINode `json:"children,omitempty"`
}

type App struct {
	Package string `json:"package"`
	Label   string `json:"label"`
	System  bool   `json:"system"`
}

type Command struct {
	ID   string   `json:"id"`
	Args []string `json:"args"`
}

type CommandResult struct {
	ExitCode  int    `json:"exitCode"`
	Output    string `json:"output"`
	Truncated bool   `json:"truncated"`
}

type Devices interface {
	List(ctx context.Context) ([]Device, error)
	Screenshot(ctx context.Context, id string, display int) (Image, error)
	Tap(ctx context.Context, id string, display, x, y int) error
	Swipe(ctx context.Context, id string, display, x1, y1, x2, y2, durationMs int) error
	Key(ctx context.Context, id string, display int, key string) error
	Text(ctx context.Context, id string, display int, text string) error
	UITree(ctx context.Context, id string, display int) (UINode, error)
	Act(ctx context.Context, id string, display int, sel Selector, act Action) error
	LaunchApp(ctx context.Context, id string, display int, pkg string) error
	StopApp(ctx context.Context, id, pkg string) error
	Apps(ctx context.Context, id string) ([]App, error)
	Shell(ctx context.Context, id string, cmd Command) (CommandResult, error)
}

type PageOptions struct {
	Format   string `json:"format" enum:"markdown,html,links,images"`
	MaxBytes int    `json:"maxBytes,omitempty"`
}

type Link struct {
	Href string `json:"href"`
	Text string `json:"text"`
}

type ImageRef struct {
	Src string `json:"src"`
	Alt string `json:"alt"`
}

type Page struct {
	URL      string     `json:"url"`
	Title    string     `json:"title"`
	HTML     string     `json:"html,omitempty"`
	Markdown string     `json:"markdown,omitempty"`
	Links    []Link     `json:"links,omitempty"`
	Images   []ImageRef `json:"images,omitempty"`
}

type WebContent interface {
	Page(ctx context.Context, deviceID string, display int, opts PageOptions) (Page, error)
}

type File struct {
	Name string `json:"name"`
	Data []byte `json:"data"`
}

type ExecRequest struct {
	Argv      []string `json:"argv"`
	Files     []File   `json:"files,omitempty"`
	TimeoutMs int      `json:"timeoutMs,omitempty"`
	Hosts     []string `json:"hosts,omitempty"`
}

type ExecResult struct {
	ExitCode  int    `json:"exitCode"`
	Stdout    string `json:"stdout"`
	Stderr    string `json:"stderr"`
	Files     []File `json:"files,omitempty"`
	Truncated bool   `json:"truncated"`
	Millis    int64  `json:"millis"`
}

type Sandbox interface {
	Exec(ctx context.Context, req ExecRequest) (ExecResult, error)
}
