package repair_test

import (
	"testing"

	"github.com/popcan-app/popcan/internal/repair"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/skills"
)

func TestABrokenDailyCheckOfAServiceIsRepaired(t *testing.T) {
	b := newSourceBench(t, "")
	b.model.resume = true
	b.caller = skills.Caller{Kind: skills.CallerCheck, ID: "svc_1", Unattended: true}
	failed := b.claim()
	if rep := b.repaired(); rep.Status != repair.StatusFixed || rep.Run != failed.ID {
		t.Fatalf("%+v", rep)
	}
}

func TestTheNoticeAboutADailyCheckNamesItsService(t *testing.T) {
	b := newSourceBench(t, "")
	b.model.resume = true
	b.caller = skills.Caller{Kind: skills.CallerCheck, ID: "svc_1", Unattended: true}
	if _, err := b.runs.Submit(t.Context(), runs.Request{Ref: "promo#claim", Caller: b.caller, CallerLabel: "Daily check of prices"}); err != nil {
		t.Fatal(err)
	}
	if rep := b.repaired(); rep.Status != repair.StatusFixed {
		t.Fatalf("%+v", rep)
	}
	if got := b.reports.list(); len(got) != 1 || got[0].Title != "Repaired promo#claim (daily check of prices)" {
		t.Fatalf("%+v", got)
	}
}
