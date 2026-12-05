package msgscan

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

const maxScan = 8192

var codeWords = []string{
	"code", "otp", "pin", "passcode", "password", "verification", "verify", "confirm", "sign in", "sign-in",
	"login", "log in", "one-time", "2fa", "token", "код", "пароль", "kod", "código", "codice", "kode",
}

var lureWords = []string{
	"locked", "suspended", "unusual activity", "verify your", "confirm your", "update your", "prize", "you won",
	"you have won", "claim", "urgent", "refund", "delivery failed", "redelivery", "pay now", "blocked", "expired",
	"reactivate", "gift card", "заблокирован", "выигр", "приз",
}

func Code(text string) string {
	low := lower(text)
	if !containsAny(low, codeWords) {
		return ""
	}
	rs := []rune(low)
	for i := 0; i < len(rs); i++ {
		if !isDigit(rs[i]) {
			continue
		}
		code, end := digitRun(rs, i)
		if i > 0 && (isDigit(rs[i-1]) || isWordy(rs[i-1]) || isMoney(rs[i-1])) {
			i = end
			continue
		}
		if code == "" {
			i = end
			continue
		}
		if end < len(rs) && (isWordy(rs[end]) || rs[end] == '%' || rs[end] == ':' || rs[end] == '/' || rs[end] == ',' && end+1 < len(rs) && isDigit(rs[end+1])) {
			i = end
			continue
		}
		if end < len(rs) && rs[end] == '.' && end+1 < len(rs) && isDigit(rs[end+1]) {
			i = end
			continue
		}
		if year(code) {
			i = end
			continue
		}
		return code
	}
	return ""
}

func digitRun(rs []rune, i int) (string, int) {
	var b strings.Builder
	digits, groups := 0, 1
	j := i
	for j < len(rs) {
		r := rs[j]
		switch {
		case isDigit(r):
			b.WriteRune(r)
			digits++
			j++
		case (r == ' ' || r == '-') && j+1 < len(rs) && isDigit(rs[j+1]) && j > i && isDigit(rs[j-1]) && groups < 3:
			b.WriteRune(' ')
			groups++
			j++
		default:
			return finish(b.String(), digits, j)
		}
		if digits > 8 {
			for j < len(rs) && (isDigit(rs[j]) || rs[j] == ' ' || rs[j] == '-') {
				j++
			}
			return "", j
		}
	}
	return finish(b.String(), digits, j)
}

func finish(s string, digits, end int) (string, int) {
	if digits < 4 || digits > 8 {
		return "", end
	}
	for g := range strings.FieldsSeq(s) {
		if len(g) < 2 {
			return "", end
		}
	}
	return s, end
}

func year(code string) bool {
	if len(code) != 4 {
		return false
	}
	return strings.HasPrefix(code, "19") || strings.HasPrefix(code, "20")
}

func Lure(text string) bool {
	low := lower(text)
	return hasLink(low) && containsAny(low, lureWords)
}

func hasLink(low string) bool {
	if strings.Contains(low, "http://") || strings.Contains(low, "https://") || strings.Contains(low, "www.") {
		return true
	}
	for f := range strings.FieldsSeq(low) {
		f = strings.TrimRight(f, ".,;:!?)")
		dot := strings.IndexByte(f, '.')
		if dot <= 0 || dot == len(f)-1 || strings.ContainsRune(f, '@') {
			continue
		}
		tld := f[dot+1:]
		if k := strings.IndexByte(tld, '/'); k >= 0 {
			tld = tld[:k]
		}
		if k := strings.LastIndexByte(tld, '.'); k >= 0 {
			tld = tld[k+1:]
		}
		if len(tld) >= 2 && allLetters(tld) && allLetters(f[:1]) {
			return true
		}
	}
	return false
}

func lower(text string) string {
	if len(text) > maxScan {
		text = text[:maxScan]
		for !utf8.ValidString(text) {
			text = text[:len(text)-1]
		}
	}
	return strings.ToLower(strings.ToValidUTF8(text, " "))
}

func containsAny(s string, words []string) bool {
	for _, w := range words {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

func allLetters(s string) bool {
	for _, r := range s {
		if !unicode.IsLetter(r) {
			return false
		}
	}
	return s != ""
}

func isDigit(r rune) bool { return r >= '0' && r <= '9' }
func isWordy(r rune) bool { return unicode.IsLetter(r) || r == '_' || r == '+' || r == '#' }
func isMoney(r rune) bool {
	return r == '$' || r == '€' || r == '£' || r == '₽' || r == '¥' || r == '.' || r == ','
}
