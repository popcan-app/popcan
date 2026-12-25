package binder

import (
	"errors"
	"os"
	"slices"
	"testing"
)

func devices(content string) func(string) ([]byte, error) {
	return func(path string) ([]byte, error) {
		if path == ProcDevices && content != "" {
			return []byte(content), nil
		}
		return nil, os.ErrNotExist
	}
}

func TestDetect(t *testing.T) {
	for name, c := range map[string]struct {
		devices, id string
		err         error
	}{
		"the driver in C":          {"Character devices:\n511 binder\n", "511", nil},
		"the driver in Rust":       {"Character devices:\n498 rust_binder\n", "498", nil},
		"devices of others":        {"Character devices:\n511 anbox-binder\n", "", ErrMissing},
		"a block device":           {"Character devices:\n 10 misc\nBlock devices:\n511 binder\n", "", ErrMissing},
		"a number that is none":    {"Character devices:\nx binder\n", "", ErrMissing},
		"a major that cannot be":   {"Character devices:\n99999 binder\n", "", ErrMissing},
		"the file cannot be read":  {"", "", ErrMissing},
		"a list without a heading": {"511 binder\n", "", ErrMissing},
	} {
		d, err := Detect(devices(c.devices))
		if !errors.Is(err, c.err) || err == nil && d.ID() != c.id {
			t.Errorf("%s: %q %v", name, d.ID(), err)
		}
	}
	d, _ := Detect(devices("Character devices:\n234 binder\n"))
	if !slices.Equal(d.Rules(), []string{"c 234:* rwm"}) {
		t.Error(d.Rules())
	}
}

func FuzzDetect(f *testing.F) {
	f.Add("Character devices:\n498 rust_binder\n")
	f.Add("Character devices:\n511 binder\nBlock devices:\n  7 loop\n")
	f.Fuzz(func(t *testing.T, content string) {
		if d, err := Detect(devices(content)); err == nil && d.Major <= 0 {
			t.Fatalf("%+v", d)
		}
	})
}
