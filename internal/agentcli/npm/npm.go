// Package npm writes the install script of an agent CLI that comes as one npm package per architecture.
package npm

import (
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/agentcli"
)

const (
	// Image has Node and tar, and neither a downloader nor root certificates.
	Image = "node:22-bookworm-slim@sha256:bb1bfa8eeb0ecbb463fc52f1b689d147b73f53cc57ab6cf0d22eb27504e27070"
	// Registry is the only host the script talks to.
	Registry = "registry.npmjs.org"

	roots = "ca.pem"
)

// Archive is one package of the registry, pinned by the SHA-256 of its archive.
type Archive struct {
	// Path is the address below the registry.
	Path string
	Sum  string
	// Dir is the folder of the archive whose contents become the program.
	Dir string
}

// Env makes a program that brings no root certificates use the ones Install wrote.
func Env() map[string]string {
	return map[string]string{"SSL_CERT_FILE": path.Join(agentcli.ProgramDir, roots)}
}

// Install fetches the archive for this machine (by `uname -m`), checks it, and only then unpacks it into HOME.
func Install(archives map[string]Archive) string {
	var b strings.Builder
	b.WriteString("case \"$(uname -m)\" in\n")
	for _, m := range slices.Sorted(maps.Keys(archives)) {
		a := archives[m]
		fmt.Fprintf(&b, "%s) from=%s archive=%s dir=%s ;;\n", m, a.Path, a.Sum, a.Dir)
	}
	b.WriteString(`*) exit 3 ;;
esac
export NODE_USE_ENV_PROXY=1
node -e 'require("fs").writeFileSync(process.env.HOME + "/` + roots + `", require("tls").rootCertificates.join("\n"))'
node -e 'fetch(process.argv[1]).then(async (r) => {
  if (!r.ok) process.exit(4)
  await require("stream/promises").pipeline(r.body, require("fs").createWriteStream("/tmp/package.tgz"))
})' "https://` + Registry + `/$from"
echo "$archive  /tmp/package.tgz" | sha256sum -c -
tar -xzf /tmp/package.tgz -C "$HOME" --strip-components="$(echo "$dir" | tr / '\n' | wc -l)" "$dir"
rm /tmp/package.tgz`)
	return b.String()
}
