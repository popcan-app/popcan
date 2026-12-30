package app

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/toolbox"
)

type featuredPhone struct{ *fake.Devices }

func (p featuredPhone) Status(ctx context.Context) (agenttools.DeviceStatus, error) {
	st, err := p.Devices.Status(ctx)
	for i := range 90 {
		st.Features = append(st.Features, fmt.Sprintf("featureOfPhone%02d", i))
	}
	return st, err
}

// TestWhatAnAgentReadsStaysSmall keeps ceilings on what goes into a model's context. Raise one only for words a model needs.
func TestWhatAnAgentReadsStaysSmall(t *testing.T) {
	t.Parallel()
	a := buildWithSkills(t)
	owner := toolbox.Caller{Kind: "owner", ID: "owner", Can: func(string) bool { return true }}
	under := func(what string, got, limit int) {
		t.Helper()
		t.Logf("%-32s %6d of %6d", what, got, limit)
		if got > limit {
			t.Errorf("%s: %d bytes, at most %d", what, got, limit)
		}
	}
	size := func(groups ...string) (words, schemas int) {
		for _, tl := range a.Agents.Box.List(owner, groups...) {
			words, schemas = words+len(tl.Description), schemas+len(tl.Schema)
			if l := len(tl.Description) + len(tl.Schema); l > 7600 || l > 2300 && tl.Name != "wallet_upsert" && tl.Name != "wallet_offers_set" {
				t.Errorf("%s takes %d bytes", tl.Name, l)
			}
		}
		return words, schemas
	}
	words, schemas := size()
	under("descriptions, base set", words, 28500)
	under("schemas, base set", schemas, 53500)
	words, schemas = size(toolbox.GroupSkill)
	under("descriptions, with skills", words, 34700)
	under("schemas, with skills", schemas, 64600)

	under("base rules", len(agent.PopcanRules), 3950)
	under("skill guide", len(skills.Guide), 3400)
	under("declarations, for the compiler", len(skills.Declarations), 84000)
	under("index of the types", len(skills.TypesIndex()), 7800)

	call := func(b *toolbox.Box, tool, args string) string {
		t.Helper()
		res, err := b.Call(t.Context(), owner, tool, json.RawMessage(args))
		if err != nil {
			t.Fatal(tool, err)
		}
		return res.Text
	}
	under("workspace guide", len(call(a.Agents.Box, "workspace_read", `{"path":"AGENTS.md"}`)), 7800)
	under("workspace_tree", len(call(a.Agents.Box, "workspace_tree", `{}`)), 2600)
	box, err := toolbox.Default(toolbox.Deps{Devices: featuredPhone{fake.New()}})
	if err != nil {
		t.Fatal(err)
	}
	under("device_status", len(call(box, "device_status", `{}`)), 300)
}
