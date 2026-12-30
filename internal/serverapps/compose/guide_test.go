package compose

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"
)

var message = regexp.MustCompile(`(?m)^\s*"(serverapps\.field\.[A-Za-z0-9]+)":\s*("(?:[^"\\]|\\.)*")`)

func TestThePanelSaysWhatTheListSays(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile("../../../web/vendor/translations/locales/en.ts")
	if err != nil {
		t.Fatal(err)
	}
	texts := map[string]string{}
	for _, m := range message.FindAllStringSubmatch(string(b), -1) {
		var s string
		if err := json.Unmarshal([]byte(m[2]), &s); err != nil {
			t.Fatal(m[0], err)
		}
		texts[m[1]] = s
	}
	for _, f := range Fields() {
		if f.Use != Used {
			continue
		}
		key := FieldTexts + f.Key()
		if texts[key] != f.Says {
			t.Errorf("%s is %q in the panel and %q in the list", key, texts[key], f.Says)
		}
		delete(texts, key)
	}
	for key := range texts {
		t.Errorf("%s belongs to no field", key)
	}
}

func TestAgentsReadEveryField(t *testing.T) {
	t.Parallel()
	guide := FieldsGuide()
	for _, f := range Fields() {
		name := strings.TrimPrefix(strings.ReplaceAll(f.Path, "services.*.", ""), "x-popcan.")
		if !strings.Contains(guide, name) || f.Says != "" && strings.HasPrefix(f.Path, "x-popcan.") && !strings.Contains(guide, f.Says) {
			t.Errorf("%s is not in the guide", f.Path)
		}
	}
	if len(guide) > 14<<10 {
		t.Errorf("the list takes %d bytes of every agent that reads the guide", len(guide))
	}
}
