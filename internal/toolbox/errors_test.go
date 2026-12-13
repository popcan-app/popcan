package toolbox

import (
	"fmt"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agentdata"
)

func TestMessageKeepsTheDetail(t *testing.T) {
	for _, c := range []struct {
		err  error
		want string
	}{
		{agentdata.FileError("iki.db"), `database name "iki.db" is not allowed`},
		{fmt.Errorf("%w: the value is not JSON", agentdata.ErrInvalid), "the value is not JSON"},
		{badPackage("Not A Package"), `"Not A Package" is not an Android package name`},
	} {
		if got := Message(c.err); !strings.Contains(got, c.want) {
			t.Errorf("%v: %q", c.err, got)
		}
	}
}
