package binder

import (
	"errors"
	"os"
	"slices"
	"testing"
)

func files(devices, misc string) func(string) ([]byte, error) {
	return func(path string) ([]byte, error) {
		if s := map[string]string{ProcDevices: devices, ProcMisc: misc}[path]; s != "" {
			return []byte(s), nil
		}
		return nil, os.ErrNotExist
	}
}

func TestDetect(t *testing.T) {
	const three = "261 binder\n262 hwbinder\n263 vndbinder\n"
	cases := map[string]struct {
		devices, misc string
		id            string
		err           error
	}{
		"binderfs":                    {"Character devices:\n511 binder\n", "", "511", nil},
		"the driver in Rust":          {"Character devices:\n498 rust_binder\n", "", "498", nil},
		"binderfs beside misc":        {"Character devices:\n511 binder\n", three, "511", nil},
		"misc":                        {"Character devices:\n 10 misc\nBlock devices:\n  9 binder\n", three, "10:261,262,263", nil},
		"misc in another order":       {"", "125 vndbinder\n  1 psaux\n124 binder\n126 hwbinder\n", "10:124,126,125", nil},
		"one misc device":             {"", "261 binder\n", "", ErrPartial},
		"devices of others":           {"", "261 anbox-binder\n262 anbox-hwbinder\n", "", ErrMissing},
		"a block device":              {"Block devices:\n511 binder\n", "", "", ErrMissing},
		"a number that is none":       {"Character devices:\nx binder\n", "-1 binder\n", "", ErrMissing},
		"a major that cannot be":      {"Character devices:\n99999 binder\n", "", "", ErrMissing},
		"neither file can be read":    {"", "", "", ErrMissing},
		"only the module's mentioned": {"Character devices:\n 10 misc\n", "200 tun\n", "", ErrMissing},
	}
	for name, c := range cases {
		d, err := Detect(files(c.devices, c.misc))
		if !errors.Is(err, c.err) || err == nil && d.ID() != c.id {
			t.Errorf("%s: %q %v", name, d.ID(), err)
		}
	}
}

func TestRules(t *testing.T) {
	d, _ := Detect(files("Character devices:\n234 binder\n", ""))
	if d.Shared() || !slices.Equal(d.Rules(), []string{"c 234:* rwm"}) {
		t.Error(d.Rules())
	}
	d, _ = Detect(files("", "261 binder\n262 hwbinder\n263 vndbinder\n"))
	if !d.Shared() || !slices.Equal(d.Rules(), []string{"c 10:261 rwm", "c 10:262 rwm", "c 10:263 rwm"}) {
		t.Error(d.Rules())
	}
}

func FuzzDetect(f *testing.F) {
	f.Add("Character devices:\n498 rust_binder\n", "")
	f.Add("Character devices:\n511 binder\n", "261 binder\n262 hwbinder\n263 vndbinder\n")
	f.Fuzz(func(t *testing.T, devices, misc string) {
		d, err := Detect(files(devices, misc))
		if err != nil {
			return
		}
		if d.Shared() && len(d.Nodes) != len(Names) || !d.Shared() && d.Major <= 0 {
			t.Fatalf("%+v", d)
		}
	})
}
