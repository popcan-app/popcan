package terminal_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/agenttools/terminal"
)

func TestBuild(t *testing.T) {
	cases := []struct {
		name string
		id   string
		args map[string]string
		want string
		ok   bool
	}{
		{"getprop", "getprop", map[string]string{"key": "ro.product.model"}, "ro.product.model", true},
		{"getprop any", "getprop", nil, "", true},
		{"getprop off catalog", "getprop", map[string]string{"key": "ro.secret"}, "", false},
		{"dumpsys", "dumpsys", map[string]string{"service": "battery"}, "battery,", true},
		{"logcat range", "logcat", map[string]string{"lines": "6000"}, "", false},
		{"logcat leading zero", "logcat", map[string]string{"lines": "010"}, "", false},
		{"logcat", "logcat", map[string]string{"lines": "10"}, "10,", true},
		{"shell", "sh", map[string]string{"c": "id"}, "", false},
		{"metachar package", "pm.path", map[string]string{"package": "com.a;reboot"}, "", false},
		{"missing", "pm.path", nil, "", false},
		{"extra", "wm.size", map[string]string{"x": "1"}, "", false},
		{"su", "su", nil, "", false},
		{"path ok", "ls", map[string]string{"path": "/sdcard/Download"}, "/sdcard/Download", true},
		{"path escape", "ls", map[string]string{"path": "/sdcard/../data"}, "", false},
		{"path root", "ls", map[string]string{"path": "/data/data"}, "", false},
		{"path glob", "ls", map[string]string{"path": "/sdcard/*"}, "", false},
		{"settings key", "settings.put", map[string]string{"namespace": "system", "key": "adb_enabled", "value": "1"}, "", false},
		{"settings ok", "settings.put", map[string]string{"namespace": "system", "key": "font_scale", "value": "1"}, "system,font_scale,1", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cmd, _, err := terminal.Build(c.id, c.args)
			if c.ok != (err == nil) {
				t.Fatalf("err %v", err)
			}
			if c.ok && strings.Join(cmd.Args, ",") != c.want {
				t.Fatalf("args %v", cmd.Args)
			}
		})
	}
}

func TestRun(t *testing.T) {
	d := fake.New()
	res, err := terminal.Run(t.Context(), d, "pixel-1", "getprop", nil, false)
	if err != nil || res.Output != "16\n" {
		t.Fatal(err, res)
	}
	if _, err := terminal.Run(t.Context(), d, "pixel-1", "pm.clear", map[string]string{"package": "com.greenleaf.example"}, false); !errors.Is(err, agenttools.ErrDenied) {
		t.Fatal(err)
	}
	if _, err := terminal.Run(t.Context(), d, "pixel-1", "wm.size", nil, false); !errors.Is(err, agenttools.ErrUnsupported) {
		t.Fatal(err)
	}
	if _, err := terminal.Run(t.Context(), nil, "pixel-1", "wm.size", nil, false); !errors.Is(err, agenttools.ErrUnavailable) {
		t.Fatal(err)
	}
	if _, err := terminal.Run(t.Context(), d, "../x", "wm.size", nil, false); !errors.Is(err, agenttools.ErrInvalid) {
		t.Fatal(err)
	}
}

func FuzzBuild(f *testing.F) {
	f.Add("ls", "path", "/sdcard/a")
	f.Add("pm.path", "package", "com.example.a")
	f.Fuzz(func(t *testing.T, id, k, v string) {
		cmd, _, err := terminal.Build(id, map[string]string{k: v})
		if err != nil {
			return
		}
		for _, a := range cmd.Args {
			if strings.ContainsAny(a, ";|&$`\n\x00") || strings.Contains(a, "..") {
				t.Fatalf("unsafe arg %q", a)
			}
		}
	})
}

type listing struct {
	*fake.Devices
	ids []string
}

func (l listing) ShellCommands(context.Context, string) ([]string, error) { return l.ids, nil }

func TestCatalogListsOnlyWhatRuns(t *testing.T) {
	d := listing{Devices: fake.New(), ids: []string{"getprop", "wm.size"}}
	l, err := terminal.Supported(t.Context(), d, "pixel-1")
	if err != nil || len(l) != 2 || l[0].ID != "getprop" || l[1].ID != "wm.size" {
		t.Fatal(err, l)
	}
	if all, _ := terminal.Supported(t.Context(), fake.New(), ""); len(all) != len(terminal.Catalog) {
		t.Fatal("a device without a list lost commands")
	}
	_, err = terminal.Run(t.Context(), d, "pixel-1", "dumpsys", map[string]string{"service": "activity"}, false)
	if !errors.Is(err, agenttools.ErrUnsupported) || !strings.Contains(err.Error(), "dumpsys does not run on this device; terminal_catalog") {
		t.Fatal(err)
	}
	if _, err := terminal.Run(t.Context(), d, "pixel-1", "getprop", nil, false); err != nil {
		t.Fatal(err)
	}
	if _, err := terminal.Supported(t.Context(), d, "../x"); !errors.Is(err, agenttools.ErrInvalid) {
		t.Fatal(err)
	}
}

func TestErrorsNameTheProblem(t *testing.T) {
	for _, c := range []struct {
		id   string
		args map[string]string
		want string
	}{
		{"sh", nil, `"sh" is not in terminal_catalog`},
		{"wm.size", map[string]string{"x": "1"}, "wm.size takes at most 0 parameters"},
		{"pm.path", map[string]string{"pkg": "a.b"}, `pm.path has no parameter "pkg"`},
		{"pm.path", nil, "missing package"},
	} {
		if _, _, err := terminal.Build(c.id, c.args); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.id, err)
		}
	}
	_, err := terminal.Run(t.Context(), fake.New(), "pixel-1", "pm.clear", map[string]string{"package": "com.example.a"}, false)
	if !strings.Contains(err.Error(), "pm.clear changes the device and needs the devices.control scope") {
		t.Fatal(err)
	}
}
