package app

import (
	"context"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/textcap"
)

const maxAgentLogs = 1000

type agentLogs struct{ m *fleet.Manager }

func (l agentLogs) Read(ctx context.Context, id string, q agenttools.LogQuery) (agenttools.LogResult, error) {
	if q.Package != "" && !agenttools.ValidPackage(q.Package) {
		return agenttools.LogResult{}, agenttools.ErrInvalid
	}
	dq := deviceapi.LogQuery{Package: q.Package, Level: q.Level, Tags: q.Tags, Since: q.Since, Max: q.Max}
	if dq.Max <= 0 || dq.Max > maxAgentLogs {
		dq.Max = min(max(dq.Max, 200), maxAgentLogs)
	}
	if dq.Validate() != nil {
		return agenttools.LogResult{}, agenttools.ErrInvalid
	}
	out := agenttools.LogResult{Entries: []agenttools.LogEntry{}}
	err := mapDeviceErr(l.m.Do(ctx, id, func(c *deviceapi.Client) error {
		if !c.Hello().Has(deviceapi.FeatureLogs) {
			return agenttools.ErrUnsupported
		}
		res, err := c.LogsRead(ctx, dq)
		if err != nil {
			return err
		}
		out.Truncated = res.Truncated
		for _, e := range res.Entries {
			out.Entries = append(out.Entries, agenttools.LogEntry{Time: e.Time, PID: e.PID, Level: e.Level, Tag: textcap.Line(e.Tag, 64), Message: textcap.Line(e.Message, 1000)})
		}
		return nil
	}))
	if err != nil {
		return agenttools.LogResult{}, err
	}
	return out, nil
}
