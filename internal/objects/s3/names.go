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
	if key == "" || len(key) > MaxKey || key[0] == '/' || strings.Contains(key, "//") || !utf8.ValidString(key) {
		return false
	}
	for part := range strings.SplitSeq(key, "/") {
		if part == "." || part == ".." {
			return false
		}
	}
	return Text(key)
}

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
