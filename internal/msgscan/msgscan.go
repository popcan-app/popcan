package msgscan

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

const maxScan = 8192

var lureWords = []string{
	"locked", "suspended", "unusual activity", "verify your", "confirm your", "update your", "prize", "you won",
	"you have won", "claim", "urgent", "refund", "delivery failed", "redelivery", "pay now", "blocked", "expired",
	"reactivate", "gift card", "заблокирован", "выигр", "приз",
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
