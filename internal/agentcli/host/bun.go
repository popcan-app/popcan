package host

import (
	"fmt"
	"maps"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/agentcli"
	"github.com/popcan-app/popcan/internal/agentcli/npm"
)

const (
	// BunDir holds Bun in the program volume; its bin comes right after ShimDir in a run's PATH.
	BunDir = ".popcan-bun"
	// Bunfig is Bun's global settings in the agent's home, copied from BunDir by every install.
	Bunfig = ".bunfig.toml"
	// MinReleaseAge matches npmget.MinAge.
	MinReleaseAge = 7 * 24 * time.Hour
)

// BunBuild is one package of Bun on the registry, pinned by the SHA-256 of its archive and of the program in it.
type BunBuild struct {
	// Path is the archive's address below the registry.
	Path    string
	Archive string
	Program string
}

// BunRelease is the Bun every agent CLI container gets, by `uname -m`. The images are Debian, so the builds are glibc ones.
type BunRelease struct {
	Version string
	Builds  map[string]BunBuild
}

var Bun = BunRelease{
	Version: "1.4.3",
	Builds: map[string]BunBuild{
		"x86_64": {
			Path:    "@oven/bun-linux-x64-baseline/-/bun-linux-x64-baseline-1.4.3.tgz",
			Archive: "1a81395cfbd4c36573ef9b2d51da5231b63b2d0ad0e2a8ed2b075dada0de6dfb",
			Program: "7ce7d6b654eddeec20afddf2396317fba6dc19ab52788a27e894e1806bf8f24b",
		},
		"aarch64": {
			Path:    "@oven/bun-linux-aarch64/-/bun-linux-aarch64-1.4.3.tgz",
			Archive: "557e9d56871b316ccc56856995283e798839b2fcb21adeef39d6413b715633e1",
			Program: "029ece746ac9f970c76d8f48bdd1b1d0c52f3636b74d19f546f5e7c1165c0abe",
		},
	},
}

// BunConfig keeps lifecycle scripts off, for trustedDependencies too, pins exact versions and waits as long as npmget before a version is used.
// The registry stands here as the default; a run names the owner's in BUN_CONFIG_REGISTRY.
func BunConfig() string {
	return `telemetry = false

[install]
registry = "https://` + npm.Registry + `"
exact = true
ignoreScripts = true
minimumReleaseAge = ` + strconv.Itoa(int(MinReleaseAge.Seconds())) + `
saveTextLockfile = true
`
}

// bunInstall fetches Bun for this machine through the proxy, checks the archive before unpacking it and the program after.
func bunInstall(r BunRelease) string {
	var b strings.Builder
	b.WriteString("case \"$(uname -m)\" in\n")
	for _, m := range slices.Sorted(maps.Keys(r.Builds)) {
		x := r.Builds[m]
		fmt.Fprintf(&b, "%s) bun_from=%s bun_archive=%s bun_program=%s ;;\n", m, x.Path, x.Archive, x.Program)
	}
	dir := `"$HOME/` + BunDir + `"`
	b.WriteString(`*) exit 3 ;;
esac
bun_version=` + r.Version + `
bun_tmp="${TMPDIR:-/tmp}/popcan-bun-$bun_version"
rm -rf "$bun_tmp"
mkdir -p "$bun_tmp"
NODE_USE_ENV_PROXY=1 node -e 'fetch(process.argv[1]).then(async (r) => {
  if (!r.ok) process.exit(4)
  await require("stream/promises").pipeline(r.body, require("fs").createWriteStream(process.argv[2]))
})' "https://` + npm.Registry + `/$bun_from" "$bun_tmp/bun.tgz"
echo "$bun_archive  $bun_tmp/bun.tgz" | sha256sum -c -
tar -xzf "$bun_tmp/bun.tgz" -C "$bun_tmp" --strip-components=2 package/bin/bun
echo "$bun_program  $bun_tmp/bun" | sha256sum -c -
mkdir -p ` + dir + `/bin
mv "$bun_tmp/bun" ` + dir + `/bin/bun
rm -rf "$bun_tmp"
chmod 0555 ` + dir + `/bin/bun
ln -sf bun ` + dir + `/bin/bunx
cat > ` + dir + `/` + Bunfig + ` <<'POPCAN_BUNFIG'
` + BunConfig() + `POPCAN_BUNFIG
`)
	return b.String()
}

// runPath is the PATH of a container that has the program volume at root: the shims, Bun, the CLI, the system.
func runPath(root string, r agentcli.Recipe) string {
	return strings.Join([]string{
		path.Join(root, ShimDir), path.Join(root, BunDir, "bin"), path.Join(root, r.Path),
		"/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin",
	}, ":")
}

// bunfigCopy puts the global settings where Bun looks for them, the home of the kept container.
func bunfigCopy(r agentcli.Recipe) []string {
	return []string{"cp", "--", path.Join(agentcli.ProgramDir, BunDir, Bunfig), path.Join(r.Home, Bunfig)}
}

// registryHost is the host of the owner's registry, "" when it is not an https address.
func registryHost(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

// withHost adds name to a list of allowed hosts; an empty list already allows every public host.
func withHost(hosts agentcli.Hosts, name string) agentcli.Hosts {
	if name == "" || len(hosts) == 0 || hosts.Allow(name) {
		return hosts
	}
	return append(slices.Clone(hosts), name)
}
