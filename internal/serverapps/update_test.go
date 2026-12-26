package serverapps_test

import (
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/store/db"
)

// A kind that is built leaves the list and gets a scene.
var (
	updateScenes    []scene
	updatesNotBuilt = map[serverapps.JobKind]func(r *rig) (serverapps.ServerJob, error){
		serverapps.Update: func(r *rig) (serverapps.ServerJob, error) {
			return r.m.Update(r.t.Context(), app, serverapps.ServerAppUpdate{Plan: r.row().Plan}, owner)
		},
		serverapps.Downgrade: func(r *rig) (serverapps.ServerJob, error) {
			if err := r.st.Q.WayBackPut(r.t.Context(), db.WayBackPutParams{
				Job: "sjob_update", Thing: "app:" + app, Kind: serverapps.WayUpdate, Placement: 1, Plan: r.row().Plan, Copy: "c1", LeftAt: r.clock().Unix(), DeleteAt: r.clock().Add(serverapps.KeepsBack).Unix(),
			}); err != nil {
				return serverapps.ServerJob{}, err
			}
			return r.m.GoBack(r.t.Context(), app, owner)
		},
	}
)
