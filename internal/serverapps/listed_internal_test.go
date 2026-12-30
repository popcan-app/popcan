package serverapps

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

var secretName = regexp.MustCompile(`(?i)pass(word|wd)?(_?hash)?$|pwd$|secret|token$|salt$|[^t]_key$|(^|_)auth(code)?$`)

// harmless values stand where the owner's own key belongs, or say yes or no.
var harmless = []string{"x", "user_provided", "true", "false", `""`}

func TestNoOfferedAppKeepsAPasswordEverybodyKnows(t *testing.T) {
	t.Parallel()
	s, err := shelf.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	taken, refused, err := readList(s)
	if err != nil || len(refused) != 0 {
		t.Fatal(err, refused)
	}
	for _, x := range taken {
		for _, sv := range x.plan.Services {
			for _, v := range sv.Env {
				if !secretName.MatchString(v.Name) || strings.HasSuffix(v.Name, "_PATH") || len(v.Value) == 0 {
					continue
				}
				made := slices.ContainsFunc(v.Value, func(p spec.Part) bool { return p.Secret != "" })
				text := strings.Builder{}
				for _, p := range v.Value {
					text.WriteString(p.Text)
				}
				if !made && text.Len() != 0 && !slices.Contains(harmless, text.String()) {
					t.Errorf("%s: %s of %s is %q for everybody", x.Name, v.Name, sv.Name, text.String())
				}
			}
		}
	}
}
