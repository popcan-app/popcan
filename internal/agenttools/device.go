package agenttools

import (
	"context"
	"errors"
	"fmt"
)

var (
	ErrUnavailable = errors.New("agenttools: unavailable")
	ErrUnsupported = errors.New("agenttools: operation unsupported")
	ErrNotFound    = errors.New("agenttools: not found")
	ErrInvalid     = errors.New("agenttools: invalid request")
	ErrDenied      = errors.New("agenttools: denied by policy")
	ErrTooLarge    = errors.New("agenttools: limit exceeded")
	ErrLease       = errors.New("agenttools: no lease on the device")
	ErrRejected    = errors.New("agenttools: refused on the device")
)

// ErrKept is ErrDenied for an app the owner keeps from agents.
var ErrKept = fmt.Errorf("%w: the owner keeps the app on the screen, or the one you named, from being read (Settings › Accessibility)", ErrDenied)

// ErrReadingOff is ErrDenied for what needs the screen read while the owner turned that off.
var ErrReadingOff = fmt.Errorf("%w: the owner turned reading the screen off (Settings › Accessibility); you only have pictures of it (device_screenshot)", ErrDenied)

// ErrNoField is ErrRejected for text while no text field of the display has the focus.
var ErrNoField = fmt.Errorf("%w: no text field has the focus on this display, so nothing was typed. Tap the field first and type again. An app that reads keys itself, such as a terminal or a game, takes no text: press its keys with device_key (devices.key in a skill)", ErrRejected)

// ErrAppClosed is ErrRejected for an app that ended right after its start.
var ErrAppClosed = fmt.Errorf("%w: the app ended right after it opened", ErrRejected)

const MaxProfileUser = 999

func ValidProfile(user int) bool {
	return user >= 0 && user <= MaxProfileUser
}

type Profile struct {
	User    int    `json:"user"`
	Type    string `json:"type"`
	Name    string `json:"name,omitempty"`
	Running bool   `json:"running"`
	Created bool   `json:"created"`
	Storage *bool  `json:"storage,omitempty"`
}

type DeviceStatus struct {
	State    string    `json:"state"`
	Off      bool      `json:"off,omitempty"`
	Displays []Display `json:"displays"`
	Features []string  `json:"features,omitempty"`
	Profiles []Profile `json:"profiles,omitempty"`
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
	Role     string `json:"role,omitempty"`
	Name     string `json:"name,omitempty"`
	Exact    bool   `json:"exact,omitempty"`
	Index    int    `json:"index,omitempty"`
}

type Action struct {
	Kind      string `json:"kind" enum:"click,longClick,setText,scroll,focus"`
	Text      string `json:"text,omitempty"`
	Direction string `json:"direction,omitempty" enum:",up,down,left,right"`
}

type UINode struct {
	Class     string `json:"class,omitempty"`
	Role      string `json:"role,omitempty"`
	Name      string `json:"name,omitempty"`
	Text      string `json:"text,omitempty"`
	Desc      string `json:"desc,omitempty"`
	Resource  string `json:"resource,omitempty"`
	Package   string `json:"package,omitempty"`
	Bounds    [4]int `json:"bounds"`
	Clickable bool   `json:"clickable,omitempty"`
	Enabled   bool   `json:"enabled,omitempty"`
	Focused   bool   `json:"focused,omitempty"`
	Checked   bool   `json:"checked,omitempty"`
	Selected  bool   `json:"selected,omitempty"`
	// Hidden is in the tree but not on the screen, such as what is scrolled out.
	Hidden    bool     `json:"hidden,omitempty"`
	Sensitive bool     `json:"sensitive,omitempty"`
	Moving    bool     `json:"moving,omitempty"`
	Children  []UINode `json:"children,omitempty"`
	Truncated bool     `json:"truncated,omitempty"`
}

type App struct {
	Package string `json:"package"`
	Label   string `json:"label"`
	System  bool   `json:"system"`
	Frozen  bool   `json:"frozen,omitempty"`
}

type Command struct {
	ID   string   `json:"id"`
	Args []string `json:"args"`
}

type ShellLister interface {
	ShellCommands(ctx context.Context) ([]string, error)
}

type Profiler interface {
	Profiles(ctx context.Context) ([]Profile, error)
	EnsureProfile(ctx context.Context, name string) (Profile, error)
}

type AppFreezer interface {
	FreezeApp(ctx context.Context, pkg string, profile int, frozen bool) error
}

type ScreenWatcher interface {
	// WatchScreen tells of changes on a display until stop. The phone says nothing of some, such as those of a page
	// nobody looks at, so a caller still reads the screen now and then. changed is closed when no more will come.
	WatchScreen(ctx context.Context, display int) (changed <-chan struct{}, stop func(), err error)
}

type CommandResult struct {
	ExitCode  int    `json:"exitCode"`
	Output    string `json:"output"`
	Truncated bool   `json:"truncated"`
}

type Devices interface {
	Status(ctx context.Context) (DeviceStatus, error)
	Screenshot(ctx context.Context, display int) (Image, error)
	Tap(ctx context.Context, display, x, y int) error
	Swipe(ctx context.Context, display, x1, y1, x2, y2, durationMs int) error
	Key(ctx context.Context, display int, key string) error
	Text(ctx context.Context, display int, text string) error
	UITree(ctx context.Context, display int) (UINode, error)
	Act(ctx context.Context, display int, sel Selector, act Action) error
	LaunchApp(ctx context.Context, display int, pkg string, profile int) error
	// RestartApp stops an app and launches it, when it may be launched at all.
	RestartApp(ctx context.Context, display int, pkg string, profile int) error
	StopApp(ctx context.Context, pkg string, profile int) error
	Apps(ctx context.Context, profile int) ([]App, error)
	Shell(ctx context.Context, cmd Command) (CommandResult, error)
}

type PageOptions struct {
	Page     string `json:"page,omitempty"`
	Format   string `json:"format" enum:"markdown,text,html,links,images,forms"`
	MaxBytes int    `json:"maxBytes,omitempty"`
	Full     bool   `json:"full,omitempty"`
}

type Link struct {
	Href string `json:"href"`
	Text string `json:"text"`
}

type ImageRef struct {
	Src string `json:"src"`
	Alt string `json:"alt"`
}

type FormField struct {
	Tag          string   `json:"tag"`
	Type         string   `json:"type,omitempty"`
	Name         string   `json:"name,omitempty"`
	Label        string   `json:"label,omitempty"`
	Placeholder  string   `json:"placeholder,omitempty"`
	Value        string   `json:"value,omitempty"`
	ValueOmitted bool     `json:"valueOmitted,omitempty"`
	Checked      bool     `json:"checked,omitempty"`
	Required     bool     `json:"required,omitempty"`
	Disabled     bool     `json:"disabled,omitempty"`
	Options      []string `json:"options,omitempty"`
	Visible      bool     `json:"visible"`
}

type Form struct {
	Action string      `json:"action,omitempty"`
	Method string      `json:"method,omitempty"`
	Name   string      `json:"name,omitempty"`
	Fields []FormField `json:"fields"`
}

type Page struct {
	ID        string     `json:"id,omitempty"`
	URL       string     `json:"url"`
	Title     string     `json:"title"`
	HTML      string     `json:"html,omitempty"`
	Markdown  string     `json:"markdown,omitempty"`
	Text      string     `json:"text,omitempty"`
	Links     []Link     `json:"links,omitempty"`
	Images    []ImageRef `json:"images,omitempty"`
	Forms     []Form     `json:"forms,omitempty"`
	Truncated bool       `json:"truncated,omitempty"`
}

type WebPage struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Title   string `json:"title"`
	URL     string `json:"url"`
	Package string `json:"package,omitempty"`
	Display *int   `json:"display,omitempty"`
	// Session is empty for the shared one.
	Session string `json:"session,omitempty"`
	Visible bool   `json:"visible"`
}

type Navigation struct {
	ID     string `json:"id"`
	URL    string `json:"url"`
	Loaded bool   `json:"loaded"`
	Opened bool   `json:"opened,omitempty"`
	// Session is the separate one a caller named.
	Session string `json:"session,omitempty"`
}

type WebContent interface {
	Pages(ctx context.Context, display *int) ([]WebPage, error)
	Page(ctx context.Context, display int, opts PageOptions) (Page, error)
	Navigate(ctx context.Context, display int, page, url string) (Navigation, error)
	// OpenBrowser answers a page of the session on the display, and whether it had to be opened.
	OpenBrowser(ctx context.Context, display int, session Session) (page string, opened bool, err error)
}

type LogQuery struct {
	Package string   `json:"package,omitempty"`
	Profile int      `json:"profile,omitempty"`
	Level   string   `json:"level,omitempty"`
	Tags    []string `json:"tags,omitempty"`
	Since   int64    `json:"since,omitempty"`
	Max     int      `json:"max,omitempty"`
}

type LogEntry struct {
	Time    int64  `json:"time"`
	PID     int    `json:"pid"`
	Level   string `json:"level"`
	Tag     string `json:"tag"`
	Message string `json:"message"`
}

type LogResult struct {
	Entries   []LogEntry `json:"entries"`
	Truncated bool       `json:"truncated"`
}

type Logs interface {
	Read(ctx context.Context, q LogQuery) (LogResult, error)
}
