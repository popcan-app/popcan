package serverapps_test

import (
	"github.com/popcan-app/popcan/internal/serverapps"
)

// A kind that is built leaves the list and gets a scene.
var (
	copyScenes     []scene
	copiesNotBuilt = map[serverapps.JobKind]func(r *rig) (serverapps.ServerJob, error){
		serverapps.Copy: func(r *rig) (serverapps.ServerJob, error) { return r.m.Copy(r.t.Context(), app, agent) },
		serverapps.Restore: func(r *rig) (serverapps.ServerJob, error) {
			return r.m.Restore(r.t.Context(), app, serverapps.ServerAppRestore{Copy: "c1"}, owner)
		},
	}
)
