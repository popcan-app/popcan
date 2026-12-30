package takes

import (
	"fmt"
	"math/big"
	"math/rand/v2"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxTries   = 200
	longToken  = 16
	vowels     = "aeiou"
	consonants = "bdfgklmnprstv"
	letters    = "abcdefghijklmnopqrstuvwxyz"
	hexLetters = "abcdef"
	cyrVowels  = "аеиоу"
	cyrOthers  = "бвгдклмнпрст"
)

// words invents what stands for a word, a number or a token, the same for the same all the time.
type words struct {
	rand  *rand.Rand
	said  *spoken
	of    map[string]string // folded word: stand-in
	taken map[string]bool
	nums  map[string]string
	only  bool // nothing new is invented: what has no stand-in stays
}

func newWords(r *rand.Rand, said *spoken) *words {
	return &words{rand: r, said: said, of: map[string]string{}, taken: map[string]bool{}, nums: map[string]string{}}
}

func pick(r *rand.Rand, of string) rune {
	list := []rune(of)
	return list[r.IntN(len(list))]
}

func (w *words) invent(word string) string {
	var b strings.Builder
	open := w.rand.IntN(2) == 0
	single := utf8.RuneCountInString(word) < 3
	for _, r := range word {
		switch {
		case unicode.IsMark(r):
			b.WriteRune(r)
			continue
		case unicode.Is(unicode.Latin, r) && single:
			b.WriteRune(pick(w.rand, letters))
		case unicode.Is(unicode.Latin, r) && open:
			b.WriteRune(pick(w.rand, vowels))
		case unicode.Is(unicode.Latin, r):
			b.WriteRune(pick(w.rand, consonants))
		case unicode.Is(unicode.Cyrillic, r) && open:
			b.WriteRune(pick(w.rand, cyrVowels))
		case unicode.Is(unicode.Cyrillic, r):
			b.WriteRune(pick(w.rand, cyrOthers))
		default:
			b.WriteRune(sameScript(w.rand, r))
		}
		open = !open
	}
	return b.String()
}

// sameScript is another letter of the script of r.
func sameScript(rnd *rand.Rand, r rune) rune {
	for _, t := range unicode.Scripts {
		if !unicode.Is(t, r) {
			continue
		}
		for range maxTries {
			to := r - 200 + rune(rnd.IntN(401))
			if to != r && to > 0x7f && unicode.Is(t, to) && unicode.IsLetter(to) && !unicode.IsUpper(to) {
				return to
			}
		}
	}
	return 'x'
}

func (w *words) word(word string) string {
	key := strings.ToLower(word)
	to, ok := w.of[key]
	if !ok && w.only {
		return word
	}
	if !ok {
		for try := range maxTries {
			to = w.invent(key)
			if to != key && (try > maxTries/2 || !w.taken[to] && !w.speaks(to)) {
				break
			}
		}
		w.of[key], w.taken[to] = to, true
	}
	return cased(to, word)
}

// speaks says whether an invented word would look to the code like one it asks for.
func (w *words) speaks(word string) bool {
	if months[word].n > 0 || w.said.names[word] {
		return true
	}
	for _, l := range w.said.literals {
		if strings.Contains(word, l) {
			return true
		}
	}
	return false
}

func (w *words) digit() byte { return byte('0' + w.rand.IntN(10)) }

// number is the stand-in of a number: one of as many digits. The last four digits of a long one have their own stand-in, as cards are found by them.
func (w *words) number(digits string) string {
	if to, ok := w.nums[digits]; ok {
		return to
	}
	if w.only {
		return digits
	}
	to := w.another(digits)
	w.nums[digits], w.taken[to] = to, true
	return to
}

// another invents a number of as many digits. One with a check digit gets one again, since code looks at it.
func (w *words) another(digits string) string {
	n, tail := len(digits), ""
	if n >= 8 {
		tail = w.number(digits[n-4:])
	}
	card, goods := n >= 13 && n <= 19 && luhn(digits), slices.Contains([]int{8, 12, 13, 14}, n) && gtin(digits)
	if goods && !card {
		tail = ""
	}
	to := ""
	for range maxTries {
		b := make([]byte, n)
		for i := range b {
			b[i] = w.digit()
		}
		copy(b[n-len(tail):], tail)
		zeros := n - len(strings.TrimLeft(digits, "0"))
		for i := range min(zeros, n-len(tail)) {
			b[i] = '0'
		}
		if zeros < n && b[zeros] == '0' {
			b[zeros] = byte('1' + w.rand.IntN(9))
		}
		if zeros == 1 && n >= 10 && n <= 13 {
			copy(b[1:], unusedCountry)
		}
		if card {
			b[0] = '9'
			checked(b, n-5, luhn)
		} else if goods {
			checked(b, n-1, gtin)
		}
		to = string(b)
		if strings.Trim(digits, "0") == "" {
			break
		}
		if to != digits && strings.Trim(to, "0") != "" && !w.said.numbers[to] && (n < 3 || !w.taken[to]) && !cardNumber(to) {
			break
		}
	}
	return to
}

// checked changes one digit so that a number is right.
func checked(b []byte, at int, right func(string) bool) {
	for d := byte('0'); d <= '9'; d++ {
		if b[at] = d; right(string(b)) {
			return
		}
	}
}

// gtin says whether the last digit of a number of goods is the right one, as under barcodes.
func gtin(digits string) bool {
	n := 0
	for i := range len(digits) {
		d := int(digits[len(digits)-1-i] - '0')
		n += d * (1 + 2*(i%2))
	}
	return n%10 == 0
}

// mixed is for tokens of letters and digits: ids, plates, codes.
func (w *words) mixed(token string) string {
	key := strings.ToLower(token)
	to, ok := w.of[key]
	if !ok && w.only {
		return token
	}
	if !ok {
		from := letters
		if len(key) >= 8 && strings.Trim(key, "0123456789abcdef-") == "" {
			from = hexLetters
		}
		numbers := "0123456789"
		if len(key) >= longToken {
			// So few signs that nobody, and no search for secrets, takes it for a real token.
			from, numbers = "ab", "12"
		}
		for range maxTries {
			to = strings.Map(func(r rune) rune {
				switch {
				case r >= '0' && r <= '9':
					return pick(w.rand, numbers)
				case r >= 'a' && r <= 'z':
					return pick(w.rand, from)
				case unicode.IsLetter(r):
					return sameScript(w.rand, r)
				}
				return r
			}, key)
			if to != key && !w.taken[to] {
				break
			}
		}
		w.of[key], w.taken[to] = to, true
	}
	return cased(to, token)
}

// cardNumber says whether digits could be the number of a real card.
func cardNumber(digits string) bool {
	return len(digits) >= 13 && len(digits) <= 19 && digits[0] >= '2' && digits[0] <= '6' && luhn(digits)
}

func luhn(digits string) bool {
	sum := 0
	for i := range len(digits) {
		d := int(digits[len(digits)-1-i] - '0')
		if i%2 == 1 {
			if d *= 2; d > 9 {
				d -= 9
			}
		}
		sum += d
	}
	return sum%10 == 0
}

// account says whether a text is a valid international account number.
func account(s string) bool {
	n, ok := accountSum(strings.ReplaceAll(s, " ", ""))
	return ok && n == 1
}

func accountSum(s string) (int64, bool) {
	if len(s) < 15 || len(s) > 34 {
		return 0, false
	}
	var b strings.Builder
	for _, r := range s[4:] + s[:4] {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r >= 'A' && r <= 'Z':
			b.WriteString(big.NewInt(int64(r - 'A' + 10)).String())
		default:
			return 0, false
		}
	}
	n, ok := new(big.Int).SetString(b.String(), 10)
	if !ok {
		return 0, false
	}
	return n.Mod(n, big.NewInt(97)).Int64(), true
}

func (w *words) account(s string) string {
	key := "account " + strings.ReplaceAll(s, " ", "")
	plain, ok := w.of[key]
	if !ok && w.only {
		return s
	}
	for !ok {
		plain, ok = strings.Map(func(r rune) rune {
			if r >= '0' && r <= '9' {
				return rune(w.digit())
			}
			return unicode.ToUpper(pick(w.rand, letters))
		}, strings.ReplaceAll(s, " ", "")), true
		plain = noCountry + "00" + plain[4:]
		n, _ := accountSum(plain)
		plain = noCountry + fmt.Sprintf("%02d", 98-n) + plain[4:]
	}
	w.of[key] = plain
	at := 0
	return strings.Map(func(r rune) rune {
		if r == ' ' {
			return r
		}
		at++
		return rune(plain[at-1])
	}, s)
}
