package serverapps

import (
	"context"
	"time"

	"github.com/popcan-app/popcan/internal/store/db"
)

// Hook is called before, during and after every step of a job, and of going back, which is the step back.
func (m *Manager) Hook(f func(step Step, when string)) { m.hook = f }

func (m *Manager) Wait(f func(ctx context.Context, d time.Duration) error) { m.wait = f }

func (m *Manager) Look(ctx context.Context) bool { return m.look(ctx) }

func (m *Manager) Browse(ctx context.Context) { m.browse(ctx) }

func (m *Manager) FollowAddresses(ctx context.Context) { m.followAddresses(ctx, false) }

func NextTag(tags []string, now string, big bool) string { return nextTag(tags, now, big) }

func (m *Manager) CleanUp(ctx context.Context) { m.cleanUp(ctx) }

func (m *Manager) MarkLost(ctx context.Context, r db.ServerApp) error { return m.markLost(ctx, r) }

var About = about

var Unpack = unpack
