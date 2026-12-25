package publicpage_test

import (
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/publicpage"
)

func TestABookingPageIsCheckedBeforeAVisitorTriesIt(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	for name, tt := range map[string]struct{ old, new, want string }{
		"as it is":           {"", "", ""},
		"an unknown zone":    {`"Europe/Berlin"`, `"Berlin"`, "zone is a time zone"},
		"no time left":       {`to: "18:00"`, `to: "13:00"`, "from before to"},
		"no way to cancel":   {`, link: s.optional(s.string())`, ``, "only way to cancel"},
		"the owner's events": {`needs: ["calendar.free"]`, `needs: ["calendar.read"]`, "no page for visitors may have"},
	} {
		src := publicpage.Booking
		if tt.old != "" {
			if !strings.Contains(src, tt.old) {
				t.Fatalf("%s: the example changed", name)
			}
			src = strings.Replace(src, tt.old, tt.new, 1)
		}
		ed := e.edit(t, "public/booking/index.tsx", src)
		var all strings.Builder
		for _, p := range ed.Problems {
			_, _ = all.WriteString(p.Message + "\n")
		}
		if tt.want == "" && all.Len() > 0 || !strings.Contains(all.String(), tt.want) {
			t.Errorf("%s: %q", name, all.String())
		}
	}
}
