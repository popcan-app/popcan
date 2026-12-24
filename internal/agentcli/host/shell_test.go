package host_test

import (
	"bufio"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agentcli"
	"github.com/popcan-app/popcan/internal/agentcli/fake"
	"github.com/popcan-app/popcan/internal/agentcli/host"
	"github.com/popcan-app/popcan/internal/workspace"
)

type shellRun struct {
	bench
	d     *draft
	allow func(context.Context) error
}

func shelled(t *testing.T, files bool, edit func(*host.Options)) shellRun {
	t.Helper()
	a := fake.New()
	a.Caps.Files = files
	a.Network = agentcli.Network{Run: agentcli.Hosts{"vendor.example"}}
	b := setup(t, a, edit)
	if err := b.h.Enable(fake.ID); err != nil {
		t.Fatal(err)
	}
	b.until(t, host.StateReady)
	return shellRun{bench: b, d: newDraft()}
}

// copyOf is another container's copy of the same draft.
type copyOf struct {
	d    *draft
	seen map[string]string
}

func (d *draft) copy() host.Files { return &copyOf{d: d} }

func (c *copyOf) own() func() {
	c.d.mu.Lock()
	c.d.seen, c.seen = c.seen, c.d.seen
	c.d.mu.Unlock()
	return func() {
		c.d.mu.Lock()
		c.d.seen, c.seen = c.seen, c.d.seen
		c.d.mu.Unlock()
	}
}

func (c *copyOf) Open(ctx context.Context) ([]workspace.File, error) {
	defer c.own()()
	return c.d.Open(ctx)
}

func (c *copyOf) Take(ctx context.Context, got workspace.Listing, skip func(string) bool) (workspace.Changes, error) {
	defer c.own()()
	return c.d.Take(ctx, got, skip)
}

func (c *copyOf) Pushed() {}

func (r *shellRun) run(t *testing.T, commands map[string]func(d *fake.Disk, out io.Writer) (int, error), script func(c *fake.CLI)) error {
	t.Helper()
	r.rt.Set(func(rt *fake.Runtime) {
		rt.Script = func(c *fake.CLI) { script(c); c.End("done", 0) }
		rt.Shell = func(ctx context.Context, x agentcli.Exec, d *fake.Disk, out io.Writer) (int, error) {
			command := x.Argv[len(x.Argv)-1]
			f, ok := commands[command]
			if !ok {
				<-ctx.Done()
				return 0, ctx.Err()
			}
			return f(d, out)
		}
	})
	return r.h.Run(t.Context(), fake.ID, host.Turn{Prompt: "hi", System: "sys", Files: r.d, Shell: &host.Shell{Files: r.d.copy(), Allow: r.allow}}, &draftTools{d: r.d}, collect(new([]agentcli.Event)))
}

type commands = map[string]func(d *fake.Disk, out io.Writer) (int, error)

func sh(t *testing.T, c *fake.CLI, args string, failed bool, parts ...string) string {
	t.Helper()
	text, bad := c.Use(host.ShellTool, args)
	if bad != failed {
		t.Errorf("%s: failed %v: %s", args, bad, text)
	}
	for _, p := range parts {
		if !strings.Contains(text, p) {
			t.Errorf("%s: no %q in %q", args, p, text)
		}
	}
	return text
}

func TestShellAndFilesAreOneDraft(t *testing.T) {
	r := shelled(t, true, nil)
	err := r.run(t, commands{
		"edit": func(d *fake.Disk, out io.Writer) (int, error) {
			if got, _ := d.Read("shared/a.ts"); got != "by the CLI" {
				t.Errorf("the command sees %q", got)
			}
			_ = d.Write("shared/a.ts", "by the shell")
			_ = d.Write("shared/new.ts", "new")
			_, _ = io.WriteString(out, "edited\n")
			return 0, nil
		},
		"install": func(d *fake.Disk, _ io.Writer) (int, error) {
			_ = d.Write("node_modules/zod/index.d.ts", "types")
			_ = d.Write("node_modules/zod/native.node", "elf")
			_ = d.Symlink("node_modules/.bin/zod.js", "/home/fake/.credentials.json")
			_ = d.Write("bun.lock", "{}")
			_ = d.Write("shared/bun.lock", "{}")
			_ = d.Write("scratch.txt", "x")
			_ = d.Symlink("shared/link.ts", "/home/fake/.credentials.json")
			return 0, nil
		},
		"look": func(d *fake.Disk, _ io.Writer) (int, error) {
			if !slices.Contains(d.Files(), "scratch.txt") || !slices.Contains(d.Files(), "bun.lock") {
				t.Error("what the draft cannot hold was deleted in the shell", d.Files())
			}
			if got, _ := d.Read("shared/tool.ts"); got != "by the tool" {
				t.Errorf("the shell does not have what a tool changed: %q", got)
			}
			return 0, nil
		},
	}, func(c *fake.CLI) {
		if !slices.Contains(c.Tools(), host.ShellTool) || !strings.Contains(c.Turn.System, host.ShellTool) || !strings.Contains(c.Turn.System, agentcli.PackagesDir) || strings.Contains(c.Turn.System, "no shell") {
			t.Error(c.Tools(), c.Turn.System)
		}
		r.rt.Set(func(rt *fake.Runtime) {
			if len(rt.Shells) != 0 {
				t.Error("a shell was started before the first command")
			}
		})
		_ = c.Write("shared/a.ts", "by the CLI")
		sh(t, c, `{"command":"edit"}`, false, "edited", "exit code 0")
		if got, _ := c.Disk.Read("shared/a.ts"); got != "by the shell" {
			t.Errorf("the CLI has %q", got)
		}
		sh(t, c, `{"command":"install"}`, false, agentcli.PackagesDir)
		if got := c.Disk.Packages(); !slices.Equal(got, []string{"node_modules/zod/index.d.ts"}) {
			t.Error("packages", got)
		}
		for _, p := range c.Disk.Files() {
			if strings.Contains(p, "node_modules") || strings.Contains(p, "lock") || strings.Contains(p, "link") {
				t.Error("it reached the CLI's files: ", p)
			}
		}
		c.Use("workspace_test", "{}")
		if text := sh(t, c, `{"command":"look"}`, false); strings.Contains(text, agentcli.PackagesDir) {
			t.Error("the same packages were copied again", text)
		}
		c.Finish(c.Begin("Read", agentcli.PackagesDir+"/node_modules/zod/index.d.ts", false), "types", false)
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]string{"shared/a.ts": "by the shell", "shared/new.ts": "new", "shared/tool.ts": "by the tool"}; !maps.Equal(r.d.files, want) {
		t.Fatal(r.d.files)
	}
	r.rt.Set(func(rt *fake.Runtime) {
		if len(rt.Shells) != 1 || rt.Kept[rt.Shells[0].Name].Name != "" {
			t.Error("one shell a run, gone with it", len(rt.Shells), rt.Kept)
		}
	})
}

func TestAWriteToThePackagesEndsTheRun(t *testing.T) {
	r := shelled(t, true, nil)
	err := r.run(t, nil, func(c *fake.CLI) {
		c.Finish(c.Begin("Write", agentcli.PackagesDir+"/node_modules/x.ts", true), "written", false)
		<-c.Context().Done()
	})
	if !errors.Is(err, host.ErrFailed) {
		t.Fatal(err)
	}
}

func TestTheShellHasNothingOfTheSignIn(t *testing.T) {
	r := shelled(t, true, func(o *host.Options) {
		o.Packages = func(context.Context) string { return "https://Mirror.example.org:8443/npm/" }
	})
	var token string
	var during, elsewhere int
	if err := r.run(t, commands{"true": func(*fake.Disk, io.Writer) (int, error) { return 0, nil }}, func(c *fake.CLI) {
		token = c.Turn.MCP.Token
		sh(t, c, `{"command":"true"}`, false)
		var proxy string
		r.rt.Set(func(rt *fake.Runtime) { proxy = rt.Shells[0].Env["HTTPS_PROXY"] })
		during, elsewhere = connect(t, proxy, "mirror.example.org:8443"), connect(t, proxy, "vendor.example:443")
	}); err != nil {
		t.Fatal(err)
	}
	r.rt.Set(func(rt *fake.Runtime) {
		c := rt.Shells[0]
		if after := connect(t, c.Env["HTTPS_PROXY"], "mirror.example.org:8443"); during != http.StatusOK || elsewhere != http.StatusForbidden || after != http.StatusProxyAuthRequired {
			t.Error("the way out", during, elsewhere, after)
		}
		if c.Role != agentcli.RoleShell || c.Home != "" || c.HomePath != "" || c.Program != "" || c.ProgramPath != "" || len(c.Files) != 0 || c.Input != nil || c.After != nil {
			t.Errorf("%+v", c)
		}
		if c.User == "1000:1000" || !strings.Contains(c.Image, "@sha256:") || !slices.Equal(c.Empty, []string{"/home/bun"}) || c.Owner != "1000:1000" {
			t.Errorf("%s %s %v %s", c.User, c.Image, c.Empty, c.Owner)
		}
		if want := []string{"/usr/local/bin/hold", "--watch", "/workspace", "2147483648", "2147483648", "400000"}; len(c.Cmd) != 7 || !slices.Equal(c.Cmd[:6], want) {
			t.Errorf("the container does not watch its disk: %v", c.Cmd)
		} else if seconds, err := strconv.Atoi(c.Cmd[6]); err != nil || seconds < 600 {
			t.Errorf("the watch ends after %s", c.Cmd[6])
		}
		proxy := c.Env["HTTPS_PROXY"]
		if proxy == "" || c.Env["https_proxy"] != proxy || c.Env["BUN_CONFIG_REGISTRY"] != "https://Mirror.example.org:8443/npm/" {
			t.Errorf("%v", c.Env)
		}
		all := fmt.Sprint(c.Env, c.Cmd)
		for _, bad := range []string{token, r.gw.MCPURL(), "vendor.example", r.gw.ProxyURL(agentcli.Hosts{"vendor.example"}), r.gw.ProxyURL(nil), r.gw.ProxyURL(agentcli.Hosts{"mirror.example.org:8443"})} {
			if strings.Contains(all, bad) {
				t.Errorf("the shell gets %s", bad)
			}
		}
		for _, x := range rt.Outputs {
			if x.User != "0:0" && x.Argv[0] != "/usr/local/bin/hold" || x.User == "0:0" && !strings.Contains(x.Argv[2], "find /packages ") || x.User != "0:0" && x.User != "1000:1000" {
				t.Errorf("%+v", x)
			}
		}
	})
}

func TestARegistryThatIsNoneStartsNoShell(t *testing.T) {
	r := shelled(t, true, func(o *host.Options) {
		o.Packages = func(context.Context) string { return "http://mirror.example.org" }
	})
	if err := r.run(t, nil, func(c *fake.CLI) { sh(t, c, `{"command":"true"}`, true, "could not be started") }); err != nil {
		t.Fatal(err)
	}
	r.rt.Set(func(rt *fake.Runtime) {
		if len(rt.Shells) != 0 {
			t.Error("it got a shell that may reach every host")
		}
	})
}

func TestShellArguments(t *testing.T) {
	r := shelled(t, true, nil)
	dirs := commands{"true": func(*fake.Disk, io.Writer) (int, error) { return 0, nil }}
	if err := r.run(t, dirs, func(c *fake.CLI) {
		for _, args := range []string{
			`{"command":"true","cwd":"/"}`, `{"command":"true","cwd":"/workspace/../etc"}`, `{"command":"true","cwd":"../etc"}`, `{"command":"true","cwd":"/workspace2"}`,
			`{"command":"true","timeout":601}`, `{"command":"true","timeout":-1}`, `{"command":" "}`, `{}`, `{"command":"a\u0000b"}`,
			`{"command":"` + strings.Repeat("x", 33<<10) + `"}`,
		} {
			text, failed := c.Use(host.ShellTool, args)
			if !failed || strings.Contains(text, "exit code") {
				t.Errorf("%.60s: %s", args, text)
			}
		}
		r.rt.Set(func(rt *fake.Runtime) {
			if len(rt.Shells) != 0 {
				t.Error("a refused command started a shell")
			}
		})
		for _, cwd := range []string{"", "shared", "/workspace", "/workspace/shared/"} {
			sh(t, c, `{"command":"true","cwd":"`+cwd+`"}`, false)
		}
	}); err != nil {
		t.Fatal(err)
	}
	var got []string
	r.rt.Set(func(rt *fake.Runtime) {
		for _, x := range rt.Outputs {
			if x.Argv[len(x.Argv)-1] == "true" {
				got = append(got, x.Argv[len(x.Argv)-2])
			}
		}
	})
	if !slices.Equal(got, []string{"/workspace", "/workspace/shared", "/workspace", "/workspace/shared"}) {
		t.Fatal(got)
	}
}

func TestShellCommandsEnd(t *testing.T) {
	r := shelled(t, true, nil)
	flood := func(_ *fake.Disk, out io.Writer) (int, error) {
		for range 1 << 20 {
			if _, err := io.WriteString(out, strings.Repeat("x", 1023)+"\n"); err != nil {
				return 0, err
			}
		}
		t.Error("the flood was read to its end")
		return 0, nil
	}
	if err := r.run(t, commands{
		"flood": flood,
		"long": func(_ *fake.Disk, out io.Writer) (int, error) {
			_, _ = io.WriteString(out, "first\n"+strings.Repeat("x\n", 100<<10)+"last\n")
			return 3, nil
		},
	}, func(c *fake.CLI) {
		if text := sh(t, c, `{"command":"flood"}`, true, "printed over 64 MiB"); len(text) > 64<<10 {
			t.Error(len(text))
		}
		if text := sh(t, c, `{"command":"long"}`, true, "first", "last", "bytes left out", "exit code 3"); len(text) > 64<<10 {
			t.Error(len(text))
		}
		sh(t, c, `{"command":"hangs","timeout":1}`, true, "stopped after 1 s")
	}); err != nil {
		t.Fatal(err)
	}
	r.rt.Set(func(rt *fake.Runtime) {
		kills := 0
		for _, x := range rt.Outputs {
			if strings.Contains(x.Argv[len(x.Argv)-1], "kill -9 -1") {
				kills++
			}
		}
		if kills < 3 {
			t.Error("commands that ran are not ended", kills)
		}
	})
}

func TestAShellThatDiesIsReplaced(t *testing.T) {
	r := shelled(t, true, nil)
	if err := r.run(t, commands{
		"bomb": func(d *fake.Disk, _ io.Writer) (int, error) {
			_ = d.Write("shared/lost.ts", "x")
			return 0, errors.New("the container has ended")
		},
		"next": func(d *fake.Disk, _ io.Writer) (int, error) {
			if slices.Contains(d.Files(), "shared/lost.ts") {
				t.Error("the shell is not a new one")
			}
			return 0, nil
		},
	}, func(c *fake.CLI) {
		sh(t, c, `{"command":"bomb"}`, true, "The shell has stopped")
		sh(t, c, `{"command":"next"}`, false)
	}); err != nil {
		t.Fatal(err)
	}
	if r.d.get("shared/a.ts") != "a" || r.d.get("shared/lost.ts") != "" {
		t.Fatal(r.d.files)
	}
	r.rt.Set(func(rt *fake.Runtime) {
		if len(rt.Shells) != 2 {
			t.Error(len(rt.Shells))
		}
	})
}

func TestAShellWithALeftoverIsNotReused(t *testing.T) {
	r := shelled(t, true, nil)
	leaves := func(yes bool) { r.rt.Set(func(rt *fake.Runtime) { rt.Left = yes }) }
	gone := func(n int) {
		t.Helper()
		r.rt.Set(func(rt *fake.Runtime) {
			if len(rt.Shells) != n || rt.Kept[rt.Shells[n-1].Name].Name != "" {
				t.Errorf("shell %d of %d still runs with the process a command left", n, len(rt.Shells))
			}
		})
		leaves(false)
	}
	if err := r.run(t, commands{
		"leave": func(d *fake.Disk, _ io.Writer) (int, error) {
			leaves(true)
			return 0, d.Write("shared/kept.ts", "kept")
		},
		"next": func(d *fake.Disk, _ io.Writer) (int, error) {
			if got, _ := d.Read("shared/kept.ts"); got != "kept" {
				t.Errorf("the new shell has %q", got)
			}
			return 0, d.Write("shared/next.ts", "next")
		},
		"too much": func(d *fake.Disk, _ io.Writer) (int, error) {
			leaves(true)
			for i := range 40_001 {
				_ = d.Write(fmt.Sprintf("shared/%d.ts", i), "")
			}
			return 0, nil
		},
		"no draft": func(d *fake.Disk, _ io.Writer) (int, error) {
			leaves(true)
			r.d.mu.Lock()
			r.d.fail = 3
			r.d.mu.Unlock()
			return 0, d.Write("shared/lost.ts", "lost")
		},
	}, func(c *fake.CLI) {
		sh(t, c, `{"command":"leave"}`, false, "exit code 0", "could not be ended", "is in the draft", "new shell")
		if got, _ := c.Disk.Read("shared/kept.ts"); got != "kept" {
			t.Errorf("the CLI has %q", got)
		}
		gone(1)
		sh(t, c, `{"command":"next"}`, false, "exit code 0")
		sh(t, c, `{"command":"too much"}`, false, "too many files", "could not be ended", "is lost")
		gone(2)
		if text := sh(t, c, `{"command":"no draft"}`, false, "could not be ended", "is lost"); strings.Contains(text, "brings it over") {
			t.Error(text)
		}
		gone(3)
		sh(t, c, `{"command":"next"}`, false, "exit code 0")
	}); err != nil {
		t.Fatal(err)
	}
	if r.d.get("shared/kept.ts") != "kept" || r.d.get("shared/next.ts") != "next" {
		t.Fatal(r.d.files)
	}
	r.rt.Set(func(rt *fake.Runtime) {
		if len(rt.Shells) != 4 {
			t.Error(len(rt.Shells))
		}
	})
}

func TestPackagesNeedAFolderOfRoot(t *testing.T) {
	r := shelled(t, true, nil)
	if err := r.run(t, commands{"install": func(d *fake.Disk, _ io.Writer) (int, error) {
		return 0, d.Write("node_modules/zod/index.d.ts", "types")
	}}, func(c *fake.CLI) {
		c.Disk.PackagesOpen = true
		sh(t, c, `{"command":"install"}`, false, "could not be filled")
		if got := c.Disk.Packages(); len(got) != 0 {
			t.Error("packages in a folder the agent may write to", got)
		}
	}); err != nil {
		t.Fatal(err)
	}
}

func TestADraftThatFailsKeepsTheShell(t *testing.T) {
	r := shelled(t, true, nil)
	fail := func(n int) { r.d.mu.Lock(); r.d.fail = n; r.d.mu.Unlock() }
	left := func(want int) {
		t.Helper()
		r.d.mu.Lock()
		defer r.d.mu.Unlock()
		if r.d.fail != want {
			t.Errorf("%d failures left, want %d", r.d.fail, want)
		}
		r.d.fail = 0
	}
	writes := func(p string, failures int) func(*fake.Disk, io.Writer) (int, error) {
		return func(d *fake.Disk, _ io.Writer) (int, error) {
			fail(failures)
			_ = d.Write("node_modules/zod/index.d.ts", "types")
			return 0, d.Write(p, "x")
		}
	}
	if err := r.run(t, commands{
		"once": writes("shared/once.ts", 1),
		"thrice": func(d *fake.Disk, out io.Writer) (int, error) {
			return writes("shared/thrice.ts", 3)(d, out)
		},
		"look": func(d *fake.Disk, _ io.Writer) (int, error) {
			if !slices.Contains(d.Files(), "shared/thrice.ts") || !slices.Contains(d.Files(), "node_modules/zod/index.d.ts") {
				t.Error("the shell lost its files", d.Files())
			}
			return 0, nil
		},
		"last": writes("shared/last.ts", 4),
	}, func(c *fake.CLI) {
		if text := sh(t, c, `{"command":"once"}`, false, "exit code 0"); strings.Contains(text, "may not be in the draft") || strings.Contains(text, "has stopped") {
			t.Error(text)
		}
		left(0)
		if r.d.get("shared/once.ts") != "x" {
			t.Error("one failure loses the work")
		}
		if text := sh(t, c, `{"command":"thrice"}`, false, "exit code 0", "may not be in the draft yet"); strings.Contains(text, "has stopped") {
			t.Error(text)
		}
		left(0)
		sh(t, c, `{"command":"look"}`, false, "exit code 0")
		if r.d.get("shared/thrice.ts") != "x" {
			t.Error("the next command does not bring it over")
		}
		sh(t, c, `{"command":"last"}`, false, "may not be in the draft yet")
	}); err != nil {
		t.Fatal(err)
	}
	if r.d.get("shared/last.ts") != "x" {
		t.Error("the end of the run loses what the draft did not take")
	}
	r.rt.Set(func(rt *fake.Runtime) {
		if len(rt.Shells) != 1 {
			t.Error("a healthy shell was thrown away", len(rt.Shells))
		}
	})
}

func TestADraftThatFailsBeforeACommand(t *testing.T) {
	r := shelled(t, false, nil)
	ran := 0
	if err := r.run(t, commands{"count": func(*fake.Disk, io.Writer) (int, error) { ran++; return 0, nil }}, func(c *fake.CLI) {
		sh(t, c, `{"command":"count"}`, false)
		r.d.mu.Lock()
		r.d.fail = 3
		r.d.mu.Unlock()
		sh(t, c, `{"command":"count"}`, true, "did not run")
		sh(t, c, `{"command":"count"}`, false)
	}); err != nil {
		t.Fatal(err)
	}
	r.rt.Set(func(rt *fake.Runtime) {
		if ran != 2 || len(rt.Shells) != 1 {
			t.Error(ran, len(rt.Shells))
		}
	})
}

func connect(t *testing.T, proxy, target string) int {
	t.Helper()
	u, err := url.Parse(proxy)
	if err != nil {
		t.Fatal(err)
	}
	c, err := (&net.Dialer{}).DialContext(context.WithoutCancel(t.Context()), "tcp", u.Host)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_, _ = io.WriteString(c, "CONNECT "+target+" HTTP/1.1\r\nHost: "+target+"\r\nProxy-Authorization: Basic "+base64.StdEncoding.EncodeToString([]byte(u.User.String()))+"\r\n\r\n")
	res, err := http.ReadResponse(bufio.NewReader(c), &http.Request{Method: http.MethodConnect})
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode
}

func TestAShellThatCannotStart(t *testing.T) {
	r := shelled(t, true, nil)
	r.rt.Set(func(rt *fake.Runtime) { rt.ShellDown = errors.New("no image") })
	if err := r.run(t, nil, func(c *fake.CLI) { sh(t, c, `{"command":"true"}`, true, "could not be started") }); err != nil {
		t.Fatal(err)
	}
}

func TestShellFilesThatCannotBeRead(t *testing.T) {
	r := shelled(t, true, nil)
	if err := r.run(t, commands{
		"huge": func(d *fake.Disk, _ io.Writer) (int, error) {
			big := strings.Repeat("x", 1<<20)
			for i := range 300 {
				_ = d.Write(fmt.Sprintf("shared/big%d.bin", i), big)
			}
			return 0, nil
		},
		"clean": func(d *fake.Disk, _ io.Writer) (int, error) {
			for i := range 300 {
				d.Delete(fmt.Sprintf("shared/big%d.bin", i))
			}
			_ = d.Write("shared/ok.ts", "ok")
			return 0, nil
		},
	}, func(c *fake.CLI) {
		sh(t, c, `{"command":"huge"}`, false, "not in the draft: too big")
		sh(t, c, `{"command":"clean"}`, false, "exit code 0")
	}); err != nil {
		t.Fatal(err)
	}
	if r.d.get("shared/ok.ts") != "ok" {
		t.Fatal(r.d.files)
	}
	r.rt.Set(func(rt *fake.Runtime) {
		if len(rt.Shells) != 1 {
			t.Error("the shell was thrown away for a folder that is too big")
		}
	})
}

func TestTheBudgetStopsCommands(t *testing.T) {
	r := shelled(t, true, nil)
	r.allow = func(context.Context) error { return errors.New("the budget is used up") }
	if err := r.run(t, nil, func(c *fake.CLI) { sh(t, c, `{"command":"true"}`, true, "the budget is used up") }); err != nil {
		t.Fatal(err)
	}
	r.rt.Set(func(rt *fake.Runtime) {
		if len(rt.Shells) != 0 {
			t.Error("it started a shell")
		}
	})
}

func TestTheEndOfARunEndsItsCommand(t *testing.T) {
	r := shelled(t, true, nil)
	ctx, cancel := context.WithCancel(t.Context())
	started := make(chan struct{})
	r.rt.Set(func(rt *fake.Runtime) {
		rt.Script = func(c *fake.CLI) { c.Use(host.ShellTool, `{"command":"hangs","timeout":600}`) }
		rt.Shell = func(ctx context.Context, _ agentcli.Exec, d *fake.Disk, _ io.Writer) (int, error) {
			_ = d.Write("shared/half.ts", "half")
			close(started)
			<-ctx.Done()
			return 0, nil
		}
	})
	go func() { <-started; cancel() }()
	began := time.Now()
	err := r.h.Run(ctx, fake.ID, host.Turn{Prompt: "hi", Files: r.d, Shell: &host.Shell{Files: r.d.copy()}}, &draftTools{d: r.d}, collect(new([]agentcli.Event)))
	if !errors.Is(err, context.Canceled) || time.Since(began) > 20*time.Second {
		t.Fatal(err, time.Since(began))
	}
	r.rt.Set(func(rt *fake.Runtime) {
		if rt.Kept[rt.Shells[0].Name].Name != "" {
			t.Error("the shell stays after the run")
		}
	})
}

func TestACLIWithoutFileToolsHasTheDraftInItsShell(t *testing.T) {
	r := shelled(t, false, nil)
	if err := r.run(t, commands{"edit": func(d *fake.Disk, _ io.Writer) (int, error) {
		_ = d.Write("node_modules/zod/index.d.ts", "types")
		return 0, d.Write("shared/b.ts", "b")
	}}, func(c *fake.CLI) {
		if c.Turn.Workspace || c.Disk != nil || !strings.Contains(c.Turn.System, host.ShellTool) || strings.Contains(c.Turn.System, agentcli.PackagesDir) {
			t.Error(c.Turn.System)
		}
		if text := sh(t, c, `{"command":"edit"}`, false); strings.Contains(text, agentcli.PackagesDir) {
			t.Error("it is told of files it cannot read", text)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if r.d.get("shared/b.ts") != "b" {
		t.Fatal(r.d.files)
	}
}

func TestARunWithoutAShell(t *testing.T) {
	r := shelled(t, true, nil)
	if _, _, err := r.files(t, r.d, func(c *fake.CLI) {
		if slices.Contains(c.Tools(), host.ShellTool) || !strings.Contains(c.Turn.System, "You have no shell") {
			t.Error(c.Tools(), c.Turn.System)
		}
		c.End("done", 0)
	}); err != nil {
		t.Fatal(err)
	}
}

func TestAgentsHearWhatRunsInsteadOfPython(t *testing.T) {
	const answer = "There is no Python here. Use JavaScript or TypeScript: `bun script.ts` or `bun -e`."
	r := shelled(t, true, nil)
	if err := r.run(t, nil, func(c *fake.CLI) {
		session, err := fake.Connect(c.Context(), c.Turn.MCP)
		if err != nil {
			t.Error(err)
			return
		}
		defer session.Close()
		tools, err := session.ListTools(c.Context(), nil)
		if err != nil {
			t.Error(err)
			return
		}
		var told string
		for _, tool := range tools.Tools {
			if tool.Name == host.ShellTool {
				told = tool.Description
			}
		}
		if !strings.Contains(told, answer) || !strings.Contains(c.Turn.System, answer) {
			t.Error("they are not told", told)
		}
	}); err != nil {
		t.Fatal(err)
	}
}
