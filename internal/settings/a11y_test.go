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
		{"a11y.density", "large", true},
		{"a11y.density", "huge", false},
		{"a11y.contrast", "more", true},
		{"a11y.reduceMotion", "on", true},
		{"a11y.toastTimeout", "never", true},
		{"a11y.toastTimeout", "0", false},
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
		{"voice.endpoint", "", true},
		{"voice.endpoint", "http://voice.example:8000/v1", true},
		{"voice.endpoint", "https://api.example.com/v1", true},
		{"voice.endpoint", "ftp://voice.example/v1", false},
		{"voice.endpoint", "https://user:pw@voice.example/v1", false},
		{"voice.endpoint", "https://voice.example/v1?key=x", false},
		{"voice.endpoint", "voice.example/v1", false},
		{"voice.apiKey", "sk-test-not-real", true},
		{"voice.apiKey", "sk-test\nx", false},
		{"voice.sttModel", "Systran/faster-whisper-small", true},
		{"voice.sttModel", "two words", false},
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

func TestVoiceKeyIsSecretAndOwnerOnly(t *testing.T) {
	for _, k := range []string{"voice.apiKey", "voice.endpoint", "a11y.excludePackages"} {
		if !def(t, k).Owner {
			t.Errorf("%s can be changed by an API token", k)
		}
	}
	if !def(t, "voice.apiKey").Secret {
		t.Fatal("the voice key would be returned by the API")
	}
}

func TestAccessibilityIsOffByDefault(t *testing.T) {
	for k, want := range map[string]string{"a11y.mode": "off", "a11y.forwardTab": "false", "a11y.fullResolution": "false", "a11y.excludePackages": "", "voice.endpoint": ""} {
		if got := def(t, k).Default; got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
}

func FuzzAccessibilityChecks(f *testing.F) {
	for _, s := range []string{"", "com.example.bank", "https://voice.example/v1", "a\x00b", "http://[::1"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, v string) {
		_ = packageList(v)
		_ = voiceEndpoint(v)
		_ = modelName(v)
		_ = oneLine(v)
	})
}
