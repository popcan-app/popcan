package toolbox

import (
	"fmt"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agentdata"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/skills"
)

func TestMessageKeepsTheDetail(t *testing.T) {
	t.Parallel()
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

func TestPinErrorSaysWhy(t *testing.T) {
	t.Parallel()
	done := runs.SkillRun{Status: runs.StatusDone}
	for _, c := range []struct {
		r    runs.SkillRun
		err  error
		want string
	}{
		{done, skills.ErrTapeDropped, "trace is full (8 MiB)"},
		{done, skills.ErrTapeDropped, "lease_release"},
		{done, skills.ErrNotFound, "no tape was recorded"},
		{runs.SkillRun{Status: runs.StatusFailed}, nil, "this one is failed"},
		{runs.SkillRun{Status: runs.StatusRunning}, nil, "still goes on"},
	} {
		if got := pinError(c.r, c.err); !strings.Contains(got, c.want) {
			t.Errorf("%v %v: %q lacks %q", c.r.Status, c.err, got, c.want)
		}
	}
}
