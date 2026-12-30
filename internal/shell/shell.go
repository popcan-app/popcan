package shell

import (
	"context"
	"math"
	"net/http"
	"slices"
	"strings"
	"sync"
	"syscall"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

type Run struct {
	ID       string   `json:"id"`
	Skill    string   `json:"skill"`
	Agent    string   `json:"agent"`
	Display  int      `json:"display"`
	Profile  int      `json:"profile,omitempty"`
	App      string   `json:"app,omitempty"`
	Steps    []Step   `json:"steps"`
	Total    int      `json:"total,omitempty"`
	Status   string   `json:"status" enum:"running,done,failed,waiting"`
	Position string   `json:"position,omitempty"`
	Time     string   `json:"time,omitempty"`
	Tags     []string `json:"tags,omitempty"`
}

type Step struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Detail string `json:"detail,omitempty"`
}

type Activity struct {
	Live      []Run `json:"live"`
	Queued    []Run `json:"queued"`
	Scheduled []Run `json:"scheduled"`
}

// RecentTask is one row of the panel's list of tasks: a chat with the agent, or a run of a skill.
type RecentTask struct {
	ID    string `json:"id"`
	Kind  string `json:"kind" enum:"chat,run"`
	Title string `json:"title" doc:"The title of the chat, or the task or function that ran; untrusted display text"`
	State string `json:"state" enum:"live,waiting,queued,failed,stopped,done" doc:"waiting is for the owner, queued for a free place"`
	At    int64  `json:"at" doc:"Unix seconds of the last change"`
	Task  string `json:"task,omitempty" doc:"The scheduled task a run belongs to"`
	Skill string `json:"skill,omitempty" doc:"The skill a run belongs to"`
}

type Status struct {
	ServerName  string            `json:"serverName"`
	Host        string            `json:"host"`
	Running     bool              `json:"running"`
	Agents      int               `json:"agents"`
	Phone       string            `json:"phone" enum:"on,starting,off,failed" doc:"How the phone is; failed also when it runs but does not answer"`
	PhoneAway   string            `json:"phoneAway,omitempty" enum:"line,version,replaced,moved" doc:"Only while the machine the phone is on does not do what Popcan says, as in Device.away; phone is then of no use"`
	FreeBytes   int64             `json:"freeBytes"`
	DiskBytes   int64             `json:"diskBytes"`
	LowSpace    bool              `json:"lowSpace" doc:"The disk of the data directory is fuller than retention.diskPercent"`
	Tasks       []RecentTask      `json:"tasks" doc:"The latest chats and runs, newest first, with everything that still goes on (owner only)"`
	Counts      map[string]int    `json:"counts" doc:"A token gets only the counts of what it may read"`
	Activity    Activity          `json:"activity" doc:"A token gets the chats with agent.read, the tasks with tasks.read and the runs it started with skills.read"`
	Version     string            `json:"version"`
	Look        string            `json:"look"`
	Prefs       map[string]string `json:"prefs,omitempty"`
	Helper      string            `json:"helper,omitempty" enum:"view,control" doc:"A helper sees the phone now through a help link, and whether they can act (owner only)"`
	TasksFailed bool              `json:"tasksFailed,omitempty" doc:"The chats or runs could not be read, so tasks is not all"`
	Storage     bool              `json:"storage,omitempty" doc:"Buckets for server apps are built and on, so the panel shows their section"`
	Alerts      []Alert           `json:"alerts,omitempty" doc:"Calls, alarms and important notifications of the last two minutes, while a11y.visualAlerts is on (owner only)"`
}

// Alert is something on the phone that wants to be seen at once: the panel flashes and shows a banner.
type Alert struct {
	ID    string `json:"id"`
	Kind  string `json:"kind" enum:"call,alarm,important"`
	App   string `json:"app,omitempty" doc:"The app's name, display text only"`
	Title string `json:"title,omitempty" doc:"The title of the notification, untrusted display text"`
	At    int64  `json:"at" doc:"Unix milliseconds"`
}

type Source interface {
	Contribute(ctx context.Context, s *Status)
}

type SourceFunc func(ctx context.Context, s *Status)

func (f SourceFunc) Contribute(ctx context.Context, s *Status) { f(ctx, s) }

// Sees says whether whoever asks for the status may read what scope guards.
func Sees(ctx context.Context, scope string) bool {
	p, ok := api.PrincipalFrom(ctx)
	return ok && p.Can(scope)
}

type Registry struct {
	mu      sync.Mutex
	sources []Source
	dataDir string
	name    func(context.Context) string
	version string
}

func New(dataDir, version string, name func(context.Context) string) *Registry {
	return &Registry{dataDir: dataDir, name: name, version: version}
}

func (r *Registry) Add(s Source) {
	r.mu.Lock()
	r.sources = append(r.sources, s)
	r.mu.Unlock()
}

func (r *Registry) Status(ctx context.Context, host string) Status {
	st := Status{
		ServerName: r.name(ctx), Host: host, Counts: map[string]int{}, Version: r.version, Phone: "off", Tasks: []RecentTask{},
		Activity: Activity{Live: []Run{}, Queued: []Run{}, Scheduled: []Run{}},
	}
	var fs syscall.Statfs_t
	if r.dataDir != "" && syscall.Statfs(r.dataDir, &fs) == nil {
		st.FreeBytes = int64(min(fs.Bavail*uint64(fs.Bsize), math.MaxInt64))
		st.DiskBytes = int64(min(fs.Blocks*uint64(fs.Bsize), math.MaxInt64))
	}
	r.mu.Lock()
	srcs := slices.Clone(r.sources)
	r.mu.Unlock()
	for _, s := range srcs {
		s.Contribute(ctx, &st)
	}
	slices.SortStableFunc(st.Activity.Live, func(a, b Run) int { return strings.Compare(a.ID, b.ID) })
	return st
}

func Register(s *api.Server, r *Registry) {
	api.Register(s, api.Scoped(huma.Operation{OperationID: "shell-status", Method: http.MethodGet, Path: "/api/v1/shell", Summary: "Counts, activity and status for the window shell", Tags: []string{"Shell"}}, "shell.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body Status }, error) {
			return &struct{ Body Status }{Body: r.Status(ctx, api.RequestFrom(ctx).Host)}, nil
		})
}
