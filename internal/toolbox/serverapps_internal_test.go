package toolbox

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps"
)

type placedApps struct{ serverapps.Service }

func (placedApps) Get(context.Context, string) (serverapps.ServerAppDetail, error) {
	card := &serverapps.ServerAppCard{Kind: serverapps.CardFile, Says: "words of a stranger"}
	words := []string{"steps of a stranger"}
	return serverapps.ServerAppDetail{Steps: words, Know: words, GoesWith: []serverapps.ServerAppGoesWith{{Text: words[0]}}, Include: []serverapps.ServerAppInclude{{ID: "mail", Text: words[0]}}, First: true, Card: card, QR: []string{"0110"}, Places: []serverapps.ServerAppPlace{{Machine: "m_1", Name: "Attic"}}}, nil
}

func TestAnAgentDoesNotSeeWhatIsTheOwnersAlone(t *testing.T) {
	t.Parallel()
	tools := serverTools(Deps{ServerApps: func(context.Context) serverapps.Service { return placedApps{} }})
	res, err := tools[0].Call(t.Context(), Caller{}, json.RawMessage(`{"app":"notes"}`))
	if err != nil || !strings.Contains(res.Text, `"places":[]`) || !strings.Contains(res.Text, `"id":"mail"`) || strings.Contains(res.Text, "Attic") {
		t.Fatal(res.Text, err)
	}
	for _, not := range []string{"stranger", "0110", `"first"`} {
		if strings.Contains(res.Text, not) {
			t.Errorf("an agent reads %s", not)
		}
	}
}
