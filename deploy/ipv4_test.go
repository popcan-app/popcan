package deploy

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestPortsForEveryAddressAreIPv4OnPodman(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		podman, listen, want string
	}{
		"Podman":                {podman: "true", want: "-p 0.0.0.0:8080:8080 -p 0.0.0.0:443:443 -p 0.0.0.0:2222:2222 -p 0.0.0.0:20000:20000/udp -p 0.0.0.0:8081:8081"},
		"Podman on one address": {podman: "true", listen: "127.0.0.1:8080", want: "-p 127.0.0.1:8080:8080 -p 0.0.0.0:443:443 -p 0.0.0.0:2222:2222 -p 0.0.0.0:20000:20000/udp -p 127.0.0.1:8081:8081"},
		"Docker":                {podman: "false", want: "-p 8080:8080 -p 443:443 -p 2222:2222 -p 20000:20000/udp -p 8081:8081"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir, env := fakeDocker(t, "")
			write(t, filepath.Join(dir, "calls"), "")
			env = append(env, "POPCAN_TLS=1", "POPCAN_LISTEN="+c.listen)
			prelude := hostStubs + "nohup() { :; }\npull_pinned() { :; }\npodman() { :; }\nPROC_NET=" + dir + "\nengine_is_podman() { " + c.podman + "; }\n"
			code, out := runWith(t, env, prelude, "install", "--git-port", "2222")
			var ports []string
			for l := range strings.Lines(read(t, filepath.Join(dir, "calls"))) {
				if strings.HasPrefix(l, "run ") {
					f := strings.Fields(l)
					for i := range len(f) - 1 {
						if f[i] == "-p" {
							ports = append(ports, "-p "+f[i+1])
						}
					}
				}
			}
			if got := strings.Join(ports, " "); code != 0 || got != c.want {
				t.Fatalf("%d %s\n%s", code, got, out)
			}
		})
	}
}
