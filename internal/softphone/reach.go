package softphone

import (
	"fmt"
	"net/netip"
	"strings"
)

const maxReach = 8

// reachable adds the addresses the browser may find the port at, which a server in a container cannot see itself.
func reachable(answer string, port int, at []netip.Addr) string {
	var b strings.Builder
	n := 0
	for _, a := range at {
		a = a.Unmap().WithZone("")
		if n == maxReach || !a.IsValid() || a.IsUnspecified() || a.IsMulticast() || strings.Contains(answer, fmt.Sprintf(" %s %d typ ", a, port)) {
			continue
		}
		n++
		fmt.Fprintf(&b, "a=candidate:9%d 1 udp %d %s %d typ host\r\n", n, 126<<24|(65535-n)<<8|255, a, port)
	}
	const end = "a=end-of-candidates"
	if i := strings.Index(answer, end); i >= 0 {
		return answer[:i] + b.String() + answer[i:]
	}
	return answer
}
