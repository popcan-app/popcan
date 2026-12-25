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

func TestAFunctionThatOnlySendsIsToldApart(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	sends := func(functions string) []bool {
		t.Helper()
		e.functions("contact", "v1", functions, `[]`)
		l, err := e.svc.List(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		var out []bool
		for _, f := range l.Pages[0].Functions {
			out = append(out, f.Sends)
		}
		return out
	}
	if got := sends(`[{"name":"write","needs":["mail.send","notify"],"mutates":true},{"name":"keep","needs":["mail.send","db"],"mutates":true},{"name":"book","needs":["sms.send","calendar.book"],"mutates":true},{"name":"vote","needs":["db"],"mutates":true},{"name":"read","needs":["db"]},{"name":"post","needs":["mail.send","net"],"mutates":true}]`); !slices.Equal(got, []bool{true, false, false, false, false, false}) {
		t.Errorf("%v", got)
	}
}

func TestASenderThatStartsToChangeDataIsNamed(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.functions("contact", "v1", `[{"name":"write","needs":["mail.send"],"mutates":true},{"name":"post","needs":["mail.send"],"mutates":true},{"name":"vote","needs":["db"],"mutates":true}]`, `[]`)
	e.publish("contact", "v1", nil)
	e.functions("contact", "v2", `[{"name":"write","needs":["mail.send","db"],"mutates":true},{"name":"post","needs":["mail.send","net"],"mutates":true},{"name":"vote","needs":["db"],"mutates":true}]`, `[]`)
	l, err := e.svc.List(t.Context())
	if err != nil || !slices.Equal(l.Pages[0].NewMutates, []string{"write", "post"}) {
		t.Fatalf("%+v %v", l.Pages, err)
	}
}
