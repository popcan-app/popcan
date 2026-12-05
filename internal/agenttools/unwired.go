package agenttools

import (
	"context"
	"net/url"
	"strings"
)

type unavailable struct{}

func DevicesOr(d Devices) Devices {
	if d == nil {
		return unavailable{}
	}
	return d
}

func WebContentOr(w WebContent) WebContent {
	if w == nil {
		return unavailable{}
	}
	return w
}

func LogsOr(l Logs) Logs {
	if l == nil {
		return unavailable{}
	}
	return l
}

func SandboxOr(s Sandbox) Sandbox {
	if s == nil {
		return unavailable{}
	}
	return s
}

func (unavailable) List(context.Context) ([]Device, error) { return nil, ErrUnavailable }
func (unavailable) Screenshot(context.Context, string, int) (Image, error) {
	return Image{}, ErrUnavailable
}
func (unavailable) Tap(context.Context, string, int, int, int) error { return ErrUnavailable }
func (unavailable) Swipe(context.Context, string, int, int, int, int, int, int) error {
	return ErrUnavailable
}
func (unavailable) Key(context.Context, string, int, string) error  { return ErrUnavailable }
func (unavailable) Text(context.Context, string, int, string) error { return ErrUnavailable }
func (unavailable) UITree(context.Context, string, int) (UINode, error) {
	return UINode{}, ErrUnavailable
}

func (unavailable) Act(context.Context, string, int, Selector, Action) error { return ErrUnavailable }

func (unavailable) LaunchApp(context.Context, string, int, string) error { return ErrUnavailable }

func (unavailable) StopApp(context.Context, string, string) error { return ErrUnavailable }

func (unavailable) Apps(context.Context, string) ([]App, error) { return nil, ErrUnavailable }

func (unavailable) Shell(context.Context, string, Command) (CommandResult, error) {
	return CommandResult{}, ErrUnavailable
}

func (unavailable) Page(context.Context, string, int, PageOptions) (Page, error) {
	return Page{}, ErrUnavailable
}

func (unavailable) Pages(context.Context, string, *int) ([]WebPage, error) {
	return nil, ErrUnavailable
}

func (unavailable) Navigate(context.Context, string, int, string, string) (Navigation, error) {
	return Navigation{}, ErrUnavailable
}

func (unavailable) Read(context.Context, string, LogQuery) (LogResult, error) {
	return LogResult{}, ErrUnavailable
}

func (unavailable) Exec(context.Context, ExecRequest) (ExecResult, error) {
	return ExecResult{}, ErrUnavailable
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

func ValidDeviceID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for _, c := range id {
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '-' && c != '_' {
			return false
		}
	}
	return true
}
