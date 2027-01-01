// Package osupdates is the updates of Alpine, its kernel and the packages on the machines Popcan runs on: what waits, what
// of it closes a known hole, and the owner's press.
package osupdates

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/popcan-app/popcan/internal/machines/wire"
)

// File is where popcan-system, a script of root, writes what it knows. Nobody else can.
const File = "/run/popcan-host/system"

const (
	maxReport   = 128 << 10
	maxPackages = 500
	// Kernel is the package a restart installs. Alpine lists no holes for it.
	Kernel = "linux-lts"
)

var token = regexp.MustCompile(`^[A-Za-z0-9._+~-]{1,100}$`)

// Parse passes over every line it does not know. It is nil when the file says nothing of a system.
func Parse(b []byte) *wire.System {
	if len(b) > maxReport {
		return nil
	}
	s := &wire.System{Packages: []wire.SystemPackage{}}
	for line := range strings.Lines(string(b)) {
		f := strings.Fields(line)
		if len(f) < 2 || slices.ContainsFunc(f, func(w string) bool { return !token.MatchString(w) }) {
			continue
		}
		at := func(i int) int64 {
			if i >= len(f) {
				return 0
			}
			n, err := strconv.ParseInt(f[i], 10, 64)
			if err != nil || n < 0 {
				return 0
			}
			return n
		}
		switch f[0] {
		case "alpine":
			s.Alpine = f[1]
		case "kernel":
			s.Kernel = f[1]
		case "checked":
			s.Checked = at(1)
		case "failed":
			s.Failed = at(1)
		case "restart":
			s.Restart = f[1]
		case "doing":
			s.Doing = f[1]
		case "setup":
			s.Setup = f[1]
		case "wish":
			s.Did, s.Number = wire.SystemDo(f[1]), at(2)
		case "ended":
			s.Ended, s.EndedAt = f[1], at(2)
		case "back":
			s.Back, s.BackAt = f[1], at(2)
		case "package":
			if len(f) == 5 && len(s.Packages) < maxPackages {
				s.Packages = append(s.Packages, wire.SystemPackage{Name: f[1], From: f[2], To: f[3], Origin: f[4]})
			}
		}
	}
	if s.Alpine == "" || s.Kernel == "" {
		return nil
	}
	return s
}
