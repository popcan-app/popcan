package publish_test

import (
	"slices"
	"testing"
)

func TestAFunctionThatNewlyChangesDataIsNamed(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	named := func() []string {
		t.Helper()
		l, err := e.svc.List(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return l.Pages[0].NewMutates
	}
	e.functions("poll", "v1", `[{"name":"vote","needs":["db"],"mutates":true},{"name":"read","needs":["db"]}]`, `[]`)
	if got := named(); len(got) != 0 {
		t.Errorf("a private page: %v", got)
	}
	e.publish("poll", "v1", nil)
	e.functions("poll", "v2", `[{"name":"vote","needs":["db"],"mutates":true},{"name":"read","needs":["db"],"mutates":true},{"name":"add","needs":["db"],"mutates":true},{"name":"look","needs":["db"]}]`, `[]`)
	if got := named(); !slices.Equal(got, []string{"read", "add"}) {
		t.Errorf("%v", got)
	}
	e.publish("poll", "v2", nil)
	if got := named(); len(got) != 0 {
		t.Errorf("accepted already: %v", got)
	}
}
