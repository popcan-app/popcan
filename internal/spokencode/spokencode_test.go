package spokencode

import (
	"math"
	"strings"
	"testing"
	"time"
)

// In said, "/" is a pause of 700 ms, "//" one of 2 s and "word?" a word heard badly.
func said(line string) []Word {
	var out []Word
	at := time.Duration(0)
	for text := range strings.FieldsSeq(line) {
		switch text {
		case "/":
			at += 700 * time.Millisecond
			continue
		case "//":
			at += 2 * time.Second
			continue
		}
		w := Word{Text: strings.TrimSuffix(text, "?"), Start: at, End: at + 300*time.Millisecond, Confidence: 1}
		if strings.HasSuffix(text, "?") {
			w.Confidence = 0.3
		}
		out = append(out, w)
		at = w.End + 50*time.Millisecond
	}
	return out
}

func TestRead(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		lang, said string
		want       int
		code       string
		times      int
		sure       bool
	}{
		"digits":                   {"en", "your code is four eight two one one three goodbye", 6, "482113", 1, false},
		"said twice":               {"en", "your code is four eight two one one three again four eight two one one three", 6, "482113", 2, true},
		"length not known":         {"en", "code four eight two one one three again four eight two one one three", 0, "482113", 2, false},
		"double and oh":            {"en", "double three oh seven again double three oh seven", 4, "3307", 2, true},
		"triple":                   {"en", "triple nine one two three", 6, "999123", 1, false},
		"two sevens":               {"en", "four two sevens one", 4, "4771", 1, false},
		"numerals":                 {"en", "Your code is 482-113. Again, 4, 8, 2, 1, 1, 3.", 6, "482113", 2, true},
		"numerals as a list":       {"en", "4,8,2,1 again 4.8.2.1.", 4, "4821", 2, true},
		"numerals as an amount":    {"en", "8.199 again 8.199", 4, "8199", 2, false},
		"ten or one zero":          {"en", "7 9 8 10 1 again 7 9 8 10 1", 6, "798101", 2, false},
		"two zeros or two, zero":   {"es", "siete cuatro dos ceros repito siete cuatro dos ceros", 4, "7400", 2, false},
		"a model in a loop":        {"en", strings.Repeat("one two one three again ", 5), 4, "1213", 5, false},
		"double before a numeral":  {"en", "double 3 0 7", 4, "3307", 1, false},
		"groups":                   {"en", "four eight two / one one three", 6, "482113", 1, false},
		"long pause inside":        {"en", "four eight two // one one three", 6, "482113", 1, false},
		"long pause, no length":    {"en", "four eight two one // four eight two one", 0, "4821", 2, false},
		"repeated without a word":  {"en", "four eight two one / four eight two one", 4, "4821", 2, true},
		"a code that repeats":      {"en", "one two one two one two one two", 8, "12121212", 1, false},
		"two different codes":      {"en", "four eight two one again four eight two seven", 4, "4827", 1, false},
		"two against one":          {"en", "four eight two one sorry four eight two seven again four eight two seven", 4, "4827", 2, false},
		"other length beside it":   {"en", "four eight two one again four eight two one call five five five zero one", 4, "4821", 2, false},
		"one digit missing":        {"en", "four eight two one three again four eight two one one three", 6, "482113", 1, false},
		"heard badly once":         {"en", "four eight two? one again four eight two one", 4, "4821", 2, false},
		"heard badly of three":     {"en", "four eight two? one again four eight two one again four eight two one", 4, "4821", 3, true},
		"tens are not guessed":     {"en", "forty eight two one one three again forty eight two one one three", 5, "82113", 2, false},
		"tens at the end":          {"en", "one two three four fifty", 4, "1234", 1, false},
		"double at the end":        {"en", "four eight two one again four eight two one double", 4, "4821", 2, false},
		"hundred and four":         {"en", "hundred and four eight two one again hundred and four eight two one", 4, "4821", 2, false},
		"double before the rest":   {"en", "double 10287 again double 10287", 6, "110287", 2, true},
		"double before a group":    {"en", "double 33 77 again double 33 77", 5, "33377", 2, false},
		"groups across a pause":    {"en", "7 9 // 10 11 again 7 9 // 10 11", 6, "791011", 2, false},
		"one in a sentence":        {"en", "one moment your code is four eight two one", 4, "4821", 1, false},
		"unknown word inside":      {"en", "four eight [unk] two one again four eight [unk] two one", 4, "", 0, false},
		"a phone number":           {"en", "zero one two three four five six seven eight nine zero one", 6, "", 0, false},
		"nothing":                  {"en", "please hold the line", 6, "", 0, false},
		"double before a stranger": {"en", "double please four eight two one", 4, "4821", 1, false},
		"length out of range":      {"en", "four eight two one again four eight two one", 2, "4821", 2, false},
		"best guess":               {"en", "four eight two one one", 6, "48211", 1, false},

		"German":              {"de", "Ihr Code lautet vier, acht, zwo, eins, eins, drei. Ich wiederhole: vier acht zwei eins eins drei", 6, "482113", 2, true},
		"German article":      {"de", "ein Code null fünf neun sieben", 4, "0597", 1, false},
		"German double":       {"de", "doppel drei null sieben", 4, "3307", 1, false},
		"German zeros":        {"de", "sechs zwei Nullen eins", 4, "6001", 1, false},
		"German tens":         {"de", "vier achtundvierzig eins zwei drei fünf", 4, "1235", 1, false},
		"Spanish":             {"es", "su código es cero uno dos tres repito cero uno dos tres", 4, "0123", 2, true},
		"Spanish un":          {"es", "un código nueve ocho siete seis cinco cuatro", 6, "987654", 1, false},
		"Spanish double":      {"es", "doble cinco cuatro dos", 4, "5542", 1, false},
		"Spanish tens":        {"es", "veintidós cuatro cinco seis siete", 4, "4567", 1, false},
		"Spanish tens with y": {"es", "treinta y dos cuatro cinco seis repito treinta y dos cuatro cinco seis", 4, "2456", 2, false},
		"French tens with et": {"fr", "vingt et un quatre cinq six je répète vingt et un quatre cinq six", 4, "1456", 2, false},
		"French":              {"fr", "votre code est zéro un deux trois je répète zéro un deux trois", 4, "0123", 2, true},
		"French double":       {"fr", "double six sept huit", 4, "6678", 1, false},
		"French tens":         {"fr", "quatre-vingt-dix-huit cinq six sept", 4, "8567", 1, false},
		"French decomposed":   {"fr", "ze\u0301ro neuf neuf neuf", 4, "0999", 1, false},
		"Polish":              {"pl", "Twój kod to: zero, jeden, pięć, sześć. Powtarzam: zero jeden pięć sześć", 4, "0156", 2, true},
		"Polish tens":         {"pl", "dwadzieścia dwa trzy cztery pięć", 4, "2345", 1, false},
		"Russian":             {"ru", "ваш код ноль один девять четыре повторяю ноль один девять четыре", 4, "0194", 2, true},
		"Russian two zeros":   {"ru", "пять два нуля семь", 4, "5007", 1, false},
		"Russian three fours": {"ru", "один три четвёрки", 4, "1444", 1, false},
		"Russian tens":        {"ru", "сорок восемь двадцать один один три пять шесть", 4, "11356", 1, false},
		"Ukrainian":           {"uk", "ваш код нуль п'ять дев’ять чотири повторюю нуль пʼять девять чотири", 4, "0594", 2, true},
		"Ukrainian zeros":     {"uk", "п'ять два нулі сім", 4, "5007", 1, false},
		"no such language":    {"xx", "one two three four", 4, "", 0, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := Read(c.lang, said(c.said), c.want)
			if want := (Reading{Code: c.code, Times: c.times, Sure: c.sure}); got != want {
				t.Fatalf("got %+v, want %+v", got, want)
			}
		})
	}
}

func TestEveryDigitOfEveryLanguage(t *testing.T) {
	t.Parallel()
	for lang, line := range map[string]string{
		"en": "zero one two three four five six seven eight nine",
		"de": "null eins zwei drei vier fünf sechs sieben acht neun",
		"es": "cero uno dos tres cuatro cinco seis siete ocho nueve",
		"fr": "zéro un deux trois quatre cinq six sept huit neuf",
		"pl": "zero jeden dwa trzy cztery pięć sześć siedem osiem dziewięć",
		"ru": "ноль один два три четыре пять шесть семь восемь девять",
		"uk": "нуль один два три чотири п'ять шість сім вісім дев'ять",
	} {
		if !Known(lang) {
			t.Errorf("%s is not known", lang)
		}
		if got := Read(lang, said(line), 10).Code; got != "0123456789" {
			t.Errorf("%s: %q", lang, got)
		}
		if got := Digits(lang, said(line+" . "+line)); got != "01234567890123456789" {
			t.Errorf("%s: %q", lang, got)
		}
	}
	if Known("xx") {
		t.Error("xx is known")
	}
}

func TestADoubtfulConfidenceIsNeverSure(t *testing.T) {
	t.Parallel()
	for _, c := range []float64{math.NaN(), math.Inf(-1), -1, 0, Clear - 0.01} {
		words := said("four eight two one again four eight two one")
		words[2].Confidence = c
		if got := Read("en", words, 4); got.Sure || got.Code != "4821" {
			t.Errorf("confidence %v: %+v", c, got)
		}
	}
}

func TestHostileWords(t *testing.T) {
	t.Parallel()
	long := said(strings.Repeat("one ", 5000))
	if got := Read("en", long, 6); got.Sure || got.Times > maxRun {
		t.Errorf("a flood of digits: %+v", got)
	}
	if got := Read("en", []Word{{Text: strings.Repeat("1", 1<<20), Confidence: 1}}, 6); got.Code != "" {
		t.Errorf("a giant word: %+v", got)
	}
	back := said("four eight two one")
	back[1].Start, back[1].End = math.MaxInt64, math.MinInt64
	Read("en", back, 4)
}

func FuzzRead(f *testing.F) {
	f.Add("en", "double three oh seven again double three oh seven", 4)
	f.Add("ru", "пять два нуля семь", 4)
	f.Add("de", "482-113 zwei Nullen \u202e\xff", 0)
	f.Fuzz(func(t *testing.T, lang, line string, want int) {
		got := Read(lang, said(line), want)
		if strings.Trim(got.Code, "0123456789") != "" || len(got.Code) > MaxDigits {
			t.Fatal("not a code")
		}
		if got.Sure && (got.Times < 2 || len(got.Code) != want) {
			t.Fatal("sure without two readings of the right length")
		}
	})
}
