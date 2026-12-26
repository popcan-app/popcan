package serverapps

import (
	"context"
	"time"
)

// Hook is called before, during and after every step of a job, and of going back, which is the step back.
func (m *Manager) Hook(f func(step Step, when string)) { m.hook = f }

func (m *Manager) Wait(f func(ctx context.Context, d time.Duration) error) { m.wait = f }

func (m *Manager) Look(ctx context.Context) bool { return m.look(ctx) }
