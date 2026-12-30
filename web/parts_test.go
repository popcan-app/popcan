package web_test

import (
	"strings"
	"testing"

	"github.com/popcan-app/popcan/web"
)

func TestTheListNamesThePackagesOfThePanel(t *testing.T) {
	t.Parallel()
	found := false
	for line := range strings.Lines(web.ThirdParty) {
		f := strings.Fields(line)
		if len(f) < 3 {
			t.Fatalf("%q", line)
		}
		found = found || f[0] == "react-dom"
	}
	if !found {
		t.Fatal("no React in the panel")
	}
}
