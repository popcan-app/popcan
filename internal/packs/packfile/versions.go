package packfile

import (
	"cmp"
	"strconv"
	"strings"
)

// Compare holds a pack against the version before it in the same source. Without one there is nothing to hold it against.
func Compare(before *Pack, after Pack) []Problem {
	if before == nil {
		return nil
	}
	_, r := parse("", after.Files[File])
	r.problems = nil
	version := r.line("version")
	same := Digest(before.Files) == Digest(after.Files)
	switch {
	case same:
		return nil
	case after.Version == before.Version:
		r.refuse(version, "same-version", "The pack changed without a new version. Write version: %d.", before.Version+1)
	case after.Version < before.Version:
		r.refuse(version, "lower-version", "Version %d is there already. Write version: %d.", before.Version, before.Version+1)
	case after.Version > before.Version+1:
		r.refuse(version, "skipped-version", "The version before is %d. Write version: %d.", before.Version, before.Version+1)
	}
	switch {
	case before.Kind() != after.Kind():
		r.refuse(r.line(""), "other-app", "The version before was about something else. Make a new pack.")
	case before.App != nil && before.App.Package != after.App.Package:
		r.refuse(r.line("app.package"), "other-app", "The version before was about %s. Make a new pack.", before.App.Package)
	}
	return r.problems
}

// Fits says whether this Popcan is new enough. One built from the branch main has no number and counts as the newest.
func Fits(h Header, popcan string) bool {
	need, ok := numbers(h.Popcan)
	if !ok {
		return false
	}
	have, ok := numbers(popcan)
	if !ok {
		return true
	}
	for i := range need {
		if c := cmp.Compare(have[i], need[i]); c != 0 {
			return c > 0
		}
	}
	return true
}

func numbers(version string) (n [3]int, ok bool) {
	version, _, _ = strings.Cut(strings.TrimPrefix(version, "v"), "-")
	if !versionForm.MatchString(version) {
		return n, false
	}
	for i, s := range strings.Split(version, ".") {
		n[i], _ = strconv.Atoi(s)
	}
	return n, true
}
