package osupdates

import (
	"cmp"
	"regexp"
	"strings"
)

var (
	versionForm = regexp.MustCompile(`^([0-9]+(?:\.[0-9]+)*)([a-z]?)((?:_(?:alpha|beta|pre|rc|cvs|svn|git|hg|p)[0-9]*)*)(?:~[0-9a-f]+)?(?:-r([0-9]+))?$`)
	suffixForm  = regexp.MustCompile(`_([a-z]+)([0-9]*)`)
	suffixRank  = map[string]int{"alpha": -4, "beta": -3, "pre": -2, "rc": -1, "cvs": 1, "svn": 2, "git": 3, "hg": 4, "p": 5}
)

func validVersion(v string) bool { return len(v) <= 100 && versionForm.MatchString(v) }

// compareVersions orders versions of Alpine as apk does. Both have to be valid.
func compareVersions(a, b string) int {
	x, y := versionForm.FindStringSubmatch(a), versionForm.FindStringSubmatch(b)
	return cmp.Or(compareNumbers(x[1], y[1]), cmp.Compare(x[2], y[2]), compareSuffixes(x[3], y[3]), compareInts(x[4], y[4]))
}

func compareNumbers(a, b string) int {
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := range min(len(x), len(y)) {
		// Behind a dot a leading zero makes it a fraction.
		c := compareInts(x[i], y[i])
		if i > 0 && (x[i][0] == '0' || y[i][0] == '0') {
			c = strings.Compare(x[i], y[i])
		}
		if c != 0 {
			return c
		}
	}
	return cmp.Compare(len(x), len(y))
}

func compareInts(a, b string) int {
	a, b = strings.TrimLeft(a, "0"), strings.TrimLeft(b, "0")
	return cmp.Or(cmp.Compare(len(a), len(b)), strings.Compare(a, b))
}

func compareSuffixes(a, b string) int {
	x, y := suffixForm.FindAllStringSubmatch(a, -1), suffixForm.FindAllStringSubmatch(b, -1)
	for i := range max(len(x), len(y)) {
		var rx, ry int
		var nx, ny string
		if i < len(x) {
			rx, nx = suffixRank[x[i][1]], x[i][2]
		}
		if i < len(y) {
			ry, ny = suffixRank[y[i][1]], y[i][2]
		}
		if c := cmp.Or(cmp.Compare(rx, ry), compareInts(nx, ny)); c != 0 {
			return c
		}
	}
	return 0
}
