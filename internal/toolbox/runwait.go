package toolbox

import (
	"context"
	"encoding/json"
	"time"

	"github.com/popcan-app/popcan/internal/cards"
	"github.com/popcan-app/popcan/internal/digest"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/textcap"
	"github.com/popcan-app/popcan/internal/work"
)

const (
	defaultRunWait = time.Minute
	maxRunWait     = 170 * time.Second
	seqBase        = 1000
	maxSeq         = seqBase*seqBase*seqBase - 1
	progressItems  = 30
	progressLog    = 300
	screenLines    = 80
	screenTimeout  = 5 * time.Second
	waitHint       = "the run goes on: call runs_wait with run and since=seq; do not poll runs_get or screenshots"
	liteWaitHint   = "the run goes on: call runs_wait with run and since=seq"
)

func active(r runs.SkillRun) bool {
	return r.Status == runs.StatusQueued || r.Status == runs.StatusRunning
}

// seqOf packs how many steps, log lines and checkpoints a caller has seen; each is capped
// below seqBase by runs and skills.
func seqOf(steps, logs, marks int) int {
	return min(steps, seqBase-1)*seqBase*seqBase + min(logs, seqBase-1)*seqBase + min(marks, seqBase-1)
}

func splitSeq(n int) (steps, logs, marks int) {
	return n / (seqBase * seqBase), n / seqBase % seqBase, n % seqBase
}

type runProgress struct {
	Seq         int               `json:"seq"`
	Steps       []runs.RunStep    `json:"steps,omitempty"`
	Logs        []scripthost.Line `json:"logs,omitempty"`
	Checkpoints []skills.Mark     `json:"checkpoints,omitempty"`
	Omitted     int               `json:"omitted,omitempty"`
}

func newer[T any](all []T, seen int, omitted *int) []T {
	if seen >= len(all) {
		return nil
	}
	out := all[seen:]
	if len(out) > progressItems {
		*omitted += len(out) - progressItems
		out = out[len(out)-progressItems:]
	}
	return out
}

func (d Deps) progress(ctx context.Context, r runs.SkillRun, since int) runProgress {
	marks := []skills.Mark{}
	if r.Work != "" {
		marks = d.Skills.RunMarks(ctx, r.Work, r.ID)
	}
	s, l, m := splitSeq(since)
	p := runProgress{Seq: seqOf(len(r.Steps), len(r.Logs), len(marks))}
	p.Steps = newer(r.Steps, s, &p.Omitted)
	p.Checkpoints = newer(marks, m, &p.Omitted)
	for _, line := range newer(r.Logs, l, &p.Omitted) {
		line.Text = textcap.Line(line.Text, progressLog)
		p.Logs = append(p.Logs, line)
	}
	return p
}

const finishedLogs = 10

// lastLogs are the last log lines of a finished run, so a caller reads why without runs_wait.
func lastLogs(r runs.SkillRun) ([]scripthost.Line, int) {
	if active(r) || len(r.Logs) == 0 {
		return nil, 0
	}
	from := max(len(r.Logs)-finishedLogs, 0)
	out := make([]scripthost.Line, 0, len(r.Logs)-from)
	for _, l := range r.Logs[from:] {
		l.Text = textcap.Line(l.Text, progressLog)
		out = append(out, l)
	}
	return out, from
}

func elapsed(r runs.SkillRun) int64 {
	if r.StartedAt == 0 {
		return 0
	}
	end := r.FinishedAt
	if end == 0 {
		end = time.Now().Unix()
	}
	return max(end-r.StartedAt, 0)
}

// screen is the run's display as text, read only inside the run's own work so it never
// queues behind the run's lease, and only while the owner lets agents read screen text.
func (d Deps) screen(ctx context.Context, r runs.SkillRun) []string {
	w, ok := work.From(ctx)
	if !ok || r.Work == "" || w.ID != r.Work || !d.screenText(ctx) {
		return nil
	}
	sctx, cancel := context.WithTimeout(ctx, screenTimeout)
	defer cancel()
	root, err := d.Devices.UITree(sctx, r.Display)
	if err != nil {
		return nil
	}
	lines := digest.Screen(root, true)
	if len(lines) > screenLines {
		lines = append(lines[:screenLines], "[more nodes omitted]")
	}
	return lines
}

type runWaitView struct {
	Run        string          `json:"run"`
	Ref        string          `json:"ref"`
	Status     string          `json:"status"`
	Work       string          `json:"work,omitempty"`
	Result     json.RawMessage `json:"result,omitempty"`
	Error      string          `json:"error,omitempty"`
	Failure    *skills.Failure `json:"failure,omitempty"`
	RanSeconds int64           `json:"ranSeconds"`
	runProgress
	Screen []string `json:"screen,omitempty"`
	Next   string   `json:"next,omitempty"`
	// ContinuedFrom is the run the caller asked about, when it went on as this one after the owner answered.
	ContinuedFrom string `json:"continuedFrom,omitempty"`
	// Requests are what the run waits for the owner to answer.
	Requests []runRequest `json:"requests,omitempty"`
}

const (
	ownerPoll   = 2 * time.Second
	askedHint   = "the owner is asked (Inbox, or the link in requests); to show it as a card here call ask_owner with request; the phone is free, and the run goes on by itself after the answer without repeating finished steps: call runs_wait with run, do not call the function again"
	waitingHint = "the owner is asked to sign in (Inbox); the phone is free, and the run goes on by itself after the answer without repeating finished steps: call runs_wait with run, do not call the function again"
)

func (d Deps) waitingNext(ctx context.Context, r runs.SkillRun) string {
	if r.Status != runs.StatusWaiting {
		return ""
	}
	if len(d.requestsOf(ctx, r)) > 0 {
		return askedHint
	}
	return waitingHint
}

// follow waits for a run that waits for the owner, then for the one it goes on as.
func (d Deps) follow(ctx context.Context, r runs.SkillRun, wait time.Duration) (runs.SkillRun, error) {
	end := time.Now().Add(wait)
	for ctx.Err() == nil {
		left := time.Until(end)
		var err error
		switch {
		case r.Status == runs.StatusContinued && r.ContinuedAs != "":
			if r, err = d.Runs.Get(ctx, r.ContinuedAs); err != nil {
				return r, err
			}
			continue
		case active(r) && left > 0:
			r, err = d.Runs.Wait(ctx, r.ID, left)
		case r.Status == runs.StatusWaiting && left > 0:
			t := time.NewTimer(min(left, ownerPoll))
			select {
			case <-t.C:
			case <-ctx.Done():
				t.Stop()
				return r, ctx.Err()
			}
			r, err = d.Runs.Get(ctx, r.ID)
		default:
			return r, nil
		}
		if err != nil {
			return r, err
		}
	}
	return r, nil
}

func (d Deps) waitView(ctx context.Context, r runs.SkillRun, since int) runWaitView {
	v := runWaitView{
		Run: r.ID, Ref: r.Ref, Status: r.Status, Work: r.Work, Result: r.Result, Error: r.Error, Failure: r.Failure,
		RanSeconds: elapsed(r), runProgress: d.progress(ctx, r, since),
	}
	v.Next, v.Requests = d.waitingNext(ctx, r), d.requestsOf(ctx, r)
	if active(r) {
		v.Next = waitHint
		if r.Status == runs.StatusRunning {
			v.Screen = d.screen(ctx, r)
		}
	}
	return v
}

// viewFor is waitView for this caller: a lite one has no tools that use a work or look at the screen.
func (d Deps) viewFor(ctx context.Context, c Caller, r runs.SkillRun, since int) runWaitView {
	v := d.waitView(ctx, r, since)
	if c.Lite {
		v.Work, v.Screen = "", nil
		if active(r) {
			v.Next = liteWaitHint
		}
	}
	return v
}

func runWaitTool(d Deps) Tool {
	return Tool{
		Name: "runs_wait", Scope: "skills.run", Leased: true,
		Description: "Wait for one of your skill runs (from skills_call, skills_dryrun or runs_resume) to finish, up to timeoutMs (1 minute by default). Answers its status, result or error and failure, how long it ran, the steps, logs and checkpoints after since, and seq to pass as since next time; while it still runs, the screen of its device as text when you share its work. One call replaces polling runs_get, runs_list or screenshots; call it again while the status is queued or running.",
		Schema: obj(map[string]prop{
			"run":       str("Run id", 64),
			"timeoutMs": integer("How long to wait at most", 0, int(maxRunWait/time.Millisecond)),
			"since":     integer("seq from your last answer about this run; only what came after it is returned", 0, maxSeq),
		}, "run"),
		Card: &CardSpec{Name: cards.Run, Calls: []string{RunCard, runStop}},
		Call: func(ctx context.Context, c Caller, args json.RawMessage) (Result, error) {
			in, err := decode[struct {
				Run       string `json:"run"`
				TimeoutMs int    `json:"timeoutMs"`
				Since     int    `json:"since"`
			}](args)
			if err != nil {
				return Result{}, err
			}
			r, err := ownRun(ctx, d, c, in.Run)
			if err != nil {
				return Result{}, err
			}
			wait := defaultRunWait
			if in.TimeoutMs > 0 {
				wait = time.Duration(in.TimeoutMs) * time.Millisecond
			}
			if c.Unattended && r.Status == runs.StatusWaiting {
				wait = 0
			}
			asked := r.ID
			if r, err = d.follow(ctx, r, wait); err != nil {
				return Result{}, err
			}
			if r.ID != asked {
				in.Since = 0
			}
			v := d.viewFor(ctx, c, r, in.Since)
			if r.ID != asked {
				v.ContinuedFrom = asked
			}
			res, err := jsonText(v)
			if err != nil {
				return Result{}, err
			}
			return d.withRunCard(ctx, c, r, res)
		},
	}
}
