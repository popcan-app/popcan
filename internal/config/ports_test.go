package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadAppPorts(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if got := ReadAppPorts(filepath.Join(dir, "none")); !got.Open {
		t.Error("shut without a container")
	}
	for text, want := range map[string]AppPorts{
		"open\n": {Open: true}, "closed\n": {}, "taken 8103\n": {Taken: 8103}, "taken 22\n": {}, "taken\n": {}, "": {}, "open 1": {}, "x": {},
	} {
		file := filepath.Join(dir, "ports")
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := ReadAppPorts(file); got != want {
			t.Errorf("%q: %+v", text, got)
		}
	}
}
