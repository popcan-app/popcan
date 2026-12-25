package upkeep_test

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/upkeep"
)

func TestOneJobRunsAloneAndEveryJobKeepsItsLastEnd(t *testing.T) {
	t.Parallel()
	f := newFixture(t, at(16, 12, 0), upkeep.Default())
	f.svc.Add(f.job("apps", upkeep.Outcome{Count: 2}, nil, time.Minute))
	f.svc.Add(f.job("cleanup", upkeep.Outcome{}, errors.New("broken"), time.Minute))
	f.svc.Add(f.job("phoneCopy", upkeep.Outcome{Status: upkeep.Skipped, Code: upkeep.CodeNoSpace}, nil, time.Minute))
	f.svc.Add(f.job("blocklists", upkeep.Outcome{Status: upkeep.Skipped, Code: "phone-off"}, nil, time.Minute))
	f.start(t)
	f.clk.sleeping(t)
	if st := f.svc.Status(t.Context()); len(st.Jobs) != 4 || st.Jobs[0].Last != nil || st.Failed != 0 {
		t.Fatalf("%+v", st)
	}
	if err := f.svc.RunNow(t.Context(), "nothing"); !errors.Is(err, upkeep.ErrNoJob) {
		t.Fatal(err)
	}
	if err := f.svc.RunNow(t.Context(), ""); err != nil {
		t.Fatal(err)
	}
	f.got(t, "apps", "cleanup", "phoneCopy", "blocklists")
	f.clk.sleeping(t)
	if err := f.svc.RunNow(t.Context(), "cleanup"); err != nil {
		t.Fatal(err)
	}
	f.got(t, "cleanup")
	f.clk.sleeping(t)
	st := f.svc.Status(t.Context())
	if len(f.ran) != 0 || len(st.Last.Entries) != 1 || !st.Last.ByOwner {
		t.Fatalf("%+v", st.Last)
	}
	if st.Failed != 2 || st.Jobs[0].Last == nil || st.Jobs[0].Last.Count != 2 || st.Jobs[1].Last.Ended != st.Last.Entries[0].Ended {
		t.Fatalf("%+v", st)
	}
}

func TestOneJobStartedOftenLeavesTheEndsOfTheOthers(t *testing.T) {
	t.Parallel()
	f := newFixture(t, at(16, 12, 0), upkeep.Default())
	f.svc.Add(f.job("apps", upkeep.Outcome{Count: 2}, nil, time.Minute))
	f.svc.Add(f.job("cleanup", upkeep.Outcome{}, errors.New("broken"), time.Minute))
	f.start(t)
	f.clk.sleeping(t)
	for i := range 8 {
		job := "apps"
		if i == 0 {
			job = "cleanup"
		}
		if err := f.svc.RunNow(t.Context(), job); err != nil {
			t.Fatal(err)
		}
		f.got(t, job)
		f.clk.sleeping(t)
	}
	if st := f.svc.Status(t.Context()); st.Failed != 1 || st.Jobs[1].Last == nil {
		t.Fatalf("%+v", st)
	}
}

func TestAPIStartsOneJob(t *testing.T) {
	t.Parallel()
	e := apitest.New(t)
	f := newFixture(t, at(16, 12, 0), upkeep.Default())
	f.svc.Add(f.job("cleanup", upkeep.Outcome{}, nil, 0))
	upkeep.Register(e.API, f.svc)
	e.Start()
	e.Owner()
	if c, _ := e.Do(http.MethodPost, "/api/v1/upkeep/run", `{"job":"nothing"}`); c != http.StatusUnprocessableEntity {
		t.Fatal(c)
	}
	if c, _ := e.Do(http.MethodPost, "/api/v1/upkeep/run", `{"job":"cleanup"}`); c != http.StatusNoContent {
		t.Fatal(c)
	}
}
