package skills_test

import (
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps/compose"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/skills"
)

func samplesBelow(t *testing.T, heading string) []string {
	t.Helper()
	_, rest, ok := strings.Cut(skills.ServerAppsGuide, "\n"+heading+"\n")
	if !ok {
		t.Fatal(heading)
	}
	rest, _, _ = strings.Cut(rest, "\n## ")
	out, in := []string{}, false
	for line := range strings.Lines(rest) {
		text, code := strings.CutPrefix(line, "    ")
		switch {
		case code && !in:
			out = append(out, text)
		case code:
			out[len(out)-1] += text
		}
		in = code
	}
	if len(out) == 0 {
		t.Fatal(heading)
	}
	return out
}

func sampleBelow(t *testing.T, heading string) string {
	t.Helper()
	return samplesBelow(t, heading)[0]
}

func TestTheSamplesForSignInsCanBeRead(t *testing.T) {
	for heading, want := range map[string]struct {
		way     spec.SignInWay
		samples int
	}{
		"## An account for each person": {spec.WayAccounts, 2},
		"## Sign-in by asking Popcan":   {spec.WayOIDC, 1},
	} {
		all := samplesBelow(t, heading)
		if len(all) != want.samples {
			t.Errorf("%s has %d samples", heading, len(all))
		}
		for _, sample := range all {
			file := "name: notes\nservices:\n  web:\n    image: docker.io/example/notes:1.4\nx-popcan:\n  version: 1\n  first: signup\n  web: {service: web, port: 80}\n" + sample
			plan, lines := compose.Read(compose.Files{Compose: []byte(file)}, compose.Vars{TZ: "Europe/Berlin", PUID: "1000", PGID: "1000"})
			if spec.Blocked(lines) || plan.OneSignIn == nil || plan.OneSignIn.Way != want.way {
				t.Errorf("%+v\n%s", lines, file)
			}
		}
	}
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
