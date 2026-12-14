package agenttools

import (
	"context"
	"fmt"
	"net/url"
	"strings"
)

type unavailable struct{ err error }

var (
	errNoDevices = fmt.Errorf("%w: no devices are wired to the agent tools", ErrUnavailable)
	errNoWeb     = fmt.Errorf("%w: no web content is wired to the agent tools", ErrUnavailable)
	errNoLogs    = fmt.Errorf("%w: no device logs are wired to the agent tools", ErrUnavailable)
	errNoSandbox = fmt.Errorf("%w: no sandbox backend is set up", ErrUnavailable)
	errNoAppData = fmt.Errorf("%w: app data is not wired to the agent tools", ErrUnavailable)
)

func DevicesOr(d Devices) Devices {
	if d == nil {
		return unavailable{errNoDevices}
	}
	return d
}

func WebContentOr(w WebContent) WebContent {
	if w == nil {
		return unavailable{errNoWeb}
	}
	return w
}

func LogsOr(l Logs) Logs {
	if l == nil {
		return unavailable{errNoLogs}
	}
	return l
}

func SandboxOr(s Sandbox) Sandbox {
	if s == nil {
		return unavailable{errNoSandbox}
	}
	return s
}

func (u unavailable) Status(context.Context) (DeviceStatus, error) { return DeviceStatus{}, u.err }
func (u unavailable) Screenshot(context.Context, int) (Image, error) {
	return Image{}, u.err
}
func (u unavailable) Tap(context.Context, int, int, int) error { return u.err }
func (u unavailable) Swipe(context.Context, int, int, int, int, int, int) error {
	return u.err
}
func (u unavailable) Key(context.Context, int, string) error  { return u.err }
func (u unavailable) Text(context.Context, int, string) error { return u.err }
func (u unavailable) UITree(context.Context, int) (UINode, error) {
	return UINode{}, u.err
}

func (u unavailable) Act(context.Context, int, Selector, Action) error { return u.err }

func (u unavailable) LaunchApp(context.Context, int, string, int) error { return u.err }

func (u unavailable) StopApp(context.Context, string, int) error { return u.err }

func (u unavailable) Apps(context.Context, int) ([]App, error) { return nil, u.err }

func (u unavailable) Profiles(context.Context) ([]Profile, error) { return nil, u.err }

func (u unavailable) EnsureProfile(context.Context, string) (Profile, error) {
	return Profile{}, u.err
}

func (u unavailable) FreezeApp(context.Context, string, int, bool) error { return u.err }

func (u unavailable) Shell(context.Context, Command) (CommandResult, error) {
	return CommandResult{}, u.err
}

func (u unavailable) Page(context.Context, int, PageOptions) (Page, error) {
	return Page{}, u.err
}

func (u unavailable) Pages(context.Context, *int) ([]WebPage, error) {
	return nil, u.err
}

func (u unavailable) Navigate(context.Context, int, string, string) (Navigation, error) {
	return Navigation{}, u.err
}

func (u unavailable) OpenBrowser(context.Context, int, ...string) (string, error) {
	return "", u.err
}

func (u unavailable) Read(context.Context, LogQuery) (LogResult, error) {
	return LogResult{}, u.err
}

func (u unavailable) Exec(context.Context, ExecRequest) (ExecResult, error) {
	return ExecResult{}, u.err
}

func ValidPackage(pkg string) bool {
	if len(pkg) == 0 || len(pkg) > 255 || !strings.Contains(pkg, ".") {
		return false
	}
	for seg := range strings.SplitSeq(pkg, ".") {
		if seg == "" {
			return false
		}
		for i, c := range seg {
			letter := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
			if !letter && (i == 0 || (c != '_' && (c < '0' || c > '9'))) {
				return false
			}
		}
	}
	return true
}

func ValidBrowserSlot(s string) bool {
	if len(s) < 1 || len(s) > 32 {
		return false
	}
	for _, c := range s {
		ok := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_'
		if !ok {
			return false
		}
	}
	return true
}

func ValidNavigateURL(raw string) bool {
	if raw == "about:blank" {
		return true
	}
	if raw == "" || len(raw) > 2048 {
		return false
	}
	for i := range len(raw) {
		if c := raw[i]; c <= ' ' || c >= 0x7f || c == '\\' {
			return false
		}
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Opaque != "" || u.User != nil || u.Hostname() == "" {
		return false
	}
	return strings.HasPrefix(raw[len(u.Scheme):], "://")
}
