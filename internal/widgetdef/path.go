package widgetdef

import (
	"math"
	"math/big"
	"strconv"
	"strings"
)

const (
	MaxDrawShapes = 16
	MaxDrawChars  = 4096
	MaxDrawWidth  = 32
	maxPathNumber = 10_000
)

// PathCommand is one command of SVG path data: its letter, as written, and its numbers.
type PathCommand struct {
	C byte
	V []float64
}

var pathArity = map[byte]int{'m': 2, 'l': 2, 'h': 1, 'v': 1, 'c': 6, 's': 4, 'q': 4, 't': 2, 'a': 7, 'z': 0}

func pathSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f' || b == ','
}

func lower(b byte) byte {
	if b >= 'A' && b <= 'Z' {
		return b + 'a' - 'A'
	}
	return b
}

func isDigit(b byte) bool { return b >= '0' && b <= '9' }

func pathCommandLetter(d string, i int) bool {
	if i >= len(d) {
		return false
	}
	_, ok := pathArity[lower(d[i])]
	return ok
}

// ParsePath reads SVG path data the way the kit's face/path.ts does; nil for anything the kit would not draw or that is
// over a limit. Numbers are within ±10000 and the first command is a move.
func ParsePath(d string, chars, commands int) []PathCommand {
	if len(d) > chars {
		return nil
	}
	var out []PathCommand
	i := 0
	skip := func() {
		for i < len(d) && pathSpace(d[i]) {
			i++
		}
	}
	flag := func() (float64, bool) {
		skip()
		if i >= len(d) || (d[i] != '0' && d[i] != '1') {
			return 0, false
		}
		i++
		return float64(d[i-1] - '0'), true
	}
	num := func() (float64, bool) {
		skip()
		j := i
		if j < len(d) && (d[j] == '+' || d[j] == '-') {
			j++
		}
		start := j
		for j < len(d) && isDigit(d[j]) {
			j++
		}
		whole := j > start
		if j < len(d) && d[j] == '.' && (whole || (j+1 < len(d) && isDigit(d[j+1]))) {
			j++
			for j < len(d) && isDigit(d[j]) {
				j++
			}
		} else if !whole {
			return 0, false
		}
		if j < len(d) && (d[j] == 'e' || d[j] == 'E') {
			k := j + 1
			if k < len(d) && (d[k] == '+' || d[k] == '-') {
				k++
			}
			if k < len(d) && isDigit(d[k]) {
				for k < len(d) && isDigit(d[k]) {
					k++
				}
				j = k
			}
		}
		v, err := strconv.ParseFloat(d[i:j], 64)
		if err != nil || math.IsInf(v, 0) || math.IsNaN(v) || math.Abs(v) > maxPathNumber {
			return 0, false
		}
		i = j
		return v, true
	}
	skip()
	for i < len(d) {
		letter := d[i]
		low := lower(letter)
		n, ok := pathArity[low]
		if !ok || (len(out) == 0 && low != 'm') {
			return nil
		}
		i++
		for first := true; ; first = false {
			v := make([]float64, 0, n)
			for k := range n {
				var x float64
				var ok bool
				if low == 'a' && (k == 3 || k == 4) {
					x, ok = flag()
				} else {
					x, ok = num()
				}
				if !ok {
					return nil
				}
				v = append(v, x)
			}
			if low == 'a' && (v[0] < 0 || v[1] < 0) {
				return nil
			}
			c := letter
			if !first && low == 'm' {
				c = letter - 'm' + 'l'
			}
			out = append(out, PathCommand{c, v})
			if len(out) > commands {
				return nil
			}
			skip()
			if n == 0 || i >= len(d) || pathCommandLetter(d, i) {
				break
			}
		}
	}
	return out
}

func fixedPath(v float64) string {
	neg := v < 0
	r := new(big.Float).SetPrec(0).SetFloat64(math.Abs(v))
	r.SetPrec(200).Mul(r, big.NewFloat(100))
	n, _ := r.Int(nil)
	if frac := new(big.Float).SetPrec(200).Sub(r, new(big.Float).SetInt(n)); frac.Cmp(big.NewFloat(0.5)) >= 0 {
		n.Add(n, big.NewInt(1))
	}
	x, _ := new(big.Float).SetPrec(200).Quo(new(big.Float).SetInt(n), big.NewFloat(100)).Float64()
	s := strconv.FormatFloat(x, 'f', -1, 64)
	if neg && s != "0" {
		s = "-" + s
	}
	if rest, ok := strings.CutPrefix(s, "0."); ok {
		return "." + rest
	}
	if rest, ok := strings.CutPrefix(s, "-0."); ok {
		return "-." + rest
	}
	return s
}

func formatPath(cmds []PathCommand) string {
	var out strings.Builder
	var prev byte
	last := ""
	for _, cmd := range cmds {
		again := cmd.C == prev && lower(cmd.C) != 'm' && len(cmd.V) > 0
		if !again {
			out.WriteByte(cmd.C)
			last = ""
		}
		for _, x := range cmd.V {
			s := fixedPath(x)
			if last != "" && !strings.HasPrefix(s, "-") && (!strings.HasPrefix(s, ".") || !strings.Contains(last, ".")) {
				out.WriteByte(' ')
			}
			out.WriteString(s)
			last = s
		}
		prev = cmd.C
	}
	return out.String()
}

// CleanPath reads SVG path data the way the kit's face/path.ts does and writes it again with two decimals; ok is
// false for anything the kit would not draw.
func CleanPath(d string) (string, bool) {
	cmds := ParsePath(d, MaxDrawChars, MaxDrawChars/2)
	if len(cmds) == 0 {
		return "", false
	}
	return formatPath(cmds), true
}
