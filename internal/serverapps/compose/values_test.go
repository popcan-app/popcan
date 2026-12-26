package compose

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func TestAnAnswerTakesThePlaceOfAnExample(t *testing.T) {
	t.Parallel()
	file := Files{Compose: []byte(web("    environment: { KEY: 'pre-<key>', SAME: '${KEY:-<key>}', OTHER: $GIVEN }"))}
	ask := func(answers map[string]string) (spec.Plan, []string) {
		p, lines := Read(file, Vars{Answers: answers})
		if spec.Blocked(lines) {
			t.Fatal(lines)
		}
		return p, spec.Unanswered(lines)
	}
	if _, names := ask(nil); !slices.Equal(names, []string{"GIVEN", "KEY", "SAME"}) {
		t.Error(names)
	}
	for _, given := range []string{"", "mine", "<mine>"} {
		p, names := ask(map[string]string{"KEY": given, "SAME": given, "GIVEN": "<as it is>"})
		if len(names) > 0 {
			t.Fatal(names)
		}
		want := map[string]string{"KEY": given, "SAME": given, "OTHER": "<as it is>"}
		for _, v := range p.Services[0].Env {
			if got, plain := v.Value.Plain(); !plain || got != want[v.Name] {
				t.Errorf("%s is %q", v.Name, got)
			}
		}
	}
	if _, lines := Read(file, Vars{Answers: map[string]string{"KEY": "a\x00b", "SAME": "", "GIVEN": ""}}); !slices.Contains(codes(lines), spec.BadValue) {
		t.Error(lines)
	}
}

func TestAnAnswerIsNoAddress(t *testing.T) {
	t.Parallel()
	file := Files{Compose: []byte(web("    environment: { APP_URL: $WHERE }\nx-popcan: { version: 1, web: { service: web, port: 80 } }"))}
	p, lines := Read(file, Vars{Answers: map[string]string{"WHERE": "http://localhost:80", "PopcanAddress": "http://example.com"}})
	if spec.Blocked(lines) || p.HoldsAddress() {
		t.Error("an answer became an address", lines)
	}
}

func TestTheWordsOfAFile(t *testing.T) {
	t.Parallel()
	for body, want := range map[string]string{
		"before_install: { de_DE: Hallo, en_US: \"Hi\\u200b\\u202e **there**\\n[a](https://example.com)\" }": "Hi **there**\n[a](https://example.com)",
		"before_install: just so":                                     "just so",
		"before_install: { de_DE: '', fr_FR: Salut }":                 "Salut",
		"before_install: { custom: Mine, en_US: Theirs }":             "Mine",
		"before_install: { en_US: \"a\u200bb\" }":                     "ab",
		"before_install: [a]":                                         "",
		"other: a":                                                    "",
		"before_install: { en_US: " + strings.Repeat("ä", 3000) + "}": strings.Repeat("ä", MaxTips),
	} {
		if got := Tips([]byte("name: demo\nx-casaos:\n  tips: { " + body + " }\n")); got != want {
			t.Errorf("%.80s: %.80q", body, got)
		}
	}
	for _, file := range []string{"", "a: [", "[]", "x-casaos: 1", "x-casaos: { tips: { before_install: !!binary x } }", strings.Repeat("a", MaxFile+1)} {
		if got := Tips([]byte(file)); got != "" {
			t.Errorf("%.40q says %q", file, got)
		}
	}
}

func TestOnlyTheBlockOfACatalogueIsCleaned(t *testing.T) {
	t.Parallel()
	for file, want := range map[string]string{
		"a: b\u200b\nx-casaos:\n  t: c\u200bd\nz: e\u200b\n": "a: b\u200b\nx-casaos:\n  t: cd\nz: e\u200b\n",
		"x-casaos:\r\n  t: c\u200bd\r\nz: e\u200b\r\n":       "x-casaos:\r\n  t: cd\r\nz: e\u200b\r\n",
		"x-casaos:\n  t: |\n    👩\u200d💻 a\u2060\u200bb\n":   "x-casaos:\n  t: |\n    👩\u200d💻 ab\n",
		"s: { x-casaos: a\u200b }\n":                         "s: { x-casaos: a\u200b }\n",
		"{ x-casaos: a\u200b }":                              "{ x-casaos: a\u200b }",
		"x-casaos: [a\u200b\n":                               "x-casaos: [a\u200b\n",
		"\ufeffx-casaos: a\u200b":                            "\ufeffx-casaos: a",
	} {
		if got := string(Visible([]byte(file))); got != want {
			t.Errorf("%q became %q", file, got)
		}
	}
}

func FuzzVisible(f *testing.F) {
	f.Add([]byte("a: b\u200b\nx-casaos:\n  t: c\u200bd\u2028\nz: e\u200b\n"))
	f.Add([]byte("\ufeffx-casaos: \xff\u200b\r\n"))
	f.Fuzz(func(t *testing.T, file []byte) {
		if !utf8.Valid(file) {
			return
		}
		all := func(int) bool { return true }
		once, _ := sift(string(file), all)
		if again, left := sift(once, all); again != once || len(left) > 0 {
			t.Fatalf("%q still hides something", once)
		}
		if got, _ := sift(string(Visible(file)), all); got != once {
			t.Fatalf("%q lost what can be seen", file)
		}
		if s := Tips(file); utf8.RuneCountInString(s) > MaxTips || !utf8.ValidString(s) {
			t.Fatalf("%q", s)
		}
	})
}
