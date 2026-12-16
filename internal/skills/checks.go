package skills

import (
	"maps"
	"slices"
	"strconv"

	"github.com/popcan-app/popcan/internal/scripthost"
)

// Weakened lists the checkpoints and asserts of before that after removes or makes weaker.
// A checkpoint may change its ui selector and hint (they locate, not judge) but keeps every other
// condition as written, never turns soft and never waits longer; an assert keeps its condition.
func Weakened(before, after []scripthost.Check) []string {
	notCheck := func(c scripthost.Check) bool { return c.Kind == scripthost.CheckApp || c.Kind == scripthost.CheckUses }
	before = slices.DeleteFunc(slices.Clone(before), notCheck)
	after = slices.DeleteFunc(slices.Clone(after), notCheck)
	used := make([]bool, len(after))
	var out []string
	for _, b := range before {
		i := -1
		for j, a := range after {
			if !used[j] && family(a) == family(b) && a.Name == b.Name && !weaker(b, a) {
				i = j
				break
			}
		}
		if i < 0 {
			out = append(out, family(b)+" "+strconv.Quote(b.Name)+" is removed or weaker")
			continue
		}
		used[i] = true
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func family(c scripthost.Check) string {
	if c.Kind == scripthost.CheckAssert {
		return scripthost.CheckAssert
	}
	return scripthost.CheckHard
}

func weaker(before, after scripthost.Check) bool {
	if before.Kind == scripthost.CheckHard && after.Kind != scripthost.CheckHard {
		return true
	}
	for _, k := range slices.Sorted(maps.Keys(before.Args)) {
		b, a := before.Args[k], after.Args[k]
		_, kept := after.Args[k]
		switch {
		case k == "device" && !kept && before.Kind != scripthost.CheckAssert: // no longer read: there is one phone
		case !kept:
			return true
		case k == "hint":
		case k == "ui" && before.Kind != scripthost.CheckAssert:
			if a == "" || a == "{}" {
				return true
			}
		case k == "timeoutMs":
			bn, berr := strconv.ParseFloat(b, 64)
			an, aerr := strconv.ParseFloat(a, 64)
			if berr != nil || aerr != nil {
				if a != b {
					return true
				}
			} else if an > bn {
				return true
			}
		default:
			if a != b {
				return true
			}
		}
	}
	if _, ok := after.Args["timeoutMs"]; ok {
		if _, had := before.Args["timeoutMs"]; !had && before.Kind != scripthost.CheckAssert {
			return true
		}
	}
	return false
}
