package docker

import (
	"encoding/json"
	"io"
	"net/http"
	"testing"
)

func TestLimitsFollowTheHostsMemory(t *testing.T) {
	cases := []struct {
		name               string
		ram, agent, runner int64
		tmp                string
	}{
		{"unknown keeps the old limits", 0, 2 << 30, 2 << 30, "size=1024m"},
		{"a 1 GiB host gets the floors", 1 << 30, 768 << 20, 512 << 20, "size=384m"},
		{"a 2 GiB host", 2 << 30, 768 << 20, 512 << 20, "size=384m"},
		{"a 4 GiB host", 4 << 30, 1536 << 20, 1 << 30, "size=768m"},
		{"an 8 GiB host reaches the ceilings", 8 << 30, 2 << 30, 2 << 30, "size=1024m"},
		{"a 64 GiB host stays at the ceilings", 64 << 30, 2 << 30, 2 << 30, "size=1024m"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			mem, tmp := agentLimits(c.ram)
			if mem != c.agent || tmp != "rw,nosuid,nodev,mode=1777,"+c.tmp {
				t.Fatalf("agent %d %q, want %d %q", mem, tmp, c.agent, c.tmp)
			}
			if r := runnerLimit(c.ram); r != c.runner {
				t.Fatalf("runner %d, want %d", r, c.runner)
			}
		})
	}
}

func TestShellLimitsFollowTheHostsMemory(t *testing.T) {
	for ram, want := range map[int64]struct {
		memory int64
		tmp    string
	}{
		0:        {1536 << 20, "size=192m"},
		1 << 30:  {384 << 20, "size=64m"},
		2 << 30:  {(2 << 30) / 5, "size=64m"},
		4 << 30:  {(4 << 30) / 5, "size=102m"},
		64 << 30: {1536 << 20, "size=192m"},
	} {
		if mem, tmp := shellLimits(ram); mem != want.memory || tmp != "rw,nosuid,nodev,mode=1777,"+want.tmp {
			t.Errorf("%d: %d %q", ram, mem, tmp)
		}
	}
}

func TestAgentContainerSizedFromTheEngine(t *testing.T) {
	f := &agentEngine{mem: 2 << 30}
	a := agentsOn(t, f, "")
	if _, err := a.Run(t.Context(), runContainer(), io.Discard); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Run(t.Context(), runContainer(), io.Discard); err != nil {
		t.Fatal(err)
	}
	var cc containerConfig
	if err := json.Unmarshal([]byte(f.find(http.MethodPost, "/containers/create")[0].body), &cc); err != nil {
		t.Fatal(err)
	}
	if cc.HostConfig.Memory != 768<<20 || cc.HostConfig.Tmpfs["/tmp"] != "rw,nosuid,nodev,mode=1777,size=384m" {
		t.Fatalf("%d %q", cc.HostConfig.Memory, cc.HostConfig.Tmpfs["/tmp"])
	}
	if n := len(f.find(http.MethodGet, "/info")); n != 1 {
		t.Fatalf("asked the engine %d times", n)
	}
}
