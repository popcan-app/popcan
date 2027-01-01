package run_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps/run"
)

func TestACommandIsAProgramAndATextWithinLimits(t *testing.T) {
	t.Parallel()
	good := run.Command{Service: "web", User: "www-data:33", Args: []string{"php", "occ", ""}, Input: "one\n\ttwo\r\n"}
	if err := good.Check(); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(c *run.Command){
		"no service":            func(c *run.Command) { c.Service = "" },
		"an option as a user":   func(c *run.Command) { c.User = "-u" },
		"no program":            func(c *run.Command) { c.Args = []string{"", "occ"} },
		"too many words":        func(c *run.Command) { c.Args = make([]string, run.MaxCommandArgs+1); c.Args[0] = "x" },
		"long words":            func(c *run.Command) { c.Args = []string{"x", strings.Repeat("x", run.MaxCommandSize)} },
		"an end inside a word":  func(c *run.Command) { c.Args = []string{"x\x00y"} },
		"words that are binary": func(c *run.Command) { c.Args = []string{"\xff"} },
		"keys that detach":      func(c *run.Command) { c.Input = "\x10\x11" },
		"a long text":           func(c *run.Command) { c.Input = strings.Repeat("x", run.MaxCommandInput+1) },
	} {
		c := good
		change(&c)
		if !errors.Is(c.Check(), run.ErrInvalid) {
			t.Error(name)
		}
	}
}
