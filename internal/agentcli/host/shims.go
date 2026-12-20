package host

import (
	"path"
	"strings"

	"github.com/popcan-app/popcan/internal/agentcli"
)

// ShimDir holds npm, npx, pnpm, pnpx and yarn in the program volume; it comes first in a run's PATH.
const ShimDir = ".popcan-shims"

// Shims are the names that hand over to Bun, the only package manager (DECISIONS 219).
var Shims = []string{"npm", "npx", "pnpm", "pnpx", "yarn"}

// Shim is the one script behind every name of Shims: common commands become Bun's, anything else is refused.
const Shim = `#!/bin/sh
tool=${0##*/}
no() {
	echo "$tool: Bun is the only package manager here. Use bun add, bun install, bun remove, bun run, bun test or bunx." >&2
	exit 1
}
named() {
	for a in "$@"; do
		case $a in -*) ;; *) return 0 ;; esac
	done
	return 1
}
to_bun() {
	command -v bun >/dev/null 2>&1 || {
		echo "$tool: Bun is the only package manager here, and this container has no bun." >&2
		exit 127
	}
	exec bun "$@"
}
cmd=${1-}
[ $# -gt 0 ] && shift
case $tool in
npx | pnpx)
	[ -n "$cmd" ] || no
	to_bun x "$cmd" "$@"
	;;
yarn)
	case $cmd in
	"" | install) to_bun install "$@" ;;
	add) named "$@" || no; to_bun add "$@" ;;
	remove) named "$@" || no; to_bun remove "$@" ;;
	dlx) [ $# -gt 0 ] || no; to_bun x "$@" ;;
	test) to_bun test "$@" ;;
	run) [ $# -gt 0 ] || no; to_bun run "$@" ;;
	-*) no ;;
	*) to_bun run "$cmd" "$@" ;;
	esac
	;;
npm | pnpm)
	case $cmd in
	i | install | add) if named "$@"; then to_bun add "$@"; else to_bun install "$@"; fi ;;
	ci) to_bun install --frozen-lockfile ;;
	uninstall | remove | rm | un) named "$@" || no; to_bun remove "$@" ;;
	run | run-script) [ $# -gt 0 ] || no; to_bun run "$@" ;;
	test | t) to_bun test "$@" ;;
	exec | dlx) [ $# -gt 0 ] || no; to_bun x "$@" ;;
	*) no ;;
	esac
	;;
*) no ;;
esac
`

// shimInstall writes the shims into the program volume after the CLI's own install.
func shimInstall() string {
	var b strings.Builder
	dir := `"$HOME/` + ShimDir + `"`
	b.WriteString("mkdir -p " + dir + "\ncat > " + dir + "/npm <<'POPCAN_SHIM'\n" + Shim + "POPCAN_SHIM\nchmod 0555 " + dir + "/npm\n")
	for _, s := range Shims[1:] {
		b.WriteString("ln -sf npm " + dir + "/" + s + "\n")
	}
	return b.String()
}

func shimPath() string { return path.Join(agentcli.ProgramDir, ShimDir) }
