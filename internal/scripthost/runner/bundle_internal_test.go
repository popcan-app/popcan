package runner

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"unicode"
)

func FuzzBundleAnswer(f *testing.F) {
	f.Add([]byte(`{"kind":"done","value":{"code":"export default {}"}}`))
	f.Add([]byte(`{"kind":"done","err":{"text":"bundle: a imports fs, which a package may not use","kinds":["invalid"]}}`))
	f.Add([]byte(`{"kind":"done","err":{"text":"\u0007\u202e","kinds":["panic","invalid"]}}`))
	f.Add([]byte(`{"kind":"host","value":{"code":"x"}}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		var ans bundleAnswer
		if json.Unmarshal(b, &ans) != nil {
			return
		}
		code, err := bundleCode(ans)
		if err == nil {
			if code == "" || len(code) > MaxBundleCode {
				t.Fatalf("bad code of %d bytes", len(code))
			}
			return
		}
		if errors.Is(err, ErrBundle) {
			text := strings.TrimPrefix(err.Error(), ErrBundle.Error()+": ")
			if len(text) > maxBundleText+16 || strings.IndexFunc(text, unicode.IsControl) >= 0 {
				t.Fatalf("bad text %q", text)
			}
		}
	})
}
