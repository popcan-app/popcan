package serverapps

import (
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps/carry"
)

func TestAMoveUsesBothMachines(t *testing.T) {
	t.Parallel()
	d := jobData{Machine: "m1", Move: &moveData{From: carry.Slot{Machine: "m1"}, To: carry.Slot{}}}
	if !d.uses("m1") || !d.uses("") || d.uses("m2") {
		t.Error("an engine could be restarted under a copy")
	}
	if (jobData{Machine: "m1"}).uses("") {
		t.Error("a job uses a machine it is not on")
	}
}
