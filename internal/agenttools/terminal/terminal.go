package terminal

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/textcap"
)

type Kind string

const (
	KindEnum    Kind = "enum"
	KindPackage Kind = "package"
	KindInt     Kind = "int"
	KindKey     Kind = "key"
	KindPath    Kind = "path"
)

type Param struct {
	Name     string   `json:"name"`
	Kind     Kind     `json:"kind"`
	Options  []string `json:"options,omitempty"`
	Required bool     `json:"required"`
	Min      int      `json:"min,omitempty"`
	Max      int      `json:"max,omitempty"`
}

type Entry struct {
	ID          string  `json:"id"`
	Description string  `json:"description"`
	Params      []Param `json:"params"`
	Mutates     bool    `json:"mutates"`
}

var settingsKeys = []string{"screen_off_timeout", "screen_brightness", "font_scale", "time_12_24", "auto_time", "stay_on_while_plugged_in", "window_animation_scale", "transition_animation_scale", "animator_duration_scale"}

var permissions = []string{"android.permission.CAMERA", "android.permission.RECORD_AUDIO", "android.permission.ACCESS_FINE_LOCATION", "android.permission.ACCESS_COARSE_LOCATION", "android.permission.POST_NOTIFICATIONS", "android.permission.READ_CONTACTS", "android.permission.READ_CALENDAR"}

var props = []string{"ro.build.version.release", "ro.build.version.sdk", "ro.product.model", "ro.product.manufacturer", "persist.sys.locale", "persist.sys.timezone", "ro.product.cpu.abi"}

var Catalog = []Entry{
	{ID: "getprop", Description: "Read a system property", Params: []Param{{Name: "key", Kind: KindEnum, Options: props}}},
	{ID: "dumpsys", Description: "Dump a system service", Params: []Param{{Name: "service", Kind: KindEnum, Required: true, Options: []string{"activity", "package", "battery", "meminfo", "netstats", "diskstats", "window", "notification"}}, {Name: "package", Kind: KindPackage}}},
	{ID: "logcat", Description: "Recent log lines", Params: []Param{{Name: "lines", Kind: KindInt, Min: 1, Max: 5000}, {Name: "package", Kind: KindPackage}}},
	{ID: "pm.list", Description: "List packages", Params: []Param{{Name: "filter", Kind: KindEnum, Options: []string{"all", "third-party", "system"}}, {Name: "profile", Kind: KindInt, Min: 0, Max: agenttools.MaxProfileUser}}},
	{ID: "pm.path", Description: "Path of a package", Params: []Param{{Name: "package", Kind: KindPackage, Required: true}}},
	{ID: "pm.grant", Description: "Grant a runtime permission", Mutates: true, Params: []Param{{Name: "package", Kind: KindPackage, Required: true}, {Name: "permission", Kind: KindEnum, Required: true, Options: permissions}, {Name: "profile", Kind: KindInt, Min: 0, Max: agenttools.MaxProfileUser}}},
	{ID: "pm.revoke", Description: "Revoke a runtime permission", Mutates: true, Params: []Param{{Name: "package", Kind: KindPackage, Required: true}, {Name: "permission", Kind: KindEnum, Required: true, Options: permissions}, {Name: "profile", Kind: KindInt, Min: 0, Max: agenttools.MaxProfileUser}}},
	{ID: "pm.clear", Description: "Clear an app's data", Mutates: true, Params: []Param{{Name: "package", Kind: KindPackage, Required: true}, {Name: "profile", Kind: KindInt, Min: 0, Max: agenttools.MaxProfileUser}}},
	{ID: "resolve-activity", Description: "The launcher activity of a package", Params: []Param{{Name: "package", Kind: KindPackage, Required: true}}},
	{ID: "settings.get", Description: "Read a setting", Params: []Param{{Name: "namespace", Kind: KindEnum, Required: true, Options: []string{"system", "secure", "global"}}, {Name: "key", Kind: KindKey, Required: true}}},
	{ID: "settings.put", Description: "Change a setting from the catalog", Mutates: true, Params: []Param{{Name: "namespace", Kind: KindEnum, Required: true, Options: []string{"system", "secure", "global"}}, {Name: "key", Kind: KindEnum, Required: true, Options: settingsKeys}, {Name: "value", Kind: KindInt, Required: true, Min: 0, Max: 1 << 30}}},
	{ID: "am.force-stop", Description: "Force-stop an app", Mutates: true, Params: []Param{{Name: "package", Kind: KindPackage, Required: true}, {Name: "profile", Kind: KindInt, Min: 0, Max: agenttools.MaxProfileUser}}},
	{ID: "wm.size", Description: "Screen size"},
	{ID: "wm.density", Description: "Screen density"},
	{ID: "ls", Description: "List a phone storage folder", Params: []Param{{Name: "path", Kind: KindPath, Required: true}}},
}

func Find(id string) (Entry, bool) {
	i := slices.IndexFunc(Catalog, func(e Entry) bool { return e.ID == id })
	if i < 0 {
		return Entry{}, false
	}
	return Catalog[i], true
}

func validKey(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	return strings.Trim(s, "abcdefghijklmnopqrstuvwxyz0123456789_") == ""
}

func validPath(s string) bool {
	if !strings.HasPrefix(s, "/sdcard/") && s != "/sdcard" || len(s) > 256 || !utf8.ValidString(s) {
		return false
	}
	for seg := range strings.SplitSeq(s, "/") {
		if strings.Contains(seg, "..") || seg == "." || strings.ContainsAny(seg, "\x00\\;|&$`'\"*?<>\n\r ") {
			return false
		}
	}
	return true
}

func Build(id string, args map[string]string) (agenttools.Command, Entry, error) {
	e, ok := Find(id)
	if !ok {
		return agenttools.Command{}, Entry{}, fmt.Errorf("%w: %q is not in terminal_catalog", agenttools.ErrInvalid, textcap.Line(id, 40))
	}
	if len(args) > len(e.Params) {
		return agenttools.Command{}, Entry{}, fmt.Errorf("%w: %s takes at most %d parameters", agenttools.ErrInvalid, e.ID, len(e.Params))
	}
	for k := range args {
		if !slices.ContainsFunc(e.Params, func(p Param) bool { return p.Name == k }) {
			return agenttools.Command{}, Entry{}, fmt.Errorf("%w: %s has no parameter %q", agenttools.ErrInvalid, e.ID, textcap.Line(k, 40))
		}
	}
	cmd := agenttools.Command{ID: e.ID, Args: []string{}}
	for _, p := range e.Params {
		v, ok := args[p.Name]
		if !ok || v == "" {
			if p.Required {
				return agenttools.Command{}, Entry{}, fmt.Errorf("%w: missing %s", agenttools.ErrInvalid, p.Name)
			}
			cmd.Args = append(cmd.Args, "")
			continue
		}
		var good bool
		switch p.Kind {
		case KindEnum:
			good = slices.Contains(p.Options, v)
		case KindPackage:
			good = agenttools.ValidPackage(v)
		case KindKey:
			good = validKey(v)
		case KindPath:
			good = validPath(v)
		case KindInt:
			n, err := strconv.Atoi(v)
			good = err == nil && n >= p.Min && (p.Max == 0 || n <= p.Max) && strconv.Itoa(n) == v
		}
		if !good {
			return agenttools.Command{}, Entry{}, fmt.Errorf("%w: bad %s", agenttools.ErrInvalid, p.Name)
		}
		cmd.Args = append(cmd.Args, v)
	}
	return cmd, e, nil
}

func Supported(ctx context.Context, d agenttools.Devices) ([]Entry, error) {
	l, ok := d.(agenttools.ShellLister)
	if !ok {
		return Catalog, nil
	}
	ids, err := l.ShellCommands(ctx)
	if err != nil {
		return nil, err
	}
	out := []Entry{}
	for _, e := range Catalog {
		if slices.Contains(ids, e.ID) {
			out = append(out, e)
		}
	}
	return out, nil
}

const MaxOutput = 256 << 10

func Run(ctx context.Context, d agenttools.Devices, id string, args map[string]string, allowMutating bool) (agenttools.CommandResult, error) {
	cmd, e, err := Build(id, args)
	if err != nil {
		return agenttools.CommandResult{}, err
	}
	if e.Mutates && !allowMutating {
		return agenttools.CommandResult{}, fmt.Errorf("%w: %s changes the device and needs the devices.control scope", agenttools.ErrDenied, e.ID)
	}
	if l, ok := d.(agenttools.ShellLister); ok {
		ids, err := l.ShellCommands(ctx)
		if err != nil {
			return agenttools.CommandResult{}, err
		}
		if !slices.Contains(ids, e.ID) {
			return agenttools.CommandResult{}, fmt.Errorf("%w: %s does not run on this device; terminal_catalog lists the commands that do", agenttools.ErrUnsupported, e.ID)
		}
	}
	res, err := agenttools.DevicesOr(d).Shell(ctx, cmd)
	if err != nil {
		return agenttools.CommandResult{}, err
	}
	if len(res.Output) > MaxOutput {
		res.Output = strings.ToValidUTF8(res.Output[:MaxOutput], "")
		res.Truncated = true
	}
	return res, nil
}
