//go:build it

package app

import (
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/appinstall"
)

func (s *itServer) installFrom(t *testing.T, path, pkg string) {
	t.Helper()
	var f appinstall.AppFile
	s.ok(t, http.MethodPost, "/api/v1/files/install", `{"path":"`+path+`"}`, &f)
	if !f.Installable || f.Package != pkg {
		t.Fatalf("%+v", f)
	}
	var j appinstall.AppJob
	s.ok(t, http.MethodPost, "/api/v1/apps/files/"+f.ID+"/install", "{}", &j)
	eventually(t, pkg+" is installed", 5*time.Minute, func() bool {
		var jobs appinstall.AppJobs
		s.ok(t, http.MethodGet, "/api/v1/apps/jobs", "", &jobs)
		i := slices.IndexFunc(jobs.Last, func(x appinstall.AppJob) bool { return x.ID == j.ID })
		if i >= 0 && jobs.Last[i].Status != appinstall.Done {
			t.Fatalf("%+v", jobs.Last[i])
		}
		return i >= 0
	})
}
