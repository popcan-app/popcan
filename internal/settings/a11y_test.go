package settings

import (
	"slices"
	"strings"
	"testing"
)

func def(t *testing.T, key string) Def {
	t.Helper()
	i := slices.IndexFunc(Builtin, func(d Def) bool { return d.Key == key })
	if i < 0 {
		t.Fatalf("%s is not defined", key)
	}
	return Builtin[i]
}

func TestAccessibilityAndVoiceValues(t *testing.T) {
	tests := []struct {
		key, value string
		ok         bool
	}{
		{"a11y.mode", "on", true},
		{"a11y.mode", "auto", false},
		{"a11y.reading", "visible", true},
		{"a11y.reading", "off", true},
		{"a11y.reading", "on", false},
		{"a11y.density", "large", true},
		{"a11y.density", "huge", false},
		{"a11y.contrast", "more", true},
		{"a11y.reduceMotion", "on", true},
		{"a11y.releaseKey", "ctrlBracket", true},
		{"a11y.releaseKey", "ctrlEscape", false},
		{"a11y.releaseKey", "shiftEscape", false},
		{"a11y.releaseKey", "f6", false},
		{"a11y.excludePackages", "", true},
		{"a11y.excludePackages", "com.example.bank, org.example.pay", true},
		{"a11y.excludePackages", "bank", false},
		{"a11y.excludePackages", "com.example.bank;rm", false},
		{"a11y.excludePackages", "com..example", false},
		{"a11y.view", "both", true},
		{"a11y.view", "audio", false},
		{"a11y.keys.back", "", true},
		{"a11y.keys.back", "Alt+Shift+B", true},
		{"a11y.keys.home", "Ctrl+Alt+7", true},
		{"a11y.keys.view", "Meta+T", true},
		{"a11y.keys.view", "Shift+T", false},
		{"a11y.keys.view", "T", false},
		{"a11y.keys.view", "Shift+Alt+T", false},
		{"a11y.keys.view", "Alt+Alt+T", false},
		{"a11y.keys.view", "Alt+Shift+Tab", false},
		{"a11y.keys.view", "Alt+Shift+b", false},
		{"a11y.keys.view", "Hyper+B", false},
		{"voice.cloud", "true", true},
		{"voice.image", VoiceImage, true},
		{"voice.image", "ghcr.io/speaches-ai/speaches@sha256:abc", true},
		{"voice.image", "ghcr.io/../x", false},
		{"voice.image", "Speaches latest", false},
		{"voice.connection", "", true},
		{"voice.connection", "conn_01abc", true},
		{"voice.connection", "conn 1", false},
		{"voice.language", "auto", true},
		{"voice.language", "de", false},
		{"voice.ttsVoice", "", true},
		{"voice.ttsVoice", "Systran/faster", false},
		{"voice.ttsVoice", "two words", false},
		{"voice.keys.talk", "Alt+Shift+V", true},
		{"voice.keys.stop", "Shift+X", false},
		{"voice.ttsVoice", "af_heart", true},
		{"voice.mode", "conversation", true},
		{"voice.mode", "always", false},
		{"voice.endOfSpeechMs", "250", true},
		{"voice.endOfSpeechMs", "1500", true},
		{"voice.endOfSpeechMs", "249", false},
		{"voice.endOfSpeechMs", "1501", false},
		{"voice.noiseSuppression", "false", true},
	}
	for _, tt := range tests {
		if err := def(t, tt.key).Validate(tt.value); (err == nil) != tt.ok {
			t.Errorf("%s=%q: %v", tt.key, tt.value, err)
		}
	}
}

func TestTooManyExcludedPackages(t *testing.T) {
	list := "com.example.a0" + strings.Repeat(",com.example.b", maxPackages)
	if def(t, "a11y.excludePackages").Validate(list) == nil {
		t.Fatal("an unbounded list was taken")
	}
}

func TestWhereVoiceGoesIsTheOwners(t *testing.T) {
	for _, k := range []string{"voice.cloud", "voice.image", "voice.connection", "a11y.excludePackages", "a11y.reading"} {
		if !def(t, k).Owner {
			t.Errorf("%s can be changed by an API token", k)
		}
	}
}

func TestAccessibilityIsOffByDefault(t *testing.T) {
	for k, want := range map[string]string{"a11y.mode": "off", "a11y.reading": "hidden", "a11y.forwardTab": "false", "a11y.fullResolution": "false", "a11y.excludePackages": "", "voice.cloud": "false", "voice.connection": ""} {
		if got := def(t, k).Default; got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
}

func FuzzAccessibilityChecks(f *testing.F) {
	for _, s := range []string{"", "com.example.bank", "ghcr.io/speaches-ai/speaches:latest-cpu", "a\x00b", "conn_1"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, v string) {
		_ = packageList(v)
		_ = imageRef(v)
		_ = connectionID(v)
		_ = voiceName(v)
	})
}
