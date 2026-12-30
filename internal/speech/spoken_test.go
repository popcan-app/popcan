package speech

import (
	"slices"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

func TestSentences(t *testing.T) {
	long := strings.Repeat("word ", 50) + "pause, " + strings.Repeat("word ", 40)
	for name, c := range map[string]struct {
		text string
		want []string
	}{
		"nothing":     {"", nil},
		"marks alone": {"--- ... !", nil},
		"two":         {"The parcel comes tomorrow between nine and noon. You have to be at home and sign for it!", []string{"The parcel comes tomorrow between nine and noon.", "You have to be at home and sign for it!"}},
		"short first": {"Yes. I moved the meeting to Friday at ten. Everybody has been told about the change.", []string{"Yes. I moved the meeting to Friday at ten.", "Everybody has been told about the change."}},
		"numbers":     {"The whole order costs 1299.50 and comes on the 3. May with the post. Shall I go on with it?", []string{"The whole order costs 1299.50 and comes on the 3. May with the post.", "Shall I go on with it?"}},
		"initial":     {"The appointment with the doctor is with J. Smith at noon.", []string{"The appointment with the doctor is with J. Smith at noon."}},
		"lower case":  {"Take something warm along for the evening, e.g. a jacket or a scarf.", []string{"Take something warm along for the evening, e.g. a jacket or a scarf."}},
		"quote":       {"He wrote “I will be there at eight in the evening.” Then he went offline for the day.", []string{"He wrote “I will be there at eight in the evening.”", "Then he went offline for the day."}},
		"paragraphs":  {"What I found in your mail of this whole week\nThree letters wait for an answer", []string{"What I found in your mail of this whole week", "Three letters wait for an answer"}},
		"no spaces":   {strings.Repeat("今", 40) + "。" + strings.Repeat("明", 41) + "！", []string{strings.Repeat("今", 40) + "。", strings.Repeat("明", 41) + "！"}},
		"no end":      {long, []string{strings.TrimSpace(long[:256]), strings.TrimSpace(long[256:])}},
	} {
		if got := sentences(c.text); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q", name, got)
		}
	}
}

func TestPlainKeepsTheWords(t *testing.T) {
	for in, want := range map[string]string{
		"# Done\nI **moved** the\nmeeting.":                      "Done\nI moved the meeting.",
		"- first\n- second [here](https://example.com/a)\n\nend": "first\nsecond here\nend",
		"run `make`:\n```sh\nmake check\n```\nthen look":         "run make:\nthen look",
		"see https://example.com/x?y=1 now":                      "see now",
		"1. one\n2) two\n> three":                                "one\ntwo\nthree",
		"![a cat](cat.png) and | a | table |":                    "a cat and a table",
		"half a block ```\nsecret code":                          "half a block",
	} {
		if got := plain(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}

func hiding(secret string) *Service {
	return New(Deps{Hide: func(s string) string { return strings.ReplaceAll(s, secret, "[secret]") }})
}

func TestASecretIsHiddenBeforeTheTextIsCut(t *testing.T) {
	const secret = "Correct horse! Battery staple. Nine"
	s := hiding(secret)
	filler := strings.Repeat("The weather stays as it is for days. ", 100)
	for name, text := range map[string]string{
		"across two sentences": "The word for the door of the office is " + secret + " and nothing else.",
		"across the end":       filler[:maxAloud-12] + " " + secret + " more",
		"across a long one":    strings.Repeat("a ", (maxSentence-14)/2) + secret,
		"with marks inside":    "The word for the door of the office is Correct horse! **Battery** staple. Nine and nothing else.",
		"over two lines":       "The word for the door of the office is Correct horse!\nBattery staple. Nine and nothing else.",
	} {
		all := strings.Join(s.aloud(text), " ")
		for _, w := range []string{"Correct", "horse", "Battery", "staple", "Nine"} {
			if strings.Contains(all, w) {
				t.Errorf("%s: %q is spoken", name, w)
			}
		}
	}
}

func TestAnAnswerIsReadToALimit(t *testing.T) {
	parts := New(Deps{}).aloud(strings.Repeat("The weather stays as it is for days. ", 100))
	all := strings.Join(parts, " ")
	if n := utf8.RuneCountInString(all); n > maxAloud || n < maxAloud-100 || !strings.HasSuffix(all, "days.") {
		t.Fatal(n, all[len(all)-20:])
	}
}

func FuzzSentences(f *testing.F) {
	f.Add("Yes. No! **Bold** text\n\n- a list, and a pause")
	f.Add(strings.Repeat("今日は。", 200))
	f.Add("```" + strings.Repeat("[a](", 100))
	f.Fuzz(func(t *testing.T, text string) {
		words := func(s string) string {
			return strings.Map(func(r rune) rune {
				if unicode.IsLetter(r) || unicode.IsDigit(r) {
					return r
				}
				return -1
			}, s)
		}
		p := plain(text)
		parts := sentences(p)
		if !slices.Equal(parts, sentences(p)) {
			t.Fatal("two answers for one text")
		}
		if words(strings.Join(parts, "")) != words(string([]rune(p))) {
			t.Fatal("words are lost")
		}
		for _, s := range parts {
			if n := utf8.RuneCountInString(s); n == 0 || n > maxSentence {
				t.Fatal(n)
			}
		}
	})
}
