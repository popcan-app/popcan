package deploy

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestARerunOnAlpineWritesTheSettingsOfItsPodmanAgain(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ ours, runtime, apk, want, says string }{
		"set up by the installer":   {ours: "true", runtime: "sh", apk: "false", want: "sock\nconfigure\n"},
		"the runtime is missing":    {ours: "true", runtime: "popcan-no-runtime", apk: "true", want: "sock\napk add --no-cache popcan-no-runtime\nconfigure\n"},
		"the runtime cannot be had": {ours: "true", runtime: "popcan-no-runtime", apk: "false", want: "sock\napk add --no-cache popcan-no-runtime\n", says: "stay as they are"},
		"somebody else's":           {ours: "false", runtime: "sh", apk: "false"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			calls := filepath.Join(t.TempDir(), "calls")
			write(t, calls, "")
			stubs := `engine_answers() { :; }
engine_is_podman() { false; }
has_podman_sock_service() { ` + c.ours + `; }
install_podman_sock() { echo sock >>"$CALLS"; }
configure_podman_common() { echo configure >>"$CALLS"; }
podman_runtime() { echo ` + c.runtime + `; }
apk() { echo "apk $*" >>"$CALLS"; ` + c.apk + `; }
`
			code, out := runWith(t, append(os.Environ(), "CALLS="+calls), stubs, "setup_container_engine")
			if got := read(t, calls); code != 0 || got != c.want || !strings.Contains(out, c.says) {
				t.Fatalf("exit %d, calls %q\n%s", code, got, out)
			}
		})
	}
}
