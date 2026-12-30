# tcp

gVisor's TCP (`pkg/tcpip/transport/tcp`) at the version `go.mod` names, with one change. Apache-2.0, named in `NOTICE`. Everything that runs a gVisor stack in Popcan takes TCP from here: `internal/wgnet`, and through it the WireGuard exits and the line between machines, and `internal/exits/openvpn`.

- **Why:** when everything under way is lost, the sender waits for its timeout and sends one packet. gVisor's loss detection (RACK) then begins a recovery of its own, in which the lost packets still count as under way, so two packets leave for each timeout and a connection crawls for minutes. `rack.patch` keeps RACK from beginning one while the sender recovers from a timeout.
- **Never edited by hand.** `scripts/gvisor-tcp.sh`, a part of `make gen`, writes the `*.gen.go` files: the package without its code for saving a stack to disk, the one file it needs from a folder other modules may not import, and the patch. `make check` fails when the copy does not belong to the version in `go.mod`, and the script fails when the patch no longer fits.
- **An update of gVisor** is therefore `go get`, `make gen` and the tests.
- **When it goes:** `TestGVisorStillStallsWithoutThePatch` in `internal/wgnet` runs the same loss through gVisor's own package and fails once that stands it. It measures only a version other than the one it names as stalling, so it runs when gVisor is updated. Then this folder and the script are removed.
- `govulncheck` knows the module but not this copy. A report about gVisor's `transport/tcp` counts for both.
- Two files import `unsafe` as gVisor wrote them, one to look at a slice as an array and one for the size of a struct. They are in `unsafe-allowlist.txt`.
