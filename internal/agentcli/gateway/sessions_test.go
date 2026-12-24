package gateway

import (
	"context"
	"encoding/json"
	"runtime"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/popcan-app/popcan/internal/agentcli"
	"github.com/popcan-app/popcan/internal/agentcli/fake"
	"github.com/popcan-app/popcan/internal/toolbox"
)

// sessionsLeft counts connections of MCP sessions by the goroutine each keeps.
func sessionsLeft() int {
	buf := make([]byte, 16<<20)
	n := 0
	for g := range strings.SplitSeq(string(buf[:runtime.Stack(buf, true)]), "\n\n") {
		if strings.Contains(g, "(*streamableServerConn).Read") {
			n++
		}
	}
	return n
}

func noSessionsLeft(t *testing.T) {
	t.Helper()
	left := sessionsLeft()
	for end := time.Now().Add(5 * time.Second); left > 0 && time.Now().Before(end); left = sessionsLeft() {
		time.Sleep(10 * time.Millisecond)
	}
	if left > 0 {
		t.Errorf("%d sessions left", left)
	}
}

type slowTools struct {
	tools
	in, out chan struct{}
}

func (x *slowTools) Call(context.Context, string, json.RawMessage) (toolbox.Result, bool) {
	close(x.in)
	<-x.out
	return toolbox.Result{}, false
}

func TestTheEndOfARunDoesNotWaitForItsCalls(t *testing.T) {
	s := start(t, Options{})
	x := &slowTools{in: make(chan struct{}), out: make(chan struct{})}
	token, end := s.Open(x, nil)
	c, err := fake.Connect(t.Context(), agentcli.MCP{URL: s.MCPURL(), Token: token})
	if err != nil {
		t.Fatal(err)
	}
	go func() { _, _ = c.CallTool(t.Context(), &sdk.CallToolParams{Name: "one"}) }()
	<-x.in
	ended := make(chan struct{})
	go func() { end(); close(ended) }()
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Error("the end of the run waits for a call")
	}
	close(x.out)
	noSessionsLeft(t)
}

func TestTheEndOfARunClosesItsSessions(t *testing.T) {
	s := start(t, Options{})
	const runs = 20
	for range runs {
		token, end := s.Open(&tools{}, nil)
		c, err := fake.Connect(t.Context(), agentcli.MCP{URL: s.MCPURL(), Token: token})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.CallTool(t.Context(), &sdk.CallToolParams{Name: "one"}); err != nil {
			t.Fatal(err)
		}
		end()
	}
	noSessionsLeft(t)
}
