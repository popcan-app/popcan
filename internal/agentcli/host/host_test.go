package host_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agentcli"
	"github.com/popcan-app/popcan/internal/agentcli/fake"
	"github.com/popcan-app/popcan/internal/agentcli/gateway"
	"github.com/popcan-app/popcan/internal/agentcli/host"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/workspace"
)

type tools struct{}

func (tools) Tools() []toolbox.Tool {
	return []toolbox.Tool{{Name: "one", Schema: json.RawMessage(`{"type":"object"}`)}}
}

func (tools) Call(context.Context, string, json.RawMessage) (toolbox.Result, bool) {
	return toolbox.Result{Text: "ok"}, false
}

type bench struct {
	h  *host.Host
	rt *fake.Runtime
	gw *gateway.Server
}

func setup(t *testing.T, a fake.Adapter, edit func(*host.Options)) bench {
	t.Helper()
	b := bench{rt: &fake.Runtime{SignedIn: true}, gw: gateway.New(gateway.Options{Port: -1})}
	o := host.Options{Registry: agentcli.Registry{a}, Runtime: b.rt, Gateway: b.gw}
	if edit != nil {
		edit(&o)
	}
	b.h = host.New(o)
	t.Cleanup(func() { _ = b.h.Close() })
	return b
}

func (b bench) until(t *testing.T, want host.State) host.Status {
	t.Helper()
	var st host.Status
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if st = b.h.Status(t.Context(), fake.ID); st.State == want {
			return st
		}
	}
	t.Fatalf("state %q, want %q", st.State, want)
	return st
}

func ready(t *testing.T) bench {
	t.Helper()
	b := setup(t, fake.New(), nil)
	if err := b.h.Enable(fake.ID); err != nil {
		t.Fatal(err)
	}
	b.until(t, host.StateReady)
	return b
}

func collect(out *[]agentcli.Event) func(agentcli.Event) error {
	return func(e agentcli.Event) error { *out = append(*out, e); return nil }
}

func TestLifecycle(t *testing.T) {
	b := setup(t, fake.New(), nil)
	b.rt.SignedIn = false
	if st := b.h.Status(t.Context(), fake.ID); st.State != host.StateOff {
		t.Fatal(st)
	}
	if err := b.h.Ready(t.Context(), fake.ID); !errors.Is(err, host.ErrNotReady) {
		t.Fatal(err)
	}
	if err := b.h.Enable(fake.ID); err != nil {
		t.Fatal(err)
	}
	b.until(t, host.StateSignIn)
	if err := b.h.Ready(t.Context(), fake.ID); !errors.Is(err, host.ErrSignedOut) {
		t.Fatal(err)
	}
	b.rt.Set(func(r *fake.Runtime) { r.SignedIn = true })
	b.until(t, host.StateReady)

	b.rt.Set(func(r *fake.Runtime) {
		in, home := r.Runs[0], r.Kept[host.HomeName(fake.ID)]
		if in.Role != agentcli.RoleInstall || !in.ProgramWritable || in.Home != "" || !strings.Contains(in.Cmd[2], "sha256sum -c") {
			t.Errorf("install %+v", in)
		}
		if home.ProgramWritable || home.Home == "" || home.Env["HTTPS_PROXY"] == "" || home.Stamp == "" {
			t.Errorf("home %+v", home)
		}
		if !strings.Contains(in.Cmd[2], host.Shim) || !strings.HasPrefix(home.Env["PATH"], agentcli.ProgramDir+"/"+host.ShimDir+":"+agentcli.ProgramDir+"/"+host.BunDir+"/bin:") {
			t.Errorf("no shims to bun first, then Bun: %s", home.Env["PATH"])
		}
		if !strings.Contains(in.Cmd[2], host.BunConfig()) || !slices.ContainsFunc(r.Execs, func(argv []string) bool {
			return slices.Equal(argv, []string{"cp", "--", "/opt/agent/" + host.BunDir + "/" + host.Bunfig, "/home/fake/" + host.Bunfig})
		}) {
			t.Errorf("Bun's settings are not in the home: %v", r.Execs)
		}
		if len(r.Swept) != 1 || !slices.Equal(r.Swept[0], []agentcli.Role{agentcli.RoleRun, agentcli.RoleInstall, agentcli.RoleSignIn}) {
			t.Errorf("sweeps %v", r.Swept)
		}
	})
	if err := b.h.Enable(fake.ID); err != nil {
		t.Fatal(err)
	}
	b.until(t, host.StateReady)
	b.rt.Set(func(r *fake.Runtime) {
		if len(r.Runs) != 1 {
			t.Error("the same recipe was installed again")
		}
	})

	if err := b.h.Forget(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := b.h.Disable(t.Context(), fake.ID, false); err != nil {
		t.Fatal(err)
	}
	b.rt.Set(func(r *fake.Runtime) {
		if len(r.Kept) != 0 || len(r.Volumes) != 1 {
			t.Errorf("only the sign-in stays: %v %v", r.Kept, r.Volumes)
		}
		if last := r.Execs[len(r.Execs)-1]; !slices.Equal(last, []string{"rm", "-rf", "--", "/home/fake/history"}) {
			t.Errorf("forget ran %v", last)
		}
	})
	if err := b.h.Disable(t.Context(), fake.ID, true); err != nil {
		t.Fatal(err)
	}
	b.rt.Set(func(r *fake.Runtime) {
		if len(r.Volumes) != 0 {
			t.Error("the sign-in stays", r.Volumes)
		}
	})
}

func TestInstallFailure(t *testing.T) {
	b := setup(t, fake.New(), nil)
	b.rt.InstallExit = 1
	_ = b.h.Enable(fake.ID)
	b.until(t, host.StateError)
	if err := b.h.Ready(t.Context(), fake.ID); !errors.Is(err, host.ErrFailed) {
		t.Fatal(err)
	}
	b.rt.Set(func(r *fake.Runtime) {
		if len(r.Kept) != 0 || len(r.Volumes) != 0 {
			t.Error("an agent that failed its checksum is kept", r.Kept, r.Volumes)
		}
		r.InstallExit = 0
	})
	_ = b.h.Enable(fake.ID)
	b.until(t, host.StateReady)

	none := setup(t, fake.New(), func(o *host.Options) { o.Runtime = nil })
	_ = none.h.Enable(fake.ID)
	none.until(t, host.StateError)
	if err := none.h.Enable("other"); !errors.Is(err, host.ErrUnknown) {
		t.Fatal(err)
	}
}

func TestRun(t *testing.T) {
	b := ready(t)
	var token string
	b.rt.Set(func(r *fake.Runtime) {
		r.Script = func(c *fake.CLI) {
			token = c.Turn.MCP.Token
			c.Session("s1")
			if text, failed := c.Use("one", "{}"); text != "ok" || failed {
				t.Errorf("%q %v", text, failed)
			}
			c.Raw("not json\n\n")
			c.Raw(strings.Repeat("x", host.MaxLine+10) + "\n")
			c.Say("hello")
			c.End("done", 0)
			c.Say("after the end")
		}
	})
	var got []agentcli.Event
	err := b.h.Run(t.Context(), fake.ID, host.Turn{Prompt: "hi", System: "sys", Model: "m", Session: "s0"}, tools{}, collect(&got))
	if err != nil || len(got) != 4 {
		t.Fatal(got, err)
	}
	if _, err := fake.Connect(t.Context(), agentcli.MCP{URL: b.gw.MCPURL(), Token: token}); err == nil {
		t.Fatal("the run's token works after the run")
	}
	b.rt.Set(func(r *fake.Runtime) {
		c := r.Runs[len(r.Runs)-1]
		if c.Role != agentcli.RoleRun || c.ProgramWritable || !slices.Equal(c.Cmd[4:], []string{"fake", "run"}) || c.Cmd[3] != "/run/popcan/turn.json" {
			t.Errorf("%+v", c)
		}
		for k, v := range c.Env {
			if strings.Contains(v, token) {
				t.Errorf("the token is in %s", k)
			}
		}
	})
}

func TestRunWithoutCapabilities(t *testing.T) {
	a := fake.New()
	a.Caps = agentcli.Capabilities{}
	b := setup(t, a, nil)
	_ = b.h.Enable(fake.ID)
	b.until(t, host.StateReady)
	var in agentcli.Turn
	b.rt.Set(func(r *fake.Runtime) { r.Script = func(c *fake.CLI) { in = c.Turn; c.End("done", 0) } })
	if err := b.h.Run(t.Context(), fake.ID, host.Turn{Prompt: "hi", System: "sys", Model: "m", Session: "s0"}, tools{}, collect(new([]agentcli.Event))); err != nil {
		t.Fatal(err)
	}
	if in.Prompt != "sys\n\nhi" || in.System != "" || in.Model != "" || in.Session != "" {
		t.Fatalf("%+v", in)
	}
}

func TestRunWithoutItsOwnFileTools(t *testing.T) {
	a := fake.New()
	a.Caps.Files = false
	b := setup(t, a, nil)
	_ = b.h.Enable(fake.ID)
	b.until(t, host.StateReady)
	b.rt.Set(func(r *fake.Runtime) {
		r.Script = func(c *fake.CLI) {
			if c.Disk != nil || c.Turn.Workspace || strings.Contains(c.Turn.System, agentcli.WorkspaceDir) {
				t.Error("it got the files")
			}
			c.End("done", 0)
		}
	})
	if err := b.h.Run(t.Context(), fake.ID, host.Turn{Prompt: "hi", System: "sys", Files: noFiles{t}}, tools{}, collect(new([]agentcli.Event))); err != nil {
		t.Fatal(err)
	}
}

type noFiles struct{ t *testing.T }

func (n noFiles) Open(context.Context) ([]workspace.File, error) {
	n.t.Error("the draft was opened")
	return nil, nil
}

func (noFiles) Take(context.Context, workspace.Listing, func(string) bool) (workspace.Changes, error) {
	return workspace.Changes{}, nil
}

func (noFiles) Pushed() {}

func TestEveryRoleHasItsOwnWayOut(t *testing.T) {
	a := fake.New()
	a.Network = agentcli.Network{Install: agentcli.Hosts{"registry.example"}, Run: agentcli.Hosts{"api.example", "example.com"}}
	b := setup(t, a, func(o *host.Options) {
		o.Packages = func(context.Context) string { return "https://mirror.example.org/npm/" }
	})
	_ = b.h.Enable(fake.ID)
	b.until(t, host.StateReady)
	b.rt.Set(func(r *fake.Runtime) { r.Script = func(c *fake.CLI) { c.End("done", 0) } })
	if err := b.h.Run(t.Context(), fake.ID, host.Turn{Prompt: "hi"}, tools{}, collect(new([]agentcli.Event))); err != nil {
		t.Fatal(err)
	}
	if err := b.h.Run(t.Context(), fake.ID, host.Turn{Prompt: "hi", Files: newDraft()}, tools{}, collect(new([]agentcli.Event))); err != nil {
		t.Fatal(err)
	}
	b.rt.Set(func(r *fake.Runtime) {
		edits := 0
		for _, c := range append(slices.Clone(r.Runs), r.Kept[host.HomeName(fake.ID)]) {
			want, registry := b.gw.ProxyURL(a.Network.Run), ""
			switch {
			case c.Role == agentcli.RoleInstall:
				want = b.gw.ProxyURL(agentcli.Hosts{"registry.example", "registry.npmjs.org"})
			case c.Workspace != nil:
				edits++
				want, registry = b.gw.ProxyURL(agentcli.Hosts{"api.example", "example.com", "mirror.example.org"}), "https://mirror.example.org/npm/"
			}
			if c.Env["HTTPS_PROXY"] != want || c.Env["https_proxy"] != want || c.Env["BUN_CONFIG_REGISTRY"] != registry {
				t.Errorf("%s goes another way: %v", c.Role, c.Env)
			}
		}
		if edits != 1 {
			t.Errorf("%d runs with files", edits)
		}
	})
}

func TestRunEnds(t *testing.T) {
	reset := time.Now().Add(time.Hour).Truncate(time.Second)
	cases := []struct {
		name  string
		how   string
		reset int64
		want  error
		state host.State
	}{
		{"failed", "failed", 0, host.ErrFailed, host.StateReady},
		{"lost", "session-lost", 0, host.ErrSession, host.StateReady},
		{"limit", "limited", reset.Unix(), host.ErrLimited, host.StateReady},
		{"limit far away", "limited", reset.AddDate(1, 0, 0).Unix(), host.ErrLimited, host.StateReady},
		{"silent exit", "", 0, host.ErrFailed, host.StateReady},
	}
	b := ready(t)
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			b.rt.Set(func(r *fake.Runtime) { r.Script = func(cli *fake.CLI) { cli.End(c.how, c.reset) } })
			err := b.h.Run(t.Context(), fake.ID, host.Turn{Prompt: "hi"}, tools{}, collect(new([]agentcli.Event)))
			if !errors.Is(err, c.want) {
				t.Fatal(err)
			}
			var l *host.LimitedError
			if errors.As(err, &l) && l.Reset.Equal(reset) != (c.reset == reset.Unix()) {
				t.Fatal(l.Reset)
			}
			b.until(t, c.state)
		})
	}
	if st := b.h.Status(t.Context(), fake.ID); st.LimitUntil != reset.Unix() {
		t.Fatal(st)
	}
	b.rt.Set(func(r *fake.Runtime) {
		r.SignedIn = false
		r.Script = func(cli *fake.CLI) { cli.End("signed-out", 0) }
	})
	if err := b.h.Run(t.Context(), fake.ID, host.Turn{Prompt: "hi"}, tools{}, collect(new([]agentcli.Event))); !errors.Is(err, host.ErrSignedOut) {
		t.Fatal(err)
	}
	b.until(t, host.StateSignIn)
}

func TestStopping(t *testing.T) {
	block := func(c *fake.CLI) { c.Say("working"); <-c.Context().Done() }
	t.Run("cancel", func(t *testing.T) {
		b := ready(t)
		b.rt.Set(func(r *fake.Runtime) { r.Script = block })
		ctx, cancel := context.WithCancel(t.Context())
		err := b.h.Run(ctx, fake.ID, host.Turn{Prompt: "hi"}, tools{}, func(agentcli.Event) error { cancel(); return nil })
		if !errors.Is(err, context.Canceled) || b.rt.Running() != 0 {
			t.Fatal(err)
		}
	})
	t.Run("the caller has enough", func(t *testing.T) {
		b := ready(t)
		b.rt.Set(func(r *fake.Runtime) { r.Script = block })
		if err := b.h.Run(t.Context(), fake.ID, host.Turn{Prompt: "hi"}, tools{}, func(agentcli.Event) error { return io.ErrShortWrite }); !errors.Is(err, io.ErrShortWrite) {
			t.Fatal(err)
		}
	})
	t.Run("silence", func(t *testing.T) {
		b := setup(t, fake.New(), func(o *host.Options) { o.Silence = 50 * time.Millisecond })
		_ = b.h.Enable(fake.ID)
		b.until(t, host.StateReady)
		b.rt.Set(func(r *fake.Runtime) { r.Script = block })
		if err := b.h.Run(t.Context(), fake.ID, host.Turn{Prompt: "hi"}, tools{}, collect(new([]agentcli.Event))); !errors.Is(err, host.ErrTooLong) {
			t.Fatal(err)
		}
	})
}

func TestLogsStayClean(t *testing.T) {
	var buf safeBuffer
	log := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	b := setup(t, fake.New(), func(o *host.Options) { o.Log = log })
	_ = b.h.Enable(fake.ID)
	b.until(t, host.StateReady)
	var token string
	b.rt.Set(func(r *fake.Runtime) {
		r.Script = func(c *fake.CLI) {
			token = c.Turn.MCP.Token
			c.Raw(`{"type":"failed","text":"VENDOR-WORDS"}` + "\n")
		}
	})
	_ = b.h.Run(t.Context(), fake.ID, host.Turn{Prompt: "PROMPT-MARK"}, tools{}, collect(new([]agentcli.Event)))
	b.rt.Set(func(r *fake.Runtime) { r.Down = errors.New("engine down") })
	_ = b.h.Run(t.Context(), fake.ID, host.Turn{Prompt: "PROMPT-MARK"}, tools{}, collect(new([]agentcli.Event)))
	proxy, _, _ := strings.Cut(strings.TrimPrefix(b.gw.ProxyURL(nil), "http://agent:"), "@")
	for _, s := range []string{token, proxy, "VENDOR-WORDS", "PROMPT-MARK"} {
		if s == "" || strings.Contains(buf.String(), s) {
			t.Errorf("%q in the log: %s", s, buf.String())
		}
	}
}

type safeBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (s *safeBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *safeBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}
