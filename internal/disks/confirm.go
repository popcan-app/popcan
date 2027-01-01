package disks

import (
	"math"
	"strconv"
	"strings"
)

const serialTyped = 4

// confirms is what the owner types before a drive that is not empty is erased: the last characters of its serial number,
// or its size when it has none of use.
func confirms(serial string, size int64) (by, text string) {
	if r := []rune(serial); len(r) >= serialTyped && !strings.ContainsFunc(serial, func(c rune) bool { return c <= ' ' || c > '~' }) {
		return "serial", string(r[len(r)-serialTyped:])
	}
	return "size", sizeWords(size)
}

func confirmed(typed, text string) bool {
	plain := func(s string) string { return strings.ToUpper(strings.Join(strings.Fields(s), "")) }
	return text != "" && plain(typed) == plain(text)
}

// sizeWords is a size as it stands on the box of a disk.
func sizeWords(n int64) string {
	v, unit, steps := float64(n)/1e9, " GB", 1.0
	if math.Round(v) >= 1000 {
		v, unit, steps = float64(n)/1e12, " TB", 100
	}
	return strconv.FormatFloat(math.Round(v*steps)/steps, 'f', -1, 64) + unit
}
