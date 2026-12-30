package chathints

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

const mark = "[secret]"

func hide(s string) string { return strings.ReplaceAll(s, "hunter2", mark) }

func TestFirstWords(t *testing.T) {
	for in, want := range map[string]string{
		"Order milk. Then call me.":           "Order milk",
		"What is new? Tell me.":               "What is new?",
		"\n\n  Order\tmilk \nand bread":       "Order milk",
		"Open https://shop.example/a?b=1 now": "Open … now",
		"Open shop.example/a now":             "Open … now",
		"Write to anna@example.com please":    "Write to … please",
		"My number is 4915112345678, call":    "My number is …, call",
		"Card 4111 1111 1111 1111 please":     "Card … please",
		"Use sk1234abcdefgh for it":           "Use … for it",
		"The password is hunter2 ok":          "The password is … ok",
		"hunter2":                             Untitled,
		"":                                    Untitled,
		"...":                                 Untitled,
		"Pay 12.50 for it":                    "Pay 12.50 for it",
		"1. Order milk":                       "1. Order milk",
		"a\u202eb\u200f c":                    "ab c",
		"👍":                                   "👍",
		"牛乳を注文して。それから電話して。":                          "牛乳を注文して",
		strings.Repeat("word ", 20):                  strings.Repeat("word ", 11) + "word…",
		strings.Repeat("牛", 80):                      strings.Repeat("牛", 59) + "…",
		strings.Repeat("a", 58) + "👩\u200d👩\u200d👧x": strings.Repeat("a", 58) + "…",
		strings.Repeat("ก", 58) + "กี่กก":            strings.Repeat("ก", 58) + "…",
	} {
		if got := FirstWords(in, hide, mark); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestTitlesOfAModel(t *testing.T) {
	for in, want := range map[string]string{
		`"Order milk."`:                "Order milk",
		"Order\nmilk":                  "Order milk",
		"":                             "",
		"See shop.example/a":           "",
		"Code 123456":                  "",
		"Your password":                "",
		"About hunter2":                "",
		"\u202eOrder \u200fmilk\u0007": "Order milk",
		strings.Repeat("word ", 20):    strings.Repeat("word ", 11) + "word…",
	} {
		if got := title(in, hide); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestRepliesOfAModel(t *testing.T) {
	got := replies([]string{" Yes,\nplease ", "yes, please", "", "Send it to a@b.example", strings.Repeat("a", 49), "What is the PIN?", "Buy 1234567", "hunter2", "Later", "Show more", "Fourth"}, hide)
	if !slices.Equal(got, []string{"Yes, please", "Later", "Show more"}) {
		t.Fatal(got)
	}
}

func FuzzWords(f *testing.F) {
	for _, s := range []string{"", "a. b", "https://x.y", "👩\u200d👩", strings.Repeat("กี่", 40), "\xff\xfe"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		first := FirstWords(s, hide, mark)
		if first == "" {
			t.Fatal("no title")
		}
		for _, got := range append(replies([]string{s}, hide), first, title(s, hide)) {
			if !utf8.ValidString(got) || utf8.RuneCountInString(got) > MaxTitle || strings.ContainsAny(got, "\n\r\t\u202e\u200f") || digits.MatchString(got) {
				t.Fatalf("%q", got)
			}
		}
	})
}
