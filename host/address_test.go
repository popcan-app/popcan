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
const router = `what="$*"; set -- "$1" $(cat "$ROUTER")
case "$1" in
-4) [ -z "${2:-}" ] || case "$what" in *get*) echo "192.0.2.1 dev eth0 src $2 uid 0" ;; *) echo "default via 192.0.2.1 dev eth0" ;; esac ;;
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

// cards stands in for ip: the file has a card in each line, its kind, its address and the router behind it.
const cards = `case "$*" in
"-o addr show scope global") awk '$3 != "-" { print NR ": " $1 "    inet " $3 "/24 scope global " $1 }' "$ROUTER" ;;
"-o -d link show") awk '
	$2 == "ether" { link = "link/ether 02:00:00:00:00:01" }
	$2 == "none" { link = "link/none" }
	$2 == "tap" { link = "link/ether 02:00:00:00:00:01 promiscuity 0 \\    tun type tap pi off" }
	$2 == "dummy" { link = "link/ether 02:00:00:00:00:01 promiscuity 0 \\    dummy addrgenmode eui64" }
	{ print NR ": " $1 "@if9: <UP> mtu 1500 \\    " link " " }' "$ROUTER" ;;
"-4 route get 192.0.2.1") awk 'NR == 1 { print "192.0.2.1 dev " $1 " src " $3 " uid 0" }' "$ROUTER" ;;
"-4 route show default") awk '$4 != "" { print "default via " $4 " dev " $1 " metric " NR }' "$ROUTER" ;;
esac`

func TestTheHomeAddressIsNeverThatOfAVPN(t *testing.T) {
	t.Parallel()
	const home, vpn = "eth0 ether 192.0.2.7 192.0.2.1\n", "exit none 198.51.100.2 198.51.100.1\n"
	for name, c := range map[string]struct {
		conf, was string
		looks     []string
		want      []string
	}{
		"the cable is out for a while": {"", "192.0.2.7", []string{vpn + home, vpn, vpn, vpn + home}, []string{"192.0.2.7", "192.0.2.7", "192.0.2.7", "192.0.2.7"}},
		"the VPN had taken it":         {"", "198.51.100.2", []string{vpn, vpn + home}, []string{"198.51.100.2", "192.0.2.7"}},
		"a tap card":                   {"", "192.0.2.7", []string{"lan9 tap 198.51.100.2 198.51.100.1\n"}, []string{"192.0.2.7"}},
		"a card that leads nowhere":    {"", "192.0.2.7", []string{"exit dummy 198.51.100.2 198.51.100.1\n"}, []string{"192.0.2.7"}},
		"cards known by their names": {
			"", "192.0.2.7",
			[]string{"tailscale0 ether 100.64.0.2 100.64.0.1\nwg0 ether 10.9.0.2 10.9.0.1\npodman1 ether 10.88.0.1 10.88.0.2\nbr-0123456789ab ether 172.18.0.1 172.18.0.2\n"},
			[]string{"192.0.2.7"},
		},
		"a card without a router":          {"", "192.0.2.7", []string{home, "eth1 ether 203.0.113.5\n"}, []string{"192.0.2.7", "192.0.2.7"}},
		"another address of the card":      {"", "192.0.2.7", []string{home, vpn + "eth0 ether 192.0.2.9\n"}, []string{"192.0.2.7", "192.0.2.9"}},
		"another card, then back":          {"", "192.0.2.7", []string{home, vpn + "wlan0 ether 192.0.2.8 192.0.2.1\n", "wlan0 ether 192.0.2.8 192.0.2.1\n" + home}, []string{"192.0.2.7", "192.0.2.8", "192.0.2.7"}},
		"back with another address":        {"", "192.0.2.7", []string{home, "wlan0 ether 192.0.2.8 192.0.2.1\n", "wlan0 ether 192.0.2.8 192.0.2.1\neth0 ether 192.0.2.9 192.0.2.1\n"}, []string{"192.0.2.7", "192.0.2.8", "192.0.2.9"}},
		"a second card beside it":          {"", "192.0.2.7", []string{"wlan0 ether 192.0.2.8 192.0.2.1\n" + home}, []string{"192.0.2.7"}},
		"a bridge of the owner":            {"", "192.0.2.7", []string{"br-lan ether 192.0.2.9 192.0.2.1\n"}, []string{"192.0.2.9"}},
		"the address the owner gave":       {"ADDRESS=198.51.100.2\n", "198.51.100.2", []string{vpn + home}, []string{"198.51.100.2"}},
		"the address the owner chose":      {"LISTEN=198.51.100.2:8080\n", "198.51.100.2", []string{home}, []string{"198.51.100.2"}},
		"nothing but a VPN from the start": {"", "127.0.0.1", []string{vpn, vpn + home}, []string{"127.0.0.1", "192.0.2.7"}},
	} {
		dir := t.TempDir()
		conf := filepath.Join(dir, "conf")
		write(t, conf, read(t, "popcan.conf")+c.conf, 0o644)
		write(t, conf+".address", c.was+":8080\n", 0o644)
		for i, look := range c.looks {
			write(t, filepath.Join(dir, "router"), look, 0o644)
			cmd := exec.Command("sh", sbin+"popcan-addresses", conf)
			cmd.Env = append(programs(t, map[string]string{"ip": cards}), "ROUTER="+filepath.Join(dir, "router"))
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%s: %v %s", name, err, out)
			}
			if got := strings.TrimSpace(read(t, conf+".address")); got != c.want[i]+":8080" {
				t.Errorf("%s, look %d: %q, want %q", name, i, got, c.want[i])
			}
		}
	}
}

func TestTheServerStartsWithTheHomeAddressWhileAVPNIsTheWayOut(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	conf := filepath.Join(dir, "conf")
	write(t, conf, read(t, "popcan.conf")+"DATA="+filepath.Join(dir, "data")+"\n", 0o644)
	for _, x := range []struct{ has, want string }{
		{"wg0 none 198.51.100.2 198.51.100.1\neth0 ether 192.0.2.7 192.0.2.1\n", "192.0.2.7:8080\n"},
		{"wg0 none 198.51.100.2 198.51.100.1\n", "192.0.2.7:8080\n"},
	} {
		write(t, filepath.Join(dir, "router"), x.has, 0o644)
		cmd := exec.Command("sh", sbin+"popcan-server", conf)
		cmd.Env = append(programs(t, map[string]string{"podman": podman, "getent": "echo docker:x:101:", "chown": "", "ip": cards}),
			"CALLS="+filepath.Join(dir, "calls"), "LINK=", "ROUTER="+filepath.Join(dir, "router"))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatal(string(out), err)
		}
		if got := read(t, conf+".address"); got != x.want {
			t.Errorf("%q, want %q", got, x.want)
		}
	}
}

func TestASlowSetupSaysThatItGoesOn(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	busy := filepath.Join(dir, "io")
	write(t, busy, "some avg10=1.00 avg60=75.20 avg300=3.00 total=1\nfull avg10=0.00 avg60=0.00 avg300=0.00 total=1\n", 0o644)
	calm := filepath.Join(dir, "calm")
	write(t, calm, "some avg10=99.00 avg60=2.00 avg300=99.00 total=1\n", 0o644)
	for pressure, want := range map[string]string{
		busy: "popcan: still working, 1 min so far. The disk of this machine is slow or busy\n",
		calm: "popcan: still working, 1 min so far\npopcan: still working, 2 min so far\npopcan: still working, 3 min so far. The disk or the connection of this machine is slow\n",
	} {
		cmd := exec.Command("sh", "-c", `sh "$1" $$ 0.05 "$2" & sleep 1; kill $!`, "sh", sbin+"popcan-still", pressure)
		out, err := cmd.CombinedOutput()
		if err != nil || !strings.HasPrefix(string(out), want) {
			t.Errorf("%v %q", err, out)
		}
	}
	setup, first := read(t, "setup.sh"), read(t, "first.start")
	if a, b := strings.Index(setup, "popcan-still"), strings.Index(setup, "install_packages \"\"\n"); a < 0 || a > b || !strings.Contains(first, "step 3 of 3") {
		t.Error("the setup does not say how far it is")
	}
}
