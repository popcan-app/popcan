package s3

import (
	"strings"
	"unicode/utf8"
)

// MaxKey is how long the name of a file may be, in bytes.
const MaxKey = 1024

// Name says whether a file may be called key. Names that a storage on a disk could read as another path are refused for
// every storage, and so is what a list in XML cannot say.
func Name(key string) bool {
	if key == "" || len(key) > MaxKey || !utf8.ValidString(key) || Dots(key) {
		return false
	}
	path := slashes(key)
	return path[0] != '/' && !strings.Contains(path, "//") && Text(key)
}

// Dots says whether a whole part of the path is "." or "..".
func Dots(path string) bool {
	for part := range strings.SplitSeq(slashes(path), "/") {
		if part == "." || part == ".." {
			return true
		}
	}
	return false
}

// slashes reads a name like SeaweedFS does, which keeps "a\b" as "a/b".
func slashes(name string) string { return strings.ReplaceAll(name, `\`, "/") }

// Text says whether XML can carry it.
func Text(s string) bool {
	for _, r := range s {
		if r < 0x20 && r != '\t' && r != '\n' && r != '\r' || r == 0xFFFE || r == 0xFFFF || r == utf8.RuneError {
			return false
		}
	}
	return true
}

// Bucket says whether a bucket may be called name: one part of a path that means nothing else.
func Bucket(name string) bool {
	if len(name) < 3 || len(name) > 63 {
		return false
	}
	for i := range len(name) {
		c := name[i]
		switch {
		case 'a' <= c && c <= 'z', '0' <= c && c <= '9':
		case (c == '-' || c == '.') && i > 0 && i < len(name)-1:
		default:
			return false
		}
	}
	return !strings.Contains(name, "..")
}
