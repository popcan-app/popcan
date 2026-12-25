package calls

import (
	"slices"
	"strings"
	"unicode"

	wire "github.com/popcan-app/contracts/calls"

	"github.com/popcan-app/popcan/internal/telephony"
	"github.com/popcan-app/popcan/internal/voice"
)

const maxNumberDigits = 15

// noTrunk are countries whose national numbers have no 0 in front.
var noTrunk = strings.Fields(`30 34 45 47 48 351 352 354 356 357 371 372 420 852 853 65`)

type costly struct{ premium, shared string }

var costlyIn = map[string]costly{
	"1":   {premium: "900"},
	"7":   {premium: "803 809"},
	"27":  {premium: "862", shared: "860 861"},
	"30":  {premium: "90", shared: "801"},
	"31":  {premium: "900 906 909"},
	"32":  {premium: "90", shared: "70 78"},
	"33":  {premium: "89", shared: "81 82"},
	"34":  {premium: "803 806 807 905", shared: "901 902"},
	"36":  {premium: "90 91", shared: "40"},
	"39":  {premium: "89 16 144 166", shared: "84 199 178"},
	"40":  {premium: "90", shared: "801 802 805"},
	"41":  {premium: "900 901 906", shared: "84"},
	"43":  {premium: "900 901 930 931 939", shared: "810 820 821 828"},
	"44":  {premium: "9 70 118", shared: "84 87"},
	"45":  {premium: "90"},
	"46":  {premium: "900 939 944", shared: "77"},
	"47":  {premium: "82"},
	"48":  {premium: "70", shared: "801 804"},
	"49":  {premium: "900 137 118 190", shared: "180 700"},
	"52":  {premium: "900"},
	"54":  {premium: "600 609", shared: "810"},
	"55":  {premium: "900", shared: "300"},
	"61":  {premium: "19", shared: "13"},
	"64":  {premium: "900"},
	"81":  {premium: "990", shared: "570"},
	"90":  {premium: "900 898"},
	"351": {premium: "60 76", shared: "707 708 808 809"},
	"352": {premium: "90"},
	"353": {premium: "15", shared: "818 1890"},
	"358": {premium: "600 700"},
	"359": {premium: "90", shared: "700"},
	"370": {premium: "90"},
	"371": {premium: "90"},
	"372": {premium: "90"},
	"380": {premium: "900"},
	"381": {premium: "90"},
	"385": {premium: "60"},
	"386": {premium: "89 90"},
	"420": {premium: "90", shared: "81 84"},
	"421": {premium: "900", shared: "850"},
	"808": {shared: " "},
	"972": {premium: "19", shared: "1700"},
	"979": {premium: " "},
}

// checkedNumber is a number the owner wants to call: what is dialled, and what has to be asked or refused first.
type checkedNumber struct {
	to     string
	code   wire.ErrorCode
	reason wire.ConfirmReason
}

// waitedNumber reads the number of a caller somebody waits for as that caller will show it, or answers nothing. Nobody
// dials it, so 101 is an extension like any other.
func waitedNumber(typed, line string) string {
	typed = strings.TrimSpace(typed)
	own := extension(line)
	if own && strings.IndexFunc(typed, unicode.IsLetter) >= 0 {
		if voice.ValidToken(typed, 64) {
			return typed
		}
		return ""
	}
	n := telephony.DialKeys(typed)
	digits := strings.TrimPrefix(n, "+")
	switch {
	case !isDigits(digits):
		return ""
	case own:
		if r, ok := strings.CutPrefix(n, "00"); ok && len(r) > 6 {
			n = "+" + r
		}
	case len(digits) > 6:
		n = fullNumber(n, telephony.CountryOf(line[1:], true))
	default:
		n = telephony.Normalize(digits)
	}
	if len(strings.TrimPrefix(n, "+")) > maxNumberDigits {
		return ""
	}
	return n
}

// checkNumber reads a number as it was typed, with the line it is called from for its country.
func checkNumber(typed, line string) checkedNumber {
	n := telephony.DialKeys(typed)
	if telephony.IsEmergency(n, extension(line)) {
		return checkedNumber{code: wire.CodeEmergency}
	}
	digits := len(strings.Trim(n, "+*#"))
	if digits == 0 || strings.LastIndexByte(n, '+') > 0 {
		return checkedNumber{code: wire.CodeInvalid}
	}
	if extension(line) {
		return extensionNumber(n, digits)
	}
	if strings.ContainsAny(n, "*#") || digits <= 6 {
		if len(n) > maxNumberDigits+4 {
			return checkedNumber{code: wire.CodeInvalid}
		}
		return ask(n, wire.ConfirmShort)
	}
	to := fullNumber(n, telephony.CountryOf(strings.TrimPrefix(line, "+"), strings.HasPrefix(line, "+")))
	if len(to) > maxNumberDigits+1 {
		return checkedNumber{code: wire.CodeInvalid}
	}
	if telephony.IsEmergency(to, false) {
		return checkedNumber{code: wire.CodeEmergency}
	}
	return ask(to, costOf(to[1:]))
}

// extensionNumber leaves a number to the dial plan of the server; what is written like a full number is still looked at.
func extensionNumber(n string, digits int) checkedNumber {
	if len(n) > maxNumberDigits+4 {
		return checkedNumber{code: wire.CodeInvalid}
	}
	if digits <= 6 {
		return checkedNumber{to: n}
	}
	for _, part := range telephony.CodeParts(n) {
		if len(part) < 10 && part[0] != '+' && part[0] != '0' {
			continue
		}
		full := strings.TrimPrefix(part, "+")
		for _, p := range []string{"00", "011"} {
			if r, ok := strings.CutPrefix(part, p); ok {
				full = r
			}
		}
		if reason := costOf(full); reason != "" {
			return ask(n, reason)
		}
	}
	return checkedNumber{to: n}
}

func ask(to string, reason wire.ConfirmReason) checkedNumber {
	c := checkedNumber{to: to, reason: reason}
	if reason != "" {
		c.code = wire.CodeConfirm
	}
	return c
}

// fullNumber writes a number with + and its country. Without the line's country it takes the digits as they are.
func fullNumber(n, country string) string {
	if n[0] == '+' {
		return n
	}
	if r, ok := strings.CutPrefix(n, "011"); ok && country == "1" {
		return "+" + r
	}
	if r, ok := strings.CutPrefix(n, "00"); ok {
		return "+" + r
	}
	switch {
	case country == "1" && len(n) == 10, country == "7" && len(n) == 10:
		return "+" + country + n
	case country == "7" && len(n) == 11 && n[0] == '8':
		return "+7" + n[1:]
	case country == "36" && strings.HasPrefix(n, "06"):
		return "+36" + n[2:]
	case country == "39" && (n[0] == '0' || len(n) <= 10):
		return "+39" + n
	case country != "" && country != "1" && n[0] == '0':
		return "+" + country + n[1:]
	case slices.Contains(noTrunk, country) && len(n) <= 10 && (!strings.HasPrefix(n, country) || len(n) <= 9):
		return "+" + country + n
	}
	return "+" + n
}

func costOf(digits string) wire.ConfirmReason {
	country := telephony.CountryOf(digits, true)
	switch country {
	case "":
		return ""
	case "870", "881", "882", "883":
		return wire.ConfirmSatellite
	}
	national := digits[len(country):]
	if country == "1" && len(national) == 10 && national[3:6] == "976" {
		return wire.ConfirmPremium
	}
	starts := func(list string) bool {
		if list == " " {
			return true
		}
		return slices.ContainsFunc(strings.Fields(list), func(p string) bool {
			return strings.HasPrefix(strings.TrimPrefix(national, "0"), p)
		})
	}
	switch c := costlyIn[country]; {
	case starts(c.premium):
		return wire.ConfirmPremium
	case starts(c.shared):
		return wire.ConfirmShared
	}
	return ""
}
