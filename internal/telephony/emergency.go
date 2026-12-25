package telephony

import (
	"slices"
	"strings"
)

// emergency are the emergency numbers of all countries, because Popcan does not know where its owner is right now.
var emergency = strings.Fields(`
	01 02 03 04 15 17 18 000 061 062 066 080 085 088 091 092
	100 101 102 103 104 105 106 107 108 110 111 112 113 114 115 116 117 118 119 120 122 123 124 125 126 127 128 129
	130 131 132 133 140 144 150 155 156 158 160 161 166 177 190 191 192 193 194 195 196 197 198 199
	911 990 991 992 993 994 995 996 997 998 999
	1122 1669 10111 10177`)

// everywhere are the emergency numbers that phones know in every country.
var everywhere = []string{"112", "911", "999"}

// twoDigits are the country codes of two digits; 1 and 7 have one, every other code three.
var twoDigits = strings.Fields(`20 27 30 31 32 33 34 36 39 40 41 43 44 45 46 47 48 49 51 52 53 54 55 56 57 58
	60 61 62 63 64 65 66 81 82 84 86 90 91 92 93 94 95 98`)

// CodeParts are the numbers between the stars and hashes of a code.
func CodeParts(n string) []string {
	return strings.FieldsFunc(n, func(r rune) bool { return r == '*' || r == '#' })
}

// IsEmergency says whether a number as it was typed reaches an emergency service. It looks behind
// everything that can stand in front of a number: codes that hide the caller, a digit for an outside line and the code
// of a country. On the owner's own server 1002 and 802 are extensions, so there an 8 or 9 in front hides no number of
// two digits, and a 1 or 7 only the numbers known everywhere.
func IsEmergency(n string, own bool) bool { return isEmergency(n, 0, own) }

func isEmergency(n string, depth int, own bool) bool {
	bare := strings.TrimRight(n, "*#")
	if slices.Contains(emergency, strings.TrimPrefix(bare, "+")) {
		return true
	}
	if len(bare) < 3 || depth > 5 {
		return false
	}
	var rest []string
	cut := func(prefix string) {
		if r, ok := strings.CutPrefix(bare, prefix); ok {
			rest = append(rest, r)
		}
	}
	if parts := CodeParts(bare); strings.ContainsAny(bare, "*#") {
		rest = parts
		if first := parts[0]; bare[0] == '*' || bare[0] == '#' {
			for i := 1; i < len(first) && i <= 4; i++ {
				if first[i] == '+' || i > 1 {
					rest = append(rest, first[i:])
				}
			}
		}
	}
	for _, p := range []string{"0", "141", "1470", "1831", "1832"} {
		cut(p)
	}
	if !own || bare == "8000" || bare == "9000" || len(strings.TrimLeft(bare[1:], "0")) > 2 {
		cut("8")
		cut("9")
	}
	for _, p := range []string{"+", "00", "011"} {
		if r, ok := strings.CutPrefix(bare, p); ok {
			if c := CountryOf(r, true); c != "" {
				rest = append(rest, r[len(c):])
			}
		}
	}
	if len(bare) <= 8 {
		if c := CountryOf(bare, true); (c == "1" || c == "7") && (!own || slices.Contains(everywhere, bare[1:])) {
			rest = append(rest, bare[1:])
		}
	}
	return slices.ContainsFunc(rest, func(r string) bool { return isEmergency(r, depth+1, own) })
}

// CountryOf is the country code digits start with, or nothing when they are not written in full.
func CountryOf(digits string, full bool) string {
	switch {
	case !full || digits == "" || digits[0] < '1' || digits[0] > '9':
		return ""
	case digits[0] == '1' || digits[0] == '7':
		return digits[:1]
	case len(digits) >= 2 && slices.Contains(twoDigits, digits[:2]):
		return digits[:2]
	case len(digits) >= 3:
		return digits[:3]
	}
	return ""
}

// DialKeys leaves of a typed number what a phone can dial.
func DialKeys(typed string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' || r == '+' || r == '*' || r == '#' {
			return r
		}
		return -1
	}, typed)
}
