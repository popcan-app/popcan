package inbox

import (
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agentpolicy"
	"github.com/popcan-app/popcan/internal/store/db"
)

func TestARequestToSendAMailIsKnownByItsForm(t *testing.T) {
	t.Parallel()
	const mail = "From: me@example.com\nTo: bo@example.net\nSubject: Dinner\n\nHello"
	for name, c := range map[string]struct {
		row  db.InboxItem
		hide bool
	}{
		"mail":            {db.InboxItem{Kind: "approval", Asker: "mail", Details: mail}, true},
		"of a skill":      {db.InboxItem{Kind: "approval", Asker: "asks", Details: mail}, true},
		"already deleted": {db.InboxItem{Kind: "approval", Asker: "asks", Details: "From: me@example.com\nTo: bo@example.net" + forgotMail}, true},
		"a payment":       {db.InboxItem{Kind: "approval", Asker: "asks", Details: "To: a shop"}, false},
		"an SMS":          {db.InboxItem{Kind: "approval", Asker: "asks", Details: "From Home (+15550100)"}, false},
	} {
		c.row.Source, c.row.Title, c.row.Ask = "agent", "Send mail to bo@example.net", `{"to":"bo@example.net","effect":"Sends this mail to bo@example.net."}`
		got, listed := toItem(c.row).ForAgents(agentpolicy.Policy{Working: true, Read: agentpolicy.ReadCodes})
		if b := jsonOf(got); !listed || strings.Contains(b, "bo@") == c.hide || got.Withheld != c.hide {
			t.Errorf("%s: %s", name, b)
		}
	}
}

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
