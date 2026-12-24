package repair

import (
	"context"
	"strings"
	"testing"
	"time"
)

type loosened struct {
	quiet
	reasons []string
}

func (l loosened) FixReasons(_ context.Context, slug, from, to string) []string {
	if slug != "promo" || from != "old" || to != "new" {
		return nil
	}
	return l.reasons
}

func TestTheReportSaysWhatTheFixLoosened(t *testing.T) {
	const weak = `checkpoint "promos" is removed or weaker`
	for _, reasons := range [][]string{nil, {weak}} {
		st := openStore(t)
		rep := &regressions{}
		s := New(Deps{Q: st.Q, Skills: loosened{reasons: reasons}, Reports: rep, Now: func() time.Time { return at0 }})
		r := fixedRepair(t, st.Q, at0)
		r.ID = "run_0"
		s.report(t.Context(), Repair{ID: "rep_1", Status: StatusFixed}, r)
		if rep.n() != 1 {
			t.Fatalf("%d reports", rep.n())
		}
		if body := rep.got[0].Body; strings.Contains(body, weak) != (len(reasons) > 0) || strings.HasPrefix(body, "Check this fix") != (len(reasons) > 0) {
			t.Errorf("%v: %q", reasons, body)
		}
	}
}
