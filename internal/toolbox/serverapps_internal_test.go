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
	return serverapps.ServerAppDetail{Places: []serverapps.ServerAppPlace{{Machine: "m_1", Name: "Attic"}}}, nil
}

func TestAnAgentDoesNotSeeTheMachinesOfTheOwner(t *testing.T) {
	t.Parallel()
	tools := serverTools(Deps{ServerApps: func(context.Context) serverapps.Service { return placedApps{} }})
	res, err := tools[0].Call(t.Context(), Caller{}, json.RawMessage(`{"app":"notes"}`))
	if err != nil || !strings.Contains(res.Text, `"places":[]`) || strings.Contains(res.Text, "Attic") {
		t.Fatal(res.Text, err)
	}
}
