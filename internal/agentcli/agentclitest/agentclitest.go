// Package agentclitest is the conformance suite every external agent's adapter runs.
package agentclitest

import (
	"bytes"
	"fmt"
	"maps"
	"path"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agentcli"
)

// Output is a recorded run of the real CLI.
type Output struct {
	Name  string
	Lines []string
	// Ends is an event of the kind that must come last, and only there.
	Ends agentcli.Event
	// Hidden is the vendor's own text that must not reach any event.
	Hidden string
}

var (
	idRe     = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)
	pinnedRe = regexp.MustCompile(`@sha256:[0-9a-f]{64}$`)
	hostRe   = regexp.MustCompile(`^\.?[a-z0-9-]+(\.[a-z0-9-]+)+$`)
	sumRe    = regexp.MustCompile(`^[0-9a-f]{64}$`)
	secretRe = regexp.MustCompile(`(?i)(API_KEY|AUTH_TOKEN|ACCESS_TOKEN|OAUTH|PASSWORD|SECRET|CREDENTIAL)`)
)

const (
	prompt = "PROMPT-MARK tell me"
	system = "SYSTEM-MARK rules"
	token  = "TOKEN-MARK"
)

func turn() agentcli.Turn {
	return agentcli.Turn{Prompt: prompt, System: system, Model: "some-model", MCP: agentcli.MCP{URL: "http://192.0.2.1:7330/mcp", Token: token, CallTimeout: time.Hour}}
}

func Run(t *testing.T, a agentcli.Adapter, outputs []Output) {
	t.Helper()
	info, caps := a.Info(), a.Info().Capabilities
	t.Run("info", func(t *testing.T) {
		if !idRe.MatchString(info.ID) || info.Name == "" || info.Vendor == "" || !strings.HasPrefix(info.TermsURL, "https://") {
			t.Fatalf("%+v", info)
		}
	})
	t.Run("network", func(t *testing.T) {
		for _, h := range slices.Concat(info.Network.Install, info.Network.Run) {
			if !hostRe.MatchString(h) {
				t.Errorf("%q is no host name", h)
			}
		}
		for _, h := range a.SignIn().Hosts {
			if !info.Network.Run.Allow(h) {
				t.Errorf("the sign-in needs %s", h)
			}
		}
	})
	t.Run("recipe", func(t *testing.T) { recipe(t, a.Recipe()) })
	t.Run("sign-in", func(t *testing.T) {
		s := a.SignIn()
		if len(s.Command) == 0 || len(s.Probe) == 0 {
			t.Fatal("both commands are needed")
		}
		if len(s.Hosts) == 0 {
			t.Error("the vendor's sign-in pages are not named")
		}
		for _, w := range s.Command {
			if !regexp.MustCompile(`^[A-Za-z0-9._/=-]+$`).MatchString(w) {
				t.Fatalf("%q would need quoting in the owner's shell", w)
			}
		}
		if s.Code != nil && s.Code.MatchString("a page with no code on it") {
			t.Error("it takes any text for the code")
		}
	})
	t.Run("turn", func(t *testing.T) { command(t, a, turn()) })
	t.Run("resume", func(t *testing.T) {
		if !caps.Resume {
			t.Skip("no resume")
		}
		in := turn()
		in.Session = "session-mark"
		c := command(t, a, in)
		if !carries(c, in.Session) {
			t.Fatal("the session is not passed on")
		}
	})
	t.Run("model and system prompt", func(t *testing.T) {
		c := command(t, a, turn())
		if caps.Model && !carries(c, "some-model") {
			t.Error("the model is not passed on")
		}
		if caps.SystemPrompt && !carries(c, "SYSTEM-MARK") {
			t.Error("the system prompt is not passed on")
		}
	})
	t.Run("workspace", func(t *testing.T) { files(t, a) })
	t.Run("empty prompt", func(t *testing.T) {
		in := turn()
		in.Prompt = ""
		if _, err := a.Turn(in); err == nil {
			t.Fatal("accepted")
		}
	})
	t.Run("garbage", func(t *testing.T) {
		for _, l := range []string{"", "{", "null", "[]", "42", `"x"`, `{"type":7}`, "\x00\xff", strings.Repeat("[", 20000)} {
			if ev := a.Decoder().Line([]byte(l)); len(ev) != 0 {
				t.Errorf("%.20q gave %v", l, ev)
			}
		}
	})
	if len(outputs) == 0 {
		t.Error("no recorded output")
	}
	for _, o := range outputs {
		t.Run("output "+o.Name, func(t *testing.T) { output(t, a.Decoder(), o) })
	}
}

func recipe(t *testing.T, r agentcli.Recipe) {
	t.Helper()
	if !pinnedRe.MatchString(r.Image) {
		t.Errorf("the image %q is not pinned by digest", r.Image)
	}
	if uid, _, _ := strings.Cut(r.User, ":"); uid == "" || uid == "0" || uid == "root" {
		t.Errorf("it would run as %q", r.User)
	}
	if r.Version == "" || r.Install == "" || !path.IsAbs(r.Home) || !local(r.Program) || !local(r.Path) {
		t.Errorf("%+v", r)
	}
	for _, m := range []string{"x86_64", "aarch64"} {
		if !sumRe.MatchString(r.Programs[m]) {
			t.Errorf("no checksum for %s", m)
		}
	}
	for _, h := range r.History {
		if !local(h) {
			t.Errorf("history %q leaves the home", h)
		}
	}
	noSecrets(t, r.Env)
}

func local(p string) bool {
	return p != "" && p != "." && path.Clean(p) == p && !path.IsAbs(p) && !strings.HasPrefix(p, "..")
}

func noSecrets(t *testing.T, env map[string]string) {
	t.Helper()
	for _, k := range slices.Sorted(maps.Keys(env)) {
		if secretRe.MatchString(k) {
			t.Errorf("the environment sets %s", k)
		}
	}
}

func carries(c agentcli.Command, s string) bool {
	if slices.ContainsFunc(c.Argv, func(a string) bool { return strings.Contains(a, s) }) {
		return true
	}
	for _, b := range c.Files {
		if bytes.Contains(b, []byte(s)) {
			return true
		}
	}
	return false
}

func command(t *testing.T, a agentcli.Adapter, in agentcli.Turn) agentcli.Command {
	t.Helper()
	c, err := a.Turn(in)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Argv) == 0 {
		t.Fatal("no command")
	}
	parts := slices.Clone(c.Argv)
	for k, v := range c.Env {
		parts = append(parts, k+"="+v)
	}
	visible := strings.Join(parts, "\x00")
	for _, s := range []string{"PROMPT-MARK", "SYSTEM-MARK", "TOKEN-MARK"} {
		if strings.Contains(visible, s) {
			t.Errorf("%s is in the arguments or the environment", s)
		}
	}
	if !carries(c, "PROMPT-MARK") || !carries(c, "TOKEN-MARK") {
		t.Error("the prompt and the token belong in files")
	}
	if c.Stdin != "" && c.Files[c.Stdin] == nil {
		t.Errorf("there is no file %q for standard input", c.Stdin)
	}
	for name := range c.Files {
		if path.Base(name) != name || name == "." || name == ".." {
			t.Errorf("file name %q", name)
		}
	}
	noSecrets(t, c.Env)
	return c
}

// files checks a run with a workspace: what is in it stays data, so the CLI neither starts there nor is told to
// read its own settings there.
func files(t *testing.T, a agentcli.Adapter) {
	t.Helper()
	without := command(t, a, turn())
	if carries(without, agentcli.WorkspaceDir) {
		t.Error("a run without files knows the folder")
	}
	in := turn()
	in.Workspace = true
	with := command(t, a, in)
	if carries(with, agentcli.WorkspaceDir) != a.Info().Capabilities.Files {
		t.Error("the CLI is told about the folder only when it can be held inside it")
	}
	for _, c := range []agentcli.Command{without, with} {
		if c.Dir == agentcli.WorkspaceDir || strings.HasPrefix(c.Dir, agentcli.WorkspaceDir+"/") {
			t.Errorf("it starts in %s", c.Dir)
		}
		for _, w := range c.Argv {
			if strings.Contains(w, "cd "+agentcli.WorkspaceDir) {
				t.Errorf("%q goes there", w)
			}
		}
	}
}

func terminal(e agentcli.Event) bool {
	switch e.(type) {
	case agentcli.Done, agentcli.Failed, agentcli.Limited, agentcli.SignedOut, agentcli.SessionLost:
		return true
	}
	return false
}

func output(t *testing.T, d agentcli.Decoder, o Output) {
	t.Helper()
	var got []agentcli.Event
	for _, l := range o.Lines {
		got = append(got, d.Line([]byte(l))...)
	}
	if len(got) == 0 {
		t.Fatal("no events")
	}
	for i, e := range got {
		if last := i == len(got)-1; terminal(e) != last {
			t.Fatalf("event %d of %d is %T", i+1, len(got), e)
		}
		if o.Hidden != "" && strings.Contains(fmt.Sprintf("%+v", e), o.Hidden) {
			t.Errorf("the vendor's text is in %T", e)
		}
	}
	if end := got[len(got)-1]; reflect.TypeOf(end) != reflect.TypeOf(o.Ends) {
		t.Fatalf("it ends with %T, want %T", end, o.Ends)
	}
}
