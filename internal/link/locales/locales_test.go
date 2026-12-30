package locales

import (
	"slices"
	"strings"
	"testing"
)

func TestTheOrderOfLocales(t *testing.T) {
	for asked, want := range map[string]string{
		"pt-BR": "pt-BR pt en", "pt_br": "pt-BR pt en", "PT": "pt en", "es-419": "es-419 es en", "sr-latn-rs": "sr-Latn-RS sr-Latn sr en",
		"zh-Hant-HK": "zh-Hant-HK zh-Hant en", "zh-HK": "zh-Hant-HK zh-Hant en", "zh-TW": "zh-Hant-TW zh-Hant en", "zh-hant": "zh-Hant en",
		"zh-CN": "zh-CN zh en", "zh-Hans-CN": "zh-Hans-CN zh-Hans zh en", "zh": "zh en",
		"en": "en", "en-GB": "en-GB en", "": "en", "x": "en", "-": "en", "../..": "en", "d\u00e9-DE": "en", "de-DE-u-co-phonebk": "de-DE de en", "de-\u0661\u0661\u0661": "de en",
	} {
		if got := Of(asked); !slices.Equal(got, strings.Fields(want)) {
			t.Errorf("%q: %v, want %s", asked, got, want)
		}
	}
}

func TestPickPassesOverTextsWithNothing(t *testing.T) {
	texts := map[string]string{"pt-BR": "", "pt": "ola", "en": "hello"}
	some := func(s string) bool { return s != "" }
	for asked, want := range map[string]string{"pt-BR": "ola", "de": "hello", "": "hello"} {
		if got, ok := Pick(texts, asked, some); !ok || got != want {
			t.Errorf("%q: %q", asked, got)
		}
	}
	if got, ok := Pick(map[string]string{}, "de", some); ok || got != "" {
		t.Error(got)
	}
}
