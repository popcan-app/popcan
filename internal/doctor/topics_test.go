package doctor

import (
	"context"
	"slices"
	"testing"

	"github.com/popcan-app/contracts/bundle"
	"github.com/popcan-app/contracts/tickets"
)

// maxChecks is what a letter takes, contracts/tickets.About.
const maxChecks = 20

func TestTheChecksOfATopic(t *testing.T) {
	t.Parallel()
	said := func(id string, s Status) Look {
		return func(context.Context) Result { return Result{ID: id, Status: s, Detail: "said"} }
	}
	silent := func(context.Context) Result { return Result{ID: "silent"} }
	looks := Looks{
		Phone:   []Look{silent, said("phone", Fail)},
		Address: []Look{said("tunnel", OK), said("panel-address", Fail), silent},
		Backups: []Look{said("no-backup", Warn)},
	}
	host := []string{"binder", "dma-heap", "docker", "cgroup-v2", "nft-tproxy", "memory"}
	want := map[string][]string{
		bundle.TopicPhone:   append([]string{"phone"}, host...),
		bundle.TopicAddress: {"panel-address", "tunnel"},
		bundle.TopicOther:   append([]string{"no-backup"}, host...),
	}
	for _, topic := range append(bundle.Topics(), "weather") {
		got := ForTopic(t.Context(), hostProbe{}, topic, looks)
		var ids []string
		about := tickets.About{}
		for i, r := range got {
			ids = append(ids, r.ID)
			about.Checks = append(about.Checks, tickets.CheckResult{ID: r.ID, Result: string(r.Status)})
			if i > 0 && worst(got[i-1].Status) > worst(r.Status) {
				t.Errorf("%s: %s stands behind something better", topic, r.ID)
			}
			if !slices.Contains(tickets.Results(), string(r.Status)) {
				t.Errorf("%s: a letter cannot say %q", r.ID, r.Status)
			}
		}
		if len(about.Checks) > maxChecks {
			t.Errorf("%s has %d checks", topic, len(about.Checks))
		}
		slices.Sort(ids)
		slices.Sort(want[topic])
		if !slices.Equal(ids, want[topic]) {
			t.Errorf("%s: %v, want %v", topic, ids, want[topic])
		}
	}
}
