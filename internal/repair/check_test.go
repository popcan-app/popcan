package repair_test

import (
	"testing"

	"github.com/popcan-app/popcan/internal/repair"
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
