package serverapps

import "github.com/popcan-app/popcan/internal/serverapps/spec"

func (m *Manager) about(_ spec.Plan) ServerAppAbout {
	return ServerAppAbout{Does: []string{}, Reach: []ServerAppReach{}}
}
