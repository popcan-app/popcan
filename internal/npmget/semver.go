package npmget

import (
	"errors"
	"strconv"
	"strings"
)

const (
	maxVersion     = 256
	maxRange       = 256
	maxRangeSets   = 16
	maxComparators = 32
)

var (
	errVersion = errors.New("npmget: not an exact version")
	errRange   = errors.New("npmget: not a version range")
)

// Version is a semantic version as npm reads it, without build metadata in comparisons.
type Version struct {
	Major, Minor, Patch uint64
	Pre                 []string
	text                string
}

func (v Version) String() string { return v.text }

// ParseVersion reads an exact version: three numbers without leading zeros, an optional prerelease and build.
func ParseVersion(s string) (Version, error) {
	if s == "" || len(s) > maxVersion {
		return Version{}, errVersion
	}
	core, build, hasBuild := strings.Cut(s, "+")
	if hasBuild && !validIdents(build, false) {
		return Version{}, errVersion
	}
	core, pre, hasPre := strings.Cut(core, "-")
	nums := strings.Split(core, ".")
	if len(nums) != 3 {
		return Version{}, errVersion
	}
	var n [3]uint64
	for i, p := range nums {
		x, ok := number(p)
		if !ok {
			return Version{}, errVersion
		}
		n[i] = x
	}
	v := Version{Major: n[0], Minor: n[1], Patch: n[2], text: s}
	if hasPre {
		if !validIdents(pre, true) {
			return Version{}, errVersion
		}
		v.Pre = strings.Split(pre, ".")
	}
	return v, nil
}

func number(s string) (uint64, bool) {
	if s == "" || len(s) > 16 || len(s) > 1 && s[0] == '0' {
		return 0, false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, false
		}
	}
	x, err := strconv.ParseUint(s, 10, 64)
	return x, err == nil
}

func validIdents(s string, pre bool) bool {
	if s == "" {
		return false
	}
	for id := range strings.SplitSeq(s, ".") {
		if id == "" {
			return false
		}
		digits := true
		for _, c := range id {
			switch {
			case c >= '0' && c <= '9':
			case c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '-':
				digits = false
			default:
				return false
			}
		}
		if pre && digits && len(id) > 1 && id[0] == '0' {
			return false
		}
	}
	return true
}

// Compare orders versions by semver precedence.
func (v Version) Compare(o Version) int {
	for _, d := range [3][2]uint64{{v.Major, o.Major}, {v.Minor, o.Minor}, {v.Patch, o.Patch}} {
		if d[0] != d[1] {
			if d[0] < d[1] {
				return -1
			}
			return 1
		}
	}
	switch {
	case len(v.Pre) == 0 && len(o.Pre) == 0:
		return 0
	case len(v.Pre) == 0:
		return 1
	case len(o.Pre) == 0:
		return -1
	}
	for i := 0; i < len(v.Pre) && i < len(o.Pre); i++ {
		if c := compareIdent(v.Pre[i], o.Pre[i]); c != 0 {
			return c
		}
	}
	switch {
	case len(v.Pre) < len(o.Pre):
		return -1
	case len(v.Pre) > len(o.Pre):
		return 1
	}
	return 0
}

func compareIdent(a, b string) int {
	an, aNum := number(a)
	bn, bNum := number(b)
	switch {
	case aNum && bNum:
		if an == bn {
			return 0
		}
		if an < bn {
			return -1
		}
		return 1
	case aNum:
		return -1
	case bNum:
		return 1
	}
	return strings.Compare(a, b)
}

func (v Version) sameCore(o Version) bool {
	return v.Major == o.Major && v.Minor == o.Minor && v.Patch == o.Patch
}

type comparator struct {
	op string
	v  Version
}

func (c comparator) test(v Version) bool {
	d := v.Compare(c.v)
	switch c.op {
	case ">":
		return d > 0
	case ">=":
		return d >= 0
	case "<":
		return d < 0
	case "<=":
		return d <= 0
	}
	return d == 0
}

// Range is a set of npm version ranges joined by ||.
type Range struct {
	sets [][]comparator
}

// ParseRange reads what package.json files write for a dependency from the registry: comparators, x-ranges,
// tilde, caret and hyphen ranges joined by ||. Tags, URLs, paths and aliases are not ranges.
func ParseRange(s string) (Range, error) {
	if len(s) > maxRange {
		return Range{}, errRange
	}
	var r Range
	n := 0
	for part := range strings.SplitSeq(s, "||") {
		set, err := parseSet(strings.TrimSpace(part))
		if err != nil {
			return Range{}, err
		}
		n += len(set)
		r.sets = append(r.sets, set)
		if len(r.sets) > maxRangeSets || n > maxComparators {
			return Range{}, errRange
		}
	}
	return r, nil
}

// Satisfies says whether v is in the range. A prerelease is in it only when a comparator of the same set names a
// prerelease of the same major, minor and patch.
func (r Range) Satisfies(v Version) bool {
	for _, set := range r.sets {
		if setHolds(set, v) {
			return true
		}
	}
	return false
}

func setHolds(set []comparator, v Version) bool {
	for _, c := range set {
		if !c.test(v) {
			return false
		}
	}
	if len(v.Pre) == 0 {
		return true
	}
	for _, c := range set {
		if len(c.v.Pre) > 0 && c.v.sameCore(v) {
			return true
		}
	}
	return false
}

type partial struct {
	n   [3]uint64
	set int
	pre []string
}

func (p partial) version(pre ...string) Version {
	v := Version{Major: p.n[0], Minor: p.n[1], Patch: p.n[2], Pre: pre}
	if len(pre) == 0 && p.set == 3 {
		v.Pre = p.pre
	}
	v.text = strconv.FormatUint(v.Major, 10) + "." + strconv.FormatUint(v.Minor, 10) + "." + strconv.FormatUint(v.Patch, 10)
	if len(v.Pre) > 0 {
		v.text += "-" + strings.Join(v.Pre, ".")
	}
	return v
}

func (p partial) next(i int) (partial, bool) {
	q := partial{set: 3}
	copy(q.n[:i+1], p.n[:i+1])
	if q.n[i] == 1<<63 {
		return partial{}, false
	}
	q.n[i]++
	return q, true
}

func parsePartial(s string) (partial, error) {
	s = strings.TrimPrefix(strings.TrimPrefix(s, "="), "v")
	if s == "" {
		return partial{}, nil
	}
	core, _, _ := strings.Cut(s, "+")
	core, pre, hasPre := strings.Cut(core, "-")
	var p partial
	parts := strings.Split(core, ".")
	if len(parts) > 3 {
		return partial{}, errRange
	}
	for i, part := range parts {
		if part == "x" || part == "X" || part == "*" {
			break
		}
		x, ok := number(part)
		if !ok {
			return partial{}, errRange
		}
		p.n[i] = x
		p.set = i + 1
	}
	for _, part := range parts[p.set:] {
		if part != "x" && part != "X" && part != "*" {
			return partial{}, errRange
		}
	}
	if hasPre {
		if p.set != 3 || !validIdents(pre, false) {
			return partial{}, errRange
		}
		p.pre = strings.Split(pre, ".")
	}
	return p, nil
}

func parseSet(s string) ([]comparator, error) {
	if s == "" || s == "*" || s == "x" || s == "X" {
		return []comparator{{op: ">=", v: partial{}.version()}}, nil
	}
	fields := strings.Fields(s)
	if len(fields) == 3 && fields[1] == "-" {
		return hyphen(fields[0], fields[2])
	}
	var out []comparator
	for i := 0; i < len(fields); i++ {
		f := fields[i]
		if isOp(f) && i+1 < len(fields) {
			i++
			f += fields[i]
		}
		cs, err := simple(f)
		if err != nil {
			return nil, err
		}
		out = append(out, cs...)
		if len(out) > maxComparators {
			return nil, errRange
		}
	}
	return out, nil
}

func isOp(s string) bool {
	switch s {
	case ">", ">=", "<", "<=", "=", "~", "~>", "^":
		return true
	}
	return false
}

func hyphen(a, b string) ([]comparator, error) {
	lo, err := parsePartial(a)
	if err != nil {
		return nil, err
	}
	hi, err := parsePartial(b)
	if err != nil {
		return nil, err
	}
	out := []comparator{{op: ">=", v: lo.version()}}
	switch hi.set {
	case 0:
	case 3:
		out = append(out, comparator{op: "<=", v: hi.version()})
	default:
		up, ok := hi.next(hi.set - 1)
		if !ok {
			return nil, errRange
		}
		out = append(out, comparator{op: "<", v: up.version("0")})
	}
	return out, nil
}

func simple(s string) ([]comparator, error) {
	op := ""
	for _, o := range []string{">=", "<=", "~>", ">", "<", "=", "~", "^"} {
		if strings.HasPrefix(s, o) {
			op, s = o, s[len(o):]
			break
		}
	}
	p, err := parsePartial(s)
	if err != nil {
		return nil, err
	}
	switch op {
	case "~", "~>":
		return tilde(p)
	case "^":
		return caret(p)
	case "", "=":
		return xrange(p)
	}
	return primitive(op, p)
}

func bounded(lo partial, hi partial, ok bool) ([]comparator, error) {
	if !ok {
		return nil, errRange
	}
	return []comparator{{op: ">=", v: lo.version()}, {op: "<", v: hi.version("0")}}, nil
}

func xrange(p partial) ([]comparator, error) {
	switch p.set {
	case 0:
		return []comparator{{op: ">=", v: partial{}.version()}}, nil
	case 3:
		return []comparator{{op: "=", v: p.version()}}, nil
	}
	hi, ok := p.next(p.set - 1)
	return bounded(p, hi, ok)
}

func tilde(p partial) ([]comparator, error) {
	switch p.set {
	case 0:
		return xrange(p)
	case 1:
		hi, ok := p.next(0)
		return bounded(p, hi, ok)
	}
	hi, ok := p.next(1)
	return bounded(p, hi, ok)
}

func caret(p partial) ([]comparator, error) {
	switch {
	case p.set == 0:
		return xrange(p)
	case p.n[0] != 0 || p.set == 1:
		hi, ok := p.next(0)
		return bounded(p, hi, ok)
	case p.n[1] != 0 || p.set == 2:
		hi, ok := p.next(1)
		return bounded(p, hi, ok)
	}
	hi, ok := p.next(2)
	return bounded(p, hi, ok)
}

func primitive(op string, p partial) ([]comparator, error) {
	if p.set == 3 {
		return []comparator{{op: op, v: p.version()}}, nil
	}
	if p.set == 0 {
		if op == ">=" || op == "<=" {
			return []comparator{{op: ">=", v: partial{}.version()}}, nil
		}
		return []comparator{{op: "<", v: partial{}.version("0")}}, nil
	}
	up, ok := p.next(p.set - 1)
	if !ok {
		return nil, errRange
	}
	switch op {
	case ">":
		return []comparator{{op: ">=", v: up.version()}}, nil
	case ">=":
		return []comparator{{op: ">=", v: p.version()}}, nil
	case "<":
		return []comparator{{op: "<", v: p.version("0")}}, nil
	}
	return []comparator{{op: "<", v: up.version("0")}}, nil
}
