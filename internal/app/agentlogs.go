package app

import (
	"context"
	"slices"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/deviceerr"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/textcap"
)

const maxAgentLogs = 1000

type agentLogs struct{ m deviceDoer }

func (l agentLogs) Read(ctx context.Context, q agenttools.LogQuery) (agenttools.LogResult, error) {
	if q.Package != "" && !agenttools.ValidPackage(q.Package) || !deviceapi.ValidProfileUser(q.Profile) {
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
	err := deviceerr.Map(l.m.Do(ctx, func(c *deviceapi.Client) error {
		if !c.Hello().Has(deviceapi.FeatureLogs) {
			return agenttools.ErrUnsupported
		}
		if q.Profile > 0 && q.Package != "" {
			uid, err := copyUID(ctx, c, q.Package, q.Profile)
			if err != nil {
				return err
			}
			dq.Package, dq.UID = "", &uid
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

func copyUID(ctx context.Context, c *deviceapi.Client, pkg string, user int) (int, error) {
	uids, err := c.NetUIDs(ctx)
	if err != nil {
		return 0, err
	}
	for _, u := range uids {
		if u.UID/100000 == user && slices.Contains(u.Packages, pkg) {
			return u.UID, nil
		}
	}
	return 0, agenttools.ErrNotFound
}
