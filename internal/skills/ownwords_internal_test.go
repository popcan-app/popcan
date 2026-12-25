package skills

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/fetch"
	"github.com/popcan-app/popcan/internal/errtext"
	"github.com/popcan-app/popcan/internal/scripthost"
)

func TestToolErrorsReachARunWithTheirOwnWords(t *testing.T) {
	t.Parallel()
	raw := errors.New("dial tcp 172.18.0.3:7300: connect: connection refused")
	for _, c := range []struct {
		name string
		err  error
		want string
	}{
		{"words", fmt.Errorf("%w: nowhere.example.com has no DNS record; check the spelling of the host", agenttools.ErrNotFound), "not found: nowhere.example.com has no DNS record; check the spelling of the host"},
		{"kept app", agenttools.ErrKept, errtext.Of(agenttools.ErrKept)},
		{"joined", errors.Join(agenttools.ErrUnavailable, raw), "unavailable"},
		{"two wrapped", fmt.Errorf("%w: %w", agenttools.ErrUnavailable, raw), "unavailable"},
		{"inner address", fmt.Errorf("%w: 172.18.0.3 refused the connection", agenttools.ErrUnavailable), "unavailable"},
		{"inner address with a port", fmt.Errorf("%w: no answer from 10.1.2.3:8080.", agenttools.ErrUnavailable), "unavailable"},
		{"inner IPv6 address", fmt.Errorf("%w: [fd00::1]:80 refused", agenttools.ErrUnavailable), "unavailable"},
		{"inner address after a word", fmt.Errorf("%w: phone:10.1.2.3 refused", agenttools.ErrUnavailable), "unavailable"},
		{"loopback of IPv6", fmt.Errorf("%w: nothing at ::1.", agenttools.ErrUnavailable), "unavailable"},
		{"words before the kind", fmt.Errorf("phone at 10.0.0.1: %w", agenttools.ErrUnavailable), "unavailable"},
		{"unknown", raw, "host call failed"},
	} {
		got := toolErr(c.err)
		if !errors.Is(got, scripthost.ErrScript) || got.Error() != scripthost.ErrScript.Error()+": "+c.want {
			t.Errorf("%s: %q", c.name, got)
		}
	}
	long := toolErr(fmt.Errorf("%w: %s\nnext", agenttools.ErrDenied, strings.Repeat("x", 9000))).Error()
	if len(long) > 600 || strings.Contains(long, "\n") {
		t.Errorf("%d bytes", len(long))
	}
}

func TestAFetchOfAHostWithoutARecordSaysSo(t *testing.T) {
	t.Parallel()
	c := fetch.New(func(context.Context) fetch.Policy { return fetch.Policy{Allow: []string{"*"}, MaxBytes: 1 << 10} })
	u, _ := url.Parse("https://nothing-here.invalid/")
	_, err := c.Do(t.Context(), fetch.Request{URL: u.String()})
	if got := toolErr(err).Error(); !strings.Contains(got, "nothing-here.invalid") {
		t.Fatalf("%q", got)
	}
}
