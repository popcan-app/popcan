package skills

import (
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/scripthost"
)

func TestHintImports(t *testing.T) {
	ps := hintImports([]scripthost.Problem{
		{Message: "TS2307: Cannot find module '@popcan/skill' or its corresponding type declarations."},
		{Message: "TS2307: Cannot find module './lib/b' or its corresponding type declarations."},
		{Message: "TS2322: Type 'string' is not assignable to type 'number'."},
	})
	if m := ps[0].Message; !strings.Contains(m, `the SDK module is "popcan"`) || !strings.Contains(m, "skills_types") || len(m) > scripthost.MaxProblemMessage {
		t.Fatalf("npm import: %q", m)
	}
	for _, p := range ps[1:] {
		if strings.Contains(p.Message, "SDK") {
			t.Fatalf("hinted %q", p.Message)
		}
	}
}
