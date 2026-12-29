package skills

import (
	"errors"
	"net/url"
	"strings"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/fetch"
	"github.com/popcan-app/popcan/internal/ai"
	"github.com/popcan-app/popcan/internal/mcpclient"
)

const (
	ClassTransient = "transient"
	ClassLocal     = "local"
	ClassBreak     = "break"
)

var (
	transientErrs = []error{agenttools.ErrUnavailable, ai.ErrBusy, ai.ErrFailed, ai.ErrTimeout, mcpclient.ErrReach, mcpclient.ErrTimeout, mcpclient.ErrAnswer, mcpclient.ErrStorage, errMCPTurned}
	localErrs     = []error{errPageText, fetch.ErrBlocked, ErrNoKeyValue, ai.ErrUnset, ai.ErrExternal, ai.ErrConsent, ai.ErrBudget, ai.ErrKey, ai.ErrAuth, mcpclient.ErrOff, mcpclient.ErrGone, mcpclient.ErrAuth, mcpclient.ErrSignIn, mcpclient.ErrSignInNew, mcpclient.ErrScope, mcpclient.ErrAddress, mcpclient.ErrURL, ErrMCPAsks}
)

// ClassOf is what a host call's own Go error says about a failure: transient, local or nothing.
func ClassOf(err error) string {
	if err == nil {
		return ""
	}
	for _, k := range localErrs {
		if errors.Is(err, k) {
			return ClassLocal
		}
	}
	for _, k := range transientErrs {
		if errors.Is(err, k) {
			return ClassTransient
		}
	}
	return ""
}

// TransientStatus is an HTTP answer worth trying again later.
func TransientStatus(code int) bool {
	return code == 408 || code == 429 || code >= 500 && code <= 599
}

// caused keeps the Go error a host call failed with next to what the script is told, so that the run can be classed.
type caused struct {
	shown error
	cause error
}

func (e *caused) Error() string   { return e.shown.Error() }
func (e *caused) Unwrap() []error { return []error{e.shown, e.cause} }

func withCause(shown, cause error) error {
	if ClassOf(cause) == "" {
		return shown
	}
	return &caused{shown: shown, cause: cause}
}

func causeOf(err error) error {
	if c, ok := errors.AsType[*caused](err); ok {
		return c.cause
	}
	return err
}

func fetchHost(module, fn string, args []any) string {
	if module != "http" || fn != "fetch" || len(args) == 0 {
		return ""
	}
	s, ok := args[0].(string)
	if !ok {
		return ""
	}
	u, err := url.Parse(s)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

// asked names what a host call asked: the address of a request, the server of an MCP call, or else the module.
func asked(module string, args []any, host string) string {
	if (host != "" || module == "mcp") && len(args) > 0 {
		if s, ok := args[0].(string); ok {
			return module + " " + s
		}
	}
	return module
}

// callClass is what one host call says: transient, local, ok (it answered) or nothing.
func callClass(err error, v any) string {
	if err != nil {
		return ClassOf(causeOf(err))
	}
	if r, ok := v.(fetch.Response); ok && TransientStatus(r.Status) {
		return ClassTransient
	}
	return "ok"
}
