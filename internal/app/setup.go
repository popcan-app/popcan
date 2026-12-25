package app

import (
	"context"
	"runtime"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/doctor"
	"github.com/popcan-app/popcan/internal/setup"
)

func (a *App) serverFit(context.Context) doctor.Fit {
	free, err := a.diskFree()
	return doctor.Fits(doctor.Host(), runtime.NumCPU(), free, err == nil)
}

func (a *App) wireSetup() {
	setup.Register(a.API, setup.New(setup.Options{Q: a.Store.Q, Now: time.Now, Fleet: a.Fleet, Agreements: a.Agreements, Connected: a.agentConnected}))
}

// agentConnected looks only at the kind of agent the owner chose in the setup. A model whose last try failed cannot work.
func (a *App) agentConnected(ctx context.Context, answer string) (bool, error) {
	list, err := a.Agents.Agent.Connections(ctx)
	if err != nil {
		return false, err
	}
	for _, c := range list {
		if answer == setup.AgentApp && c.Kind == agent.KindExternal && c.State == "ready" || c.Kind == agent.KindModel && c.Provider == answer && (c.TestOK || c.TestedAt == 0) {
			return true, nil
		}
	}
	return false, nil
}
