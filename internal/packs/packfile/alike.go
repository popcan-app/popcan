package packfile

import (
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// lookAlikes are letters and signs that look like others in most fonts.
var lookAlikes = map[rune]rune{
	'0': 'o', '1': 'l', '|': 'l', 'I': 'l', 'ı': 'i', '5': 's', '$': 's', '@': 'a', 'ß': 'b', 'ø': 'o', 'đ': 'd', 'ł': 'l', 'ħ': 'h', 'ŧ': 't',
	'а': 'a', 'в': 'b', 'с': 'c', 'ԁ': 'd', 'е': 'e', 'ё': 'e', 'һ': 'h', 'і': 'i', 'ї': 'i', 'ј': 'j', 'к': 'k', 'ӏ': 'l', 'м': 'm', 'н': 'h', 'о': 'o',
	'р': 'p', 'ԛ': 'q', 'г': 'r', 'ѕ': 's', 'т': 't', 'у': 'y', 'ү': 'y', 'х': 'x', 'ѵ': 'v', 'ѡ': 'w', 'ԝ': 'w', 'І': 'l', 'Ӏ': 'l',
	'α': 'a', 'β': 'b', 'γ': 'y', 'ε': 'e', 'η': 'n', 'ι': 'i', 'κ': 'k', 'μ': 'm', 'ν': 'v', 'ο': 'o', 'ρ': 'p', 'ς': 'c', 'σ': 'o', 'τ': 't', 'υ': 'u', 'χ': 'x', 'ω': 'w',
	'Ι': 'l', 'Ν': 'n', 'Η': 'h', 'Ζ': 'z', 'Υ': 'y',
	'ո': 'n', 'օ': 'o', 'ս': 'u', 'հ': 'h', 'ց': 'g', 'զ': 'q', 'ɑ': 'a', 'ɡ': 'g', 'ɩ': 'i', 'ʟ': 'l', 'ᴏ': 'o',
}

func fold(s string) string {
	var out strings.Builder
	for _, c := range norm.NFKD.String(s) {
		if unicode.In(c, unicode.Mn, unicode.Cf) {
			continue
		}
		like, ok := lookAlikes[c]
		if !ok {
			c = unicode.ToLower(c)
			like, ok = lookAlikes[c]
		}
		if ok {
			c = like
		}
		if unicode.IsLetter(c) || unicode.IsDigit(c) {
			out.WriteRune(c)
		}
	}
	return strings.NewReplacer("rn", "m", "vv", "w").Replace(out.String())
}

// Alike says whether people can take one name for the other: the same letters in another case, with other signs between
// them or in letters that look the same.
func Alike(a, b string) bool {
	small, large := [2]string{fold(strings.ToLower(a)), fold(strings.ToLower(b))}, [2]string{fold(a), fold(b)}
	if strings.ContainsAny(a+b, "1|") {
		small[0], small[1] = strings.ReplaceAll(small[0], "i", "l"), strings.ReplaceAll(small[1], "i", "l")
	}
	return small[0] == small[1] || large[0] == large[1]
}

// Near says whether one or two letters make one name into the other. It is worth a look and refuses nothing.
func Near(a, b string) bool {
	x, y := []rune(fold(strings.ToLower(a))), []rune(fold(strings.ToLower(b)))
	allowed := 2
	if min(len(x), len(y)) < 6 {
		allowed = 1
	}
	if max(len(x), len(y)) > 128 || len(x)-len(y) > allowed || len(y)-len(x) > allowed {
		return false
	}
	row := make([]int, len(y)+1)
	for j := range row {
		row[j] = j
	}
	for i, c := range x {
		corner := row[0]
		row[0] = i + 1
		for j, d := range y {
			cost := corner
			if c != d {
				cost++
			}
			corner = row[j+1]
			row[j+1] = min(cost, row[j]+1, corner+1)
		}
	}
	return row[len(y)] <= allowed
}

// Clashes refuses a pack whose name or id people take for that of another pack of the same source.
func Clashes(h Header, others []Header) []Problem {
	var out []Problem
	for _, o := range others {
		if o.ID == h.ID {
			continue
		}
		if Alike(h.ID, o.ID) {
			out = append(out, Problem{File: File, Code: "alike", Text: "The folder looks the same as " + shown(o.ID) + ". Choose another name, or mend that pack."})
		}
		if h.Name != "" && Alike(h.Name, o.Name) {
			out = append(out, Problem{File: File, Code: "alike", Text: "The name looks the same as the one of " + shown(o.ID) + ". Choose another name, or mend that pack."})
		}
	}
	return slices.Compact(out)
}
