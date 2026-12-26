package host

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// router stands in for ip: the file has the address of the way out first, then what else the machine has.
const router = `set -- "$1" $(cat "$ROUTER")
case "$1" in
-4) [ -z "${2:-}" ] || echo "192.0.2.1 dev eth0 src $2 uid 0" ;;
*) shift; for a in "$@"; do echo "2: eth0    inet $a/24 scope global eth0"; done ;;
esac`

func TestANewAddressFromTheRouterIsWrittenWithoutPopcanServer(t *testing.T) {
	t.Parallel()
	for _, script := range []string{"etc/local.d/popcan-addresses.start", "etc/periodic/hourly/popcan-addresses"} {
		if !strings.HasSuffix(read(t, "root/"+script), "\nexec /usr/local/sbin/popcan-addresses\n") {
			t.Error(script, "does something else")
		}
	}
	for name, c := range map[string]struct{ conf, was, has, want string }{
		"another address":           {"", "192.0.2.7:8080", "192.0.2.9", "192.0.2.9:8080"},
		"a shorter one":             {"", "192.0.2.107:8080", "192.0.2.9", "192.0.2.9:8080"},
		"none before":               {"", "127.0.0.1:8080", "192.0.2.9", "192.0.2.9:8080"},
		"the same":                  {"", "192.0.2.7:8080", "192.0.2.7", "192.0.2.7:8080"},
		"a second way out":          {"", "192.0.2.7:8080", "192.0.2.9 192.0.2.7", "192.0.2.7:8080"},
		"nothing for now":           {"", "192.0.2.7:8080", "", "192.0.2.7:8080"},
		"another port":              {"LISTEN=0.0.0.0:9000\n", "192.0.2.7:9000", "192.0.2.9", "192.0.2.9:9000"},
		"a name the owner gave":     {"ADDRESS=localhost\n", "localhost:8080", "192.0.2.9", "localhost:8080"},
		"an address the owner gave": {"ADDRESS=192.0.2.50\n", "192.0.2.50:8080", "192.0.2.9", "192.0.2.50:8080"},
		"one it listens on":         {"LISTEN=127.0.0.1:8080\n", "127.0.0.1:8080", "192.0.2.9", "127.0.0.1:8080"},
		"a helper has none":         {"ROLE=helper\n", "", "192.0.2.9", ""},
	} {
		dir := t.TempDir()
		conf := filepath.Join(dir, "conf")
		write(t, conf, read(t, "popcan.conf")+c.conf, 0o644)
		if c.was != "" {
			write(t, conf+".address", c.was+"\n", 0o644)
		}
		before, _ := os.Stat(conf + ".address")
		write(t, filepath.Join(dir, "router"), c.has, 0o644)
		cmd := exec.Command("sh", sbin+"popcan-addresses", conf)
		cmd.Env = append(programs(t, map[string]string{"ip": router}), "ROUTER="+filepath.Join(dir, "router"))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v %s", name, err, out)
		}
		b, _ := os.ReadFile(conf + ".address")
		if got := strings.TrimSpace(string(b)); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
		if after, _ := os.Stat(conf + ".address"); before != nil && !os.SameFile(before, after) {
			t.Errorf("%s: the container still has the old file", name)
		}
	}
}

func TestTheMachineLooksForANewAddressAndDoesNotFollowEachChange(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	conf := filepath.Join(dir, "conf")
	write(t, conf, read(t, "popcan.conf")+"DATA="+filepath.Join(dir, "data")+"\n", 0o644)
	write(t, conf+".address", "192.0.2.7:8080\n", 0o644)
	write(t, filepath.Join(dir, "router"), "192.0.2.7", 0o644)
	script := read(t, sbin+"popcan-wishes")
	for long, short := range map[string]string{"rounds % 15": "rounds % 2", "rounds + 300": "rounds + 12"} {
		if !strings.Contains(script, long) {
			t.Fatal("the script has another time than", long)
		}
		script = strings.Replace(script, long, short, 1)
	}
	write(t, filepath.Join(dir, "popcan-wishes"), script, 0o755)
	write(t, filepath.Join(dir, "popcan-addresses"), read(t, sbin+"popcan-addresses"), 0o755)
	cmd := exec.Command("sh", filepath.Join(dir, "popcan-wishes"), conf)
	cmd.Env = append(programs(t, map[string]string{
		"ip": router, "timeout": `shift; exec "$@"`, "rc-service": "exit 1",
		"sleep": `cat "$SEEN.address" >>"$SEEN.seen"
n=$(($(cat "$SEEN.n" 2>/dev/null || echo 0) + 1)); echo "$n" >"$SEEN.n"
[ "$n" -lt 30 ] || kill "$PPID"
[ $((n % 4)) != 0 ] || echo "192.0.2.$((n / 4 % 2 + 7))" >"$ROUTER"`,
	}), "ROUTER="+filepath.Join(dir, "router"), "SEEN="+conf)
	out, _ := cmd.CombinedOutput()
	changes, last := []string{}, ""
	for i, line := range strings.Split(strings.TrimSpace(read(t, conf+".seen")), "\n") {
		if line = strings.TrimSpace(line); line != last {
			changes, last = append(changes, strconv.Itoa(i)+" "+line), line
		}
	}
	if got := strings.Join(changes, ", "); got != "0 192.0.2.7:8080, 4 192.0.2.8:8080, 16 192.0.2.7:8080, 28 192.0.2.8:8080" {
		t.Errorf("%s\n%s", got, out)
	}
	if got := strings.TrimSpace(read(t, conf+".addresses")); got == "" {
		t.Error("the machine's own addresses are not looked at")
	}
}
