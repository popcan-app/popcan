// Package release says which version of Popcan this is and what it was tried with.
package release

import (
	_ "embed"
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
)

// Version is set by the build: X.Y.Z or X.Y.Z-rc.N for a release, main-<commit> for a push to main.
var Version = "dev"

// movingDevice is what a server that is no release runs: the phone of the last push.
const movingDevice = "ghcr.io/popcan-app/device:16"

// ReleaseRestic is part of the image of the server, so its sums are those the image was built with.
type ReleaseRestic struct {
	Version string `json:"version"`
	AMD64   string `json:"amd64"`
	ARM64   string `json:"arm64"`
}

// ReleaseTested is what a release was tried with. Images are named by their digest.
type ReleaseTested struct {
	Device string        `json:"device"`
	Agents string        `json:"agents"`
	Shell  string        `json:"shell"`
	Voice  string        `json:"voice"`
	Restic ReleaseRestic `json:"restic"`
}

//go:embed tested.json
var file []byte

// Tested is the list in tested.json.
var Tested = parse(file)

func parse(b []byte) (l ReleaseTested) {
	_ = json.Unmarshal(b, &l)
	return l
}

// Device is the image of the phone this version uses when the owner names none.
func Device(version string) string {
	if Is(version) {
		return Tested.Device
	}
	return movingDevice
}

var form = regexp.MustCompile(`^(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})(?:-rc\.([1-9][0-9]{0,5}))?$`)

// Is says whether this is the version of a release or of a candidate for one.
func Is(version string) bool { return form.MatchString(version) }

// Final says whether this is the version of a release that is no candidate.
func Final(version string) bool { return Is(version) && !strings.Contains(version, "-") }

// Newer says whether a is a later release than b. A candidate comes before its release.
func Newer(a, b string) bool {
	x, y := form.FindStringSubmatch(a), form.FindStringSubmatch(b)
	if x == nil || y == nil {
		return false
	}
	for i := 1; i <= 4; i++ {
		if m, n := number(x[i]), number(y[i]); m != n {
			return m > n
		}
	}
	return false
}

func number(s string) int {
	if s == "" {
		return 1 << 30
	}
	n, _ := strconv.Atoi(s)
	return n
}
