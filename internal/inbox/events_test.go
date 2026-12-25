package inbox

import (
	"testing"

	"github.com/popcan-app/popcan/internal/agentpolicy"
)

func TestWhoCalledIsHeldBackFromAgents(t *testing.T) {
	t.Parallel()
	it := InboxItem{Source: "system", Title: "Missed call", Body: "Mira Okafor (+15550142) called Home.", Conversation: "tc_1"}
	for read, words := range map[string]bool{agentpolicy.ReadNothing: false, agentpolicy.ReadCodes: false, agentpolicy.ReadAll: true} {
		got, listed := it.ForAgents(agentpolicy.Policy{Working: true, Read: read})
		if !listed || got.Title != it.Title || (got.Body != "") != words || (got.Conversation != "") != words || got.Withheld == words {
			t.Errorf("%s: %v %+v", read, listed, got)
		}
	}
}
