package podman

import (
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// films is an app with a page of each of its services but the last.
func films() spec.Plan {
	p := once("films", &spec.Web{Service: "web", Port: 80, Path: "/"}, spec.RestartUnasked)
	series, loads, job := p.Services[0], p.Services[0], p.Services[0]
	series.Name, loads.Name, job.Name = "series", "loads", "job"
	p.Services, p.Order = append(p.Services, series, loads, job), []string{"web", "series", "loads", "job"}
	p.Pages = []spec.Page{{Service: "series", Port: 8989, Title: "Series"}, {Service: "loads", Port: 8080, Title: "Loads", Host: "sabnzbd"}}
	return p
}

func TestThePipeLeadsToEachPageOfAnApp(t *testing.T) {
	t.Parallel()
	r, p := offline(t, t.TempDir()), films()
	if got := r.pipe(p, "m", "own").Command; len(got) < 4 || !slices.Equal(got[len(got)-4:], []string{pipeDir + "/pipe", "web:80", "series:8989", "loads:8080"}) {
		t.Error(got)
	}
}

func TestAnAppIsWellWhenAllOfItsPagesAre(t *testing.T) {
	t.Parallel()
	r, _ := watched(t, films())
	r.turnOf(t, "films")
	all := func(state run.State) {
		for _, name := range []string{"web", "series", "loads", "job"} {
			r.set(r.one(r.live("films"), name), func(s *service) { s.state = state })
		}
	}
	for _, x := range []struct {
		service     string
		state, want run.State
	}{
		{"", "", run.Healthy},
		{"web", run.Failing, run.Failing},
		{"series", run.Failing, run.Failing},
		{"loads", run.Starting, run.Starting},
		{"job", run.Failing, run.Healthy},
	} {
		all(run.Healthy)
		if x.service != "" {
			r.set(r.one(r.live("films"), x.service), func(s *service) { s.state = x.state })
		}
		s := r.stateOf(t, "films")
		if s.State != x.want {
			t.Errorf("%s is %s: %s", x.service, x.state, s.State)
		}
		for _, one := range s.Services {
			if want := map[bool]run.State{true: x.state, false: run.Healthy}[one.Service == x.service]; one.State != want {
				t.Errorf("%s is %s: %s is %s", x.service, x.state, one.Service, one.State)
			}
		}
	}
}

func TestAPageThatCrashesLeavesTheOthersRunning(t *testing.T) {
	t.Parallel()
	r, e := watched(t, films())
	now := time.Now()
	r.c.Now = func() time.Time { return now }
	for range manyEnds {
		r.turnOf(t, "films")
		e.ends("films", "web", 1)
		r.turnOf(t, "films")
		now = now.Add(time.Minute)
	}
	x := r.record("films")
	if !x.Wanted || !x.lost("web") {
		t.Fatalf("%+v", x)
	}
	for _, name := range []string{"series", "loads", "job"} {
		if !e.all[named("films", "m", name)].runs() {
			t.Error("stopped with the other page:", name)
		}
	}
	if s := r.stateOf(t, "films"); s.State != run.Failing || s.Why != run.WhyEnded {
		t.Errorf("%+v", s)
	}
}

func TestACopyLeavesOutTheFoldersOfAPartThatIsOff(t *testing.T) {
	t.Parallel()
	own := func(names ...string) (out []spec.Folder) {
		for _, n := range names {
			out = append(out, spec.Folder{Kind: spec.Own, Name: n})
		}
		return out
	}
	p := spec.Plan{App: "one", Folders: own("data", "thumbs"), Copies: spec.Copies{Folders: []spec.FolderCopy{
		{Folder: "thumbs", Take: "skip"}, {Folder: "models", Take: "skip"}, {Folder: "faces", Take: "include"}, {Folder: "data/cache", Take: "skip"},
	}}}
	if got := leftOut(p); !slices.Equal(got, []string{"data/cache", "models", "thumbs"}) {
		t.Error(got)
	}
	p.Copies.Folders = append(p.Copies.Folders, spec.FolderCopy{Folder: "models/named", Take: "include"})
	if got := leftOut(p); slices.Contains(got, "models") {
		t.Error("a folder of the same part that belongs into the copy would be lost", got)
	}
	p.Copies.Folders = p.Copies.Folders[:4]
	p.Folders = own("data", "models/kept")
	if got := leftOut(p); slices.Contains(got, "models") {
		t.Error("a folder that belongs into the copy would be lost", got)
	}
}
