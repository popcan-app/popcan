package takes

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/traffic/sketch"
)

const (
	KindSecret  = "secret"
	KindMail    = "mail"
	KindNumber  = "number"
	KindPattern = "pattern"
	// KindGiven is a first name. Many are ordinary words too, so it is found as a name is written and told as a contact.
	KindGiven = "given"

	minPrivate = 3
	phoneEnd   = 8
)

var (
	atHome   = regexp.MustCompile(`\b0[1-9]\d{1,3}[ /-]\d{5,8}\b`)
	inView   = regexp.MustCompile(`:id/\w*?(\d{10,15})\b`)
	cardText = regexp.MustCompile(`\d(?:[ -]?\d){12,18}`)

	examplesOfNumbers = []string{
		"4111111111111111", "4242424242424242", "5555555555554444", "378282246310005", "4000056655665556",
		"DE89370400440532013000", "GB82WEST12345698765432", "FR1420041010050500013M02606", "NL91ABNA0417164300", "ES9121000418450200051332",
	}
	examplesOfHosts = []string{"example.com", "example.org", "example.net", "example", "test", "invalid", "localhost"}
	pictures        = []string{".png", ".jpg", ".jpeg", ".webp", ".svg", ".gif"}
)

// reserved says whether an address is one that belongs to nobody.
func reserved(host string) bool {
	host = strings.ToLower(host)
	return slices.ContainsFunc(examplesOfHosts, func(e string) bool { return host == e || strings.HasSuffix(host, "."+e) })
}

func invented(number string) bool {
	return slices.Contains(examplesOfNumbers, strings.NewReplacer(" ", "", "-", "").Replace(number))
}

// FindPrivate finds what should not be public: secrets, addresses, numbers of cards, accounts and phones, and whatever is known.
// A phone number (KindPattern) may be one of a shop, so a person decides about it.
func FindPrivate(files map[string]string, known []Private) []Find {
	out := []Find{}
	for _, file := range sortedNames(files) {
		text := jsUnicode.ReplaceAllStringFunc(files[file], unescape)
		for _, s := range sketch.FindSecrets(text, "") {
			if standIn(s.Value) {
				continue
			}
			out = append(out, Find{File: file, Line: s.Line, Kind: KindSecret, Text: s.Kind, Secret: true})
		}
		here := near(text, known)
		n := 0
		for line := range strings.Lines(text) {
			n++
			add := func(kind, text string) { out = append(out, Find{File: file, Line: n, Kind: kind, Text: text}) }
			for _, m := range mail.FindAllString(line, -1) {
				host := m[strings.LastIndexByte(m, '@')+1:]
				if !reserved(host) && !slices.ContainsFunc(pictures, func(p string) bool { return strings.HasSuffix(strings.ToLower(host), p) }) {
					add(KindMail, m)
				}
			}
			for _, at := range cardText.FindAllStringIndex(line, -1) {
				m := line[at[0]:at[1]]
				d := digitsOf(m)
				if cardNumber(d) && !invented(m) && stands(line, at[0], at[1]) && !strings.HasSuffix(line[:at[0]], ".") {
					add(KindNumber, m)
				}
			}
			for _, m := range accountN.FindAllString(line, -1) {
				if account(m) && !strings.HasPrefix(m, noCountry) && !invented(m) {
					add(KindNumber, m)
				}
			}
			for _, m := range abroad.FindAllString(line, -1) {
				if d := digitsOf(m); !strings.HasPrefix(d, unusedCountry) && !strings.Contains(d, "55501") && len(d) <= 15 {
					add(KindPattern, m)
				}
			}
			for _, at := range atHome.FindAllStringIndex(line, -1) {
				if m := line[at[0]:at[1]]; (at[0] == 0 || !strings.ContainsRune("-./", rune(line[at[0]-1]))) && !strings.HasPrefix(m, "0"+unusedCountry) && !strings.Contains(digitsOf(m), "55501") {
					add(KindPattern, m)
				}
			}
			for _, m := range inView.FindAllStringSubmatch(line, -1) {
				if !strings.HasPrefix(m[1], unusedCountry) {
					add(KindPattern, m[1])
				}
			}
			var names [][2]int
			for _, p := range here {
				if at := Places(line, p.Text); p.Kind != KindGiven && len(at) > 0 {
					names = append(names, at...)
					add(cmp.Or(p.Kind, "contact"), p.Text)
				}
			}
			for _, p := range here {
				if p.Kind == KindGiven && slices.ContainsFunc(NamePlaces(line, p.Text), func(at [2]int) bool {
					return !slices.ContainsFunc(names, func(n [2]int) bool { return n[0] <= at[0] && at[1] <= n[1] })
				}) {
					add("contact", p.Text)
				}
			}
		}
	}
	return out
}

// standIn says whether a token was made by Cleaner: its readable parts begin as no real one does, and the others have few signs.
func standIn(token string) bool {
	made := false
	for part := range strings.SplitSeq(token, ".") {
		if b, _, ok := decoded(part); ok && strings.HasPrefix(string(b), "{ ") {
			made = true
		} else if len(sketch.FindSecrets(`secret = "`+part+`"`, "")) > 0 {
			return false
		}
	}
	return made
}

// Places finds a known text as whole words, and a known number however it is written.
func Places(text, known string) [][2]int {
	known = strings.TrimSpace(known)
	if len([]rune(known)) < minPrivate {
		return nil
	}
	var out [][2]int
	low, want := fold(text), fold(known)
	for at := 0; ; {
		i := strings.Index(low[at:], want)
		if i < 0 {
			break
		}
		from, to := at+i, at+i+len(want)
		if at = from + 1; stands(low, from, to) {
			out, at = append(out, [2]int{from, to}), to
		}
	}
	end := numberEnd(known)
	if len(out) > 0 || end == "" {
		return out
	}
	for _, m := range digitRun.FindAllStringIndex(text, -1) {
		if strings.HasSuffix(digitsOf(text[m[0]:m[1]]), end) {
			if m[0] > 0 && text[m[0]-1] == '+' {
				m[0]--
			}
			out = append(out, [2]int{m[0], m[1]})
		}
	}
	return out
}

// NamePlaces are the places of a first name with a capital, or in capitals alone.
func NamePlaces(text, name string) [][2]int {
	name = strings.TrimSpace(name)
	first, n := utf8.DecodeRuneInString(name)
	written, loud := string(unicode.ToUpper(first))+name[n:], strings.ToUpper(name)
	return slices.DeleteFunc(Places(text, name), func(at [2]int) bool {
		s := text[at[0]:at[1]]
		return s != written && s != loud
	})
}

// numberEnd is what two ways to write one phone number have in common, empty for what is no number.
func numberEnd(text string) string {
	digits := digitsOf(text)
	if len(digits) < phoneEnd || strings.Trim(text, "0123456789 +-()./") != "" {
		return ""
	}
	return digits[len(digits)-phoneEnd:]
}

// near leaves out what a file certainly does not hold: there may be thousands of contacts.
func near(text string, known []Private) []Private {
	low, digits := fold(text), digitsOf(text)
	var out []Private
	for _, p := range known {
		end := numberEnd(strings.TrimSpace(p.Text))
		if strings.Contains(low, fold(strings.TrimSpace(p.Text))) || end != "" && strings.Contains(digits, end) {
			out = append(out, p)
		}
	}
	return out
}

func sortedNames(files map[string]string) []string {
	out := make([]string, 0, len(files))
	for f := range files {
		out = append(out, f)
	}
	slices.Sort(out)
	return out
}
