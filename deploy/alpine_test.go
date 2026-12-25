package deploy

import (
	"os"
	"path/filepath"
	"testing"
)

func TestARerunOnAlpineWritesTheSettingsOfItsPodmanAgain(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ ours, want string }{
		"set up by the installer": {ours: "true", want: "sock\nconfigure\n"},
		"somebody else's":         {ours: "false"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			calls := filepath.Join(t.TempDir(), "calls")
			write(t, calls, "")
			stubs := `engine_answers() { :; }
has_podman_sock_service() { ` + c.ours + `; }
install_podman_sock() { echo sock >>"$CALLS"; }
configure_podman_common() { echo configure >>"$CALLS"; }
command() { false; }
`
			code, out := runWith(t, append(os.Environ(), "CALLS="+calls), stubs, "setup_container_engine")
			if got := read(t, calls); code != 0 || got != c.want {
				t.Fatalf("exit %d, calls %q\n%s", code, got, out)
			}
		})
	}
}
