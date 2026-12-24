package deploy

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestTheInstallerWaitsForASetupLinkOnlyWithoutAnOwner(t *testing.T) {
	const (
		listening = "time=2026-12-24T10:00:02Z level=INFO msg=listening addr=[::]:8080\n"
		link      = "Open this link within 24 hours to create the owner:\n  http://localhost:8080/setup#abc_DEF-1\n"
		starting  = "time=2026-12-24T10:00:00Z level=INFO msg=\"device listening soon\"\n"
	)
	for name, c := range map[string]struct {
		logs  []string
		waits int
		code  int
		says  string
	}{
		"an owner":                     {logs: []string{starting, starting + listening}, waits: 2, says: "the owner exists already"},
		"no owner":                     {logs: []string{starting, starting + link + listening}, waits: 1, says: "/setup#abc_DEF-1"},
		"the link before it listens":   {logs: []string{link}, waits: 0, says: "/setup#abc_DEF-1"},
		"the link comes after its log": {logs: []string{listening, listening + link}, waits: 1, says: "/setup#abc_DEF-1"},
		"it never starts":              {logs: []string{starting}, waits: 60, code: 1, says: "the server did not start"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			for i, l := range c.logs {
				write(t, filepath.Join(dir, string(rune('0'+i))), l)
			}
			stub := `docker() {
	[ "$1 $2" != "logs --tail" ] || return 0
	n="$(cat "$FAKE/n" 2>/dev/null || echo 0)"
	cat "$FAKE/$n"
	[ ! -f "$FAKE/$((n + 1))" ] || echo "$((n + 1))" >"$FAKE/n"
}
sleep() { echo x >>"$FAKE/slept"; }
FAKE='` + dir + `'
LISTEN=127.0.0.1:8080`
			write(t, filepath.Join(dir, "slept"), "")
			code, out := runWith(t, nil, stub, "setup_link")
			if code != c.code || !strings.Contains(out, c.says) {
				t.Fatal(code, out)
			}
			if n := strings.Count(read(t, filepath.Join(dir, "slept")), "x"); n != c.waits {
				t.Fatalf("waited %d times, want %d", n, c.waits)
			}
		})
	}
}
