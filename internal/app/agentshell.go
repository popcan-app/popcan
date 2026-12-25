package app

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/asks"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/textcap"
)

var shellBase = []string{"pm.list", "resolve-activity", "am.force-stop", "pm.clear", "wm.size", "wm.density"}

func (d agentDevices) ShellCommands(ctx context.Context) ([]string, error) {
	out := slices.Clone(shellBase)
	err := d.do(ctx, func(c *deviceapi.Client) error {
		if c.Hello().Has(deviceapi.FeatureLogs) {
			out = append(out, "logcat")
		}
		if c.Hello().Has("files") && d.dataAllowed(ctx) {
			out = append(out, "ls")
		}
		return nil
	})
	return out, err
}

func (d agentDevices) Shell(ctx context.Context, cmd agenttools.Command) (agenttools.CommandResult, error) {
	arg := func(i int) string {
		if i < len(cmd.Args) {
			return cmd.Args[i]
		}
		return ""
	}
	display := d.anyDisplay(ctx)
	var apps []string
	user := 0
	if cmd.ID == "am.force-stop" || cmd.ID == "pm.clear" {
		if p := arg(1); p != "" {
			u, err := strconv.Atoi(p)
			if err != nil || !deviceapi.ValidProfileUser(u) {
				return agenttools.CommandResult{}, agenttools.ErrInvalid
			}
			user = u
		}
		target := deviceapi.FormatAppTarget(arg(0), user)
		if err := d.bundled.app(ctx, target); err != nil {
			return agenttools.CommandResult{}, err
		}
		apps = []string{target}
		if cmd.ID == "pm.clear" && d.policy != nil {
			if ok, err := d.policy.AgentsAllowed(ctx, target); err != nil || !ok {
				return agenttools.CommandResult{}, fmt.Errorf("%w: agents may not use %s on the phone (Apps settings)", agenttools.ErrDenied, target)
			}
			if d.enter != nil {
				if err := d.enter(ctx, target, asks.Open); err != nil {
					return agenttools.CommandResult{}, err
				}
				if err := d.enter(ctx, target, asks.Delete); err != nil {
					return agenttools.CommandResult{}, err
				}
			}
		}
	}
	if cmd.ID == "ls" && !d.dataAllowed(ctx) {
		return agenttools.CommandResult{}, fmt.Errorf("%w: the owner does not let agents read device data (Settings › Privacy), so ls does not run", agenttools.ErrDenied)
	}
	if err := d.lease(ctx, display, "shell."+cmd.ID, apps, nil); err != nil {
		return agenttools.CommandResult{}, err
	}
	var b strings.Builder
	err := d.do(ctx, func(c *deviceapi.Client) error {
		switch cmd.ID {
		case "pm.list":
			profile, _ := strconv.Atoi(arg(1))
			pkgs, err := packagesOf(ctx, c, profile, arg(0) == "third-party")
			if err != nil {
				return err
			}
			var names []string
			for _, p := range pkgs {
				if arg(0) != "system" || p.System {
					names = append(names, "package:"+textcap.Line(p.Package, 255))
				}
			}
			slices.Sort(names)
			b.WriteString(strings.Join(names, "\n"))
		case "resolve-activity":
			list, err := c.Apps(ctx, true)
			if err != nil {
				return err
			}
			i := slices.IndexFunc(list, func(a deviceapi.App) bool { return a.Package == arg(0) })
			if i < 0 || list[i].Activity == "" {
				return fmt.Errorf("%w: %s has no launcher activity on the phone", agenttools.ErrNotFound, arg(0))
			}
			b.WriteString(textcap.Line(list[i].Package+"/"+list[i].Activity, 600))
		case "am.force-stop":
			return c.StopAppUser(ctx, arg(0), user)
		case "pm.clear":
			if err := c.ClearAppData(ctx, arg(0), user); err != nil {
				return err
			}
			b.WriteString("Success")
		case "wm.size", "wm.density":
			ds, err := c.Displays(ctx)
			if err != nil {
				return err
			}
			i := slices.IndexFunc(ds, func(x deviceapi.Display) bool { return x.ID == display })
			if i < 0 {
				return fmt.Errorf("%w: display %d", agenttools.ErrNotFound, display)
			}
			if cmd.ID == "wm.size" {
				fmt.Fprintf(&b, "Physical size: %dx%d", ds[i].Width, ds[i].Height)
			} else {
				fmt.Fprintf(&b, "Physical density: %d", ds[i].DPI)
			}
		case "logcat":
			if !c.Hello().Has(deviceapi.FeatureLogs) {
				return unsupportedShell(cmd.ID)
			}
			n := 200
			if v, err := strconv.Atoi(arg(0)); err == nil && v > 0 {
				n = min(v, maxAgentLogs)
			}
			res, err := c.LogsRead(ctx, deviceapi.LogQuery{Package: arg(1), Max: n})
			if err != nil {
				return err
			}
			for _, e := range res.Entries {
				fmt.Fprintf(&b, "%s %s/%s(%d): %s\n", time.UnixMilli(e.Time).UTC().Format("01-02 15:04:05.000"), textcap.Line(e.Level, 1),
					strings.Join(strings.Fields(textcap.Line(e.Tag, 64)), "_"), e.PID, textcap.Line(e.Message, 1000))
			}
		case "ls":
			if !c.Hello().Has("files") {
				return unsupportedShell(cmd.ID)
			}
			dir := strings.TrimPrefix(arg(0), "/sdcard")
			if dir == "" {
				dir = "/"
			}
			l, err := c.Files(ctx, dir, 0, deviceapi.MaxFileEntries)
			if err != nil {
				return err
			}
			for _, e := range l.Entries {
				name := textcap.Line(e.Name, deviceapi.MaxNameLen)
				if e.Type == deviceapi.FileTypeDir {
					name += "/"
				}
				b.WriteString(name + "\n")
			}
		default:
			return unsupportedShell(cmd.ID)
		}
		return nil
	})
	if err != nil {
		return agenttools.CommandResult{}, err
	}
	return agenttools.CommandResult{Output: d.mask.Text(b.String())}, nil
}

func (d agentDevices) dataAllowed(ctx context.Context) bool {
	return d.agentData == nil || d.agentData(ctx)
}

func unsupportedShell(id string) error {
	return fmt.Errorf("%w: %s is not available on the phone; terminal_catalog lists the commands that are", agenttools.ErrUnsupported, id)
}

func packagesOf(ctx context.Context, c *deviceapi.Client, user int, thirdParty bool) ([]deviceapi.Package, error) {
	if user == 0 {
		return c.Packages(ctx, thirdParty)
	}
	if !c.Hello().Has(deviceapi.FeaturePackageUsers) {
		return nil, unsupportedShell("pm.list")
	}
	all, err := c.AllPackages(ctx, thirdParty)
	return slices.DeleteFunc(all, func(p deviceapi.Package) bool { return !p.In(user) }), err
}
