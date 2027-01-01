//go:build it && linux

package podman

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/machines/apptest"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func TestITServerAppsRunPrograms(t *testing.T) {
	b := itRuntime(t)
	far := apptest.New(t, ran{b.Runtime}).Far.Apps()
	s := b.shell("one", "echo up; sleep 1000", func(p *spec.Plan) {
		p.Services[0].User = "33"
		p.Services[0].Env = append(p.Services[0].Env, spec.Var{Name: "KEY", Value: spec.Text{{Secret: "stash:one/KEY"}}})
		p.Secrets = []spec.Secret{{Name: "KEY", Ref: "stash:one/KEY"}}
	})
	s.Secrets = map[string]string{"stash:one/KEY": "value-of-the-key"}
	if _, err := far.State(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := b.start(t, s); err != nil {
		t.Fatal(err)
	}
	for where, r := range map[string]run.Runtime{"here": b.Runtime, "on another machine": far} {
		do := func(c run.Command) run.Result {
			t.Helper()
			c.Service = "web"
			began := time.Now()
			got, err := r.Do(t.Context(), "one", 1, c)
			if err != nil {
				t.Fatalf("%s: %q: %v", where, c.Args, err)
			}
			t.Logf("%s: %q took %s", where, c.Args, time.Since(began))
			return got
		}
		for name, x := range map[string]struct {
			c    run.Command
			want run.Result
		}{
			"the text and the end of it": {run.Command{Args: []string{"cat"}, Input: "one\ntwo"}, run.Result{Out: "one\ntwo"}},
			"no text":                    {run.Command{Args: []string{"cat"}}, run.Result{}},
			"a text nobody reads":        {run.Command{Args: []string{"true"}, Input: strings.Repeat("x", run.MaxCommandInput)}, run.Result{}},
			"a long text":                {run.Command{Args: []string{"wc", "-c"}, Input: strings.Repeat("x", run.MaxCommandInput)}, run.Result{Out: "65536\n"}},
			"a code":                     {run.Command{Args: []string{"sh", "-c", "echo no >&2; exit 7"}}, run.Result{Exit: 7, Out: "no\n"}},
			"the user of the service":    {run.Command{Args: []string{"id", "-u"}}, run.Result{Out: "33\n"}},
			"another user":               {run.Command{User: "root", Args: []string{"id", "-u"}}, run.Result{Out: "0\n"}},
			"no shell":                   {run.Command{Args: []string{"echo", "$KEY; id"}}, run.Result{Out: "$KEY; id\n"}},
			"the settings":               {run.Command{Args: []string{"sh", "-c", `echo "$KEY"`}}, run.Result{Out: "value-of-the-key\n"}},
			"too much":                   {run.Command{Args: []string{"head", "-c", "5000000", "/dev/zero"}}, run.Result{Out: strings.Repeat("\x00", run.MaxCommandOut), More: true}},
			"no program":                 {run.Command{Args: []string{"popcan-has-no-such-program"}}, run.Result{Exit: run.NoProgram}},
			"a folder":                   {run.Command{Args: []string{"/etc"}}, run.Result{Exit: 126}},
		} {
			got := do(x.c)
			// Podman says there itself that nobody took the rest of the text, depending on who is quicker.
			if x.want.Exit == run.NoProgram || x.want.Exit == 126 || name == "a text nobody reads" {
				got.Out = ""
			}
			if got != x.want {
				t.Errorf("%s: %s: %d %.200q %v", where, name, got.Exit, got.Out, got.More)
			}
		}
		_, err := r.Do(t.Context(), "one", 1, run.Command{Service: "web", User: "popcan-nobody", Args: []string{"id"}})
		t.Logf("%s: a user who is not there: %v", where, err)
		if err == nil {
			t.Error("a user who is not there runs something")
		}
	}
	b.patience = time.Second
	began := time.Now()
	if _, err := b.Do(t.Context(), "one", 1, run.Command{Service: "web", Args: []string{"sleep", "6"}}); !errors.Is(err, run.ErrLate) || time.Since(began) > 4*time.Second {
		t.Error(err, time.Since(began))
	}
	b.patience = time.Minute
	if got, err := b.Do(t.Context(), "one", 1, run.Command{Service: "web", Args: []string{"true"}}); err != nil || got.Exit != 0 || time.Since(began) < 5*time.Second {
		t.Error(got, err, time.Since(began))
	}
	stuck := make(chan error, 1)
	go func() {
		_, err := b.Do(t.Context(), "one", 1, run.Command{Service: "web", Args: []string{"sleep", "1000"}})
		stuck <- err
	}()
	time.Sleep(time.Second)
	if err := b.Stop(t.Context(), "one", 1); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-stuck:
		t.Log("a program whose app stopped:", err)
	case <-time.After(20 * time.Second):
		t.Error("a program outlives its app")
	}
	if _, err := b.Do(t.Context(), "one", 1, run.Command{Service: "web", Args: []string{"true"}}); !errors.Is(err, run.ErrState) {
		t.Error(err)
	}
}
