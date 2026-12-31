package skills_test

import (
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps/compose"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/skills"
)

func sampleBelow(t *testing.T, heading string) string {
	t.Helper()
	_, rest, ok := strings.Cut(skills.ServerAppsGuide, "\n"+heading+"\n")
	if !ok {
		t.Fatal(heading)
	}
	var out strings.Builder
	for line := range strings.Lines(rest) {
		if text, code := strings.CutPrefix(line, "    "); code {
			out.WriteString(text)
		} else if out.Len() > 0 {
			break
		}
	}
	return out.String()
}

func TestTheSamplesForPartsAndSettingsCanBeRead(t *testing.T) {
	file := "name: films\n" + strings.NewReplacer(
		"{WITH_SERIES: $PopcanPart_series}", "{WITH_SERIES: $PopcanPart_series, KEY: $search_key}",
		"    profiles: [series]\n", "    profiles: [series]\n    environment: {KEY: $series_key}\n",
		"  first: none\n", "  first: none\n  secrets: {search_key: {make: key}, series_key: {make: key}}\n",
	).Replace(sampleBelow(t, "## Parts and more pages")) + sampleBelow(t, "## First settings")
	over, err := compose.SetChoices(nil, map[string]bool{"series": true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	plan, lines := compose.Read(compose.Files{Compose: []byte(file), Override: over}, compose.Vars{TZ: "Europe/Berlin", PUID: "1000", PGID: "1000"})
	if spec.Blocked(lines) || len(plan.Services) != 2 || len(plan.Pages) != 1 || len(plan.Settings) != 1 || len(plan.SecretWords()) != 2 {
		t.Fatalf("%+v\n%s", lines, file)
	}
}
