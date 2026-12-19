package memlimit

import (
	"os"
	"testing"
)

func files(m map[string]string) func(string) ([]byte, error) {
	return func(p string) ([]byte, error) {
		if v, ok := m[p]; ok {
			return []byte(v), nil
		}
		return nil, os.ErrNotExist
	}
}

func TestCgroup(t *testing.T) {
	cases := []struct {
		name string
		m    map[string]string
		want int64
	}{
		{"v2 limit", map[string]string{"v2": "268435456\n"}, 256 << 20},
		{"v2 max", map[string]string{"v2": "max\n"}, 0},
		{"v1 unlimited", map[string]string{"v1": "9223372036854771712"}, 0},
		{"v1 when v2 is missing", map[string]string{"v1": "134217728"}, 128 << 20},
		{"the first readable file decides", map[string]string{"v2": "x", "v1": "134217728"}, 0},
		{"zero", map[string]string{"v2": "0"}, 0},
		{"none", nil, 0},
	}
	for _, c := range cases {
		if got := Cgroup(files(c.m), "v2", "v1"); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
}

func TestServer(t *testing.T) {
	cases := []struct {
		name          string
		ram, cg, want int64
	}{
		{"nothing known sets nothing", 0, 0, 0},
		{"a 2 GiB host gets the floor", 2 << 30, 0, 256 << 20},
		{"a 4 GiB host", 4 << 30, 0, 512 << 20},
		{"a 32 GiB host gets the ceiling", 32 << 30, 0, 1 << 30},
		{"a tighter container wins", 8 << 30, 512 << 20, 384 << 20},
		{"a looser container does not", 4 << 30, 4 << 30, 512 << 20},
		{"a container alone", 0, 1 << 30, 768 << 20},
	}
	for _, c := range cases {
		if got := Server(c.ram, c.cg); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
}
