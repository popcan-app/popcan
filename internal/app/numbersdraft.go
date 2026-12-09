package app

import (
	"context"
	"strings"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/numbers"
	"github.com/popcan-app/popcan/internal/usage"
)

const numbersDraftTokens = 400

type numbersDrafter struct{ a *App }

func (d numbersDrafter) Draft(ctx context.Context, system, prompt string) (string, error) {
	ag := d.a.Agents.Agent
	if ag == nil {
		return "", numbers.ErrNoAgent
	}
	_, p, err := ag.Ready(ctx, "")
	if err != nil {
		return "", numbers.ErrNoAgent
	}
	resp, err := p.Provider.Complete(ctx, agent.Request{
		Model: p.Model, System: system, MaxTokens: numbersDraftTokens,
		Messages: []agent.Message{{Role: "user", Content: []agent.Block{{Type: agent.BlockText, Text: prompt}}}},
	})
	if err != nil {
		return "", numbers.ErrDraft
	}
	if d.a.Agents.Usage != nil {
		_ = d.a.Agents.Usage.RecordTokens(context.WithoutCancel(ctx), usage.Tokens{
			Provider: p.Provider.Name(), Model: p.Model, Source: "numbers", SourceID: "draft", Label: "SMS draft",
			Input: resp.Usage.Input + resp.Usage.CacheWrite, Output: resp.Usage.Output, Cached: resp.Usage.CacheRead,
		})
	}
	var b strings.Builder
	for _, blk := range resp.Content {
		if blk.Type == agent.BlockText {
			b.WriteString(blk.Text)
		}
	}
	return b.String(), nil
}
