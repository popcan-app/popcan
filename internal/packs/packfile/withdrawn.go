package packfile

import (
	"reflect"
	"slices"
	"strconv"
)

// MaxWithdrawn is the size of withdrawn.yaml.
const MaxWithdrawn = 256 << 10

// ReadWithdrawn reads the list of versions a source took back. A list with a problem is no list: whoever reads it keeps
// the last good one.
func ReadWithdrawn(text []byte) ([]Withdrawal, []Problem) {
	r := &reading{file: WithdrawnFile, rules: withdrawnRules, lines: map[string]int{}}
	root := r.tree(text, MaxWithdrawn)
	if root == nil {
		return nil, r.problems
	}
	out := []Withdrawal{}
	r.take(root, reflect.ValueOf(&out).Elem(), "", "")
	for i, w := range out {
		path := "[" + strconv.Itoa(i) + "]"
		r.day(path+".on", w.On)
		for j, v := range w.Versions {
			if v > 0 && slices.Contains(w.Versions[:j], v) {
				r.refuse(r.line(path+".versions"), "twice", "Version %d is there already.", v)
			}
		}
	}
	if len(r.problems) > 0 {
		return nil, r.problems
	}
	return out, nil
}

// Withdrawn says whether a list takes back this version of a pack, and why.
func Withdrawn(list []Withdrawal, pack string, version int) (Withdrawal, bool) {
	i := slices.IndexFunc(list, func(w Withdrawal) bool { return w.Pack == pack && slices.Contains(w.Versions, version) })
	if i < 0 {
		return Withdrawal{}, false
	}
	return list[i], true
}
