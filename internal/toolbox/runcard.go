package toolbox

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/cards"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/skills"
)

const (
	// RunCard is the tool a run card reads itself again with, every few seconds while the run goes on.
	RunCard = "runs_card"
	runStop = "runs_stop"
	// RunPicture is the key of a run card's picture among its private images.
	RunPicture = "screen"

	cardSteps      = 30
	cardResult     = 4 << 10
	cardErrorBytes = 2 << 10
	maxRunPictures = 16
	pictureEvery   = 2 * time.Second
	pictureKept    = time.Hour
)

// runCardView is what the card draws. The text of the same answer, or runs_wait without since, says all of it.
type runCardView struct {
	Run      string         `json:"run"`
	Ref      string         `json:"ref"`
	Status   string         `json:"status"`
	Steps    []runs.RunStep `json:"steps"`
	Earlier  int            `json:"earlier"`
	Result   string         `json:"result,omitempty"`
	Cut      bool           `json:"cut,omitempty"`
	Error    string         `json:"error,omitempty"`
	Ran      int64          `json:"ranSeconds"`
	Finished int64          `json:"finishedAt,omitempty"`
	Requests []runRequest   `json:"requests"`
	CanStop  bool           `json:"canStop"`
	// ReadAt is when the server looked, so an old card never passes for the present.
	ReadAt int64 `json:"readAt"`
}

func (c Caller) started(r runs.SkillRun) bool {
	return c.Kind == "owner" && r.CallerKind != skills.CallerVisitor || r.CallerKind == c.Kind && r.CallerID == c.ID
}

func (d Deps) runCard(ctx context.Context, c Caller, r runs.SkillRun) runCardView {
	v := runCardView{
		Run: r.ID, Ref: r.Ref, Status: r.Status, Steps: r.Steps, Error: cut(r.Error, cardErrorBytes), Ran: elapsed(r), Finished: r.FinishedAt,
		Requests: d.requestsOf(ctx, r), ReadAt: time.Now().Unix(),
	}
	v.CanStop = (active(r) || r.Status == runs.StatusWaiting) && c.can("skills.run") && c.started(r)
	if v.Earlier = max(len(v.Steps)-cardSteps, 0); v.Earlier > 0 {
		v.Steps = v.Steps[v.Earlier:]
	}
	if v.Steps == nil {
		v.Steps = []runs.RunStep{}
	}
	if v.Requests == nil {
		v.Requests = []runRequest{}
	}
	v.Result, v.Cut = cut(string(r.Result), cardResult), len(r.Result) > cardResult
	return v
}

// withData is a card's data: the fields of the text answer, for clients that give their model only the data, and what the card draws.
func withData(text string, card any) (json.RawMessage, error) {
	fields := map[string]any{"card": card}
	isJSON := len(text) > 2 && text[0] == '{' && text[len(text)-1] == '}'
	if !isJSON {
		fields["text"] = text
	}
	b, err := json.Marshal(fields)
	if err != nil || !isJSON {
		return b, err
	}
	return append([]byte(text[:len(text)-1]+","), b[1:]...), nil
}

func (d Deps) withRunCard(ctx context.Context, c Caller, r runs.SkillRun, res Result) (Result, error) {
	data, err := withData(res.Text, d.runCard(ctx, c, r))
	if err != nil {
		return Result{}, err
	}
	res.Card = &Card{Name: cards.Run, Data: data, Private: func(ctx context.Context) map[string]any {
		pics := map[string]string{}
		if url := d.runPicture(ctx, c, r); url != "" {
			pics[RunPicture] = url
		}
		return map[string]any{CardImages: pics}
	}}
	return res, nil
}

type runPic struct {
	url string
	at  time.Time
}

// runPictures keeps the last picture of a few runs, so several open cards ask the phone once and a finished run still has one.
type runPictures struct {
	taking sync.Mutex
	mu     sync.Mutex
	last   map[string]runPic
}

func (p *runPictures) get(run string, now time.Time) runPic {
	p.mu.Lock()
	defer p.mu.Unlock()
	if l := p.last[run]; now.Sub(l.at) < pictureKept {
		return l
	}
	return runPic{}
}

func (p *runPictures) put(run string, l runPic) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, ok := p.last[run]; !ok && len(p.last) >= maxRunPictures {
		oldest := ""
		for id, x := range p.last {
			if oldest == "" || x.at.Before(p.last[oldest].at) {
				oldest = id
			}
		}
		delete(p.last, oldest)
	}
	p.last[run] = l
}

func (p *runPictures) drop(run string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.last, run)
}

// runPicture is the run's screen as a data URL, for a caller that may take screenshots itself and only while the
// owner lets agents read the screen. A picture that cannot be made safe is left out.
func (d Deps) runPicture(ctx context.Context, c Caller, r runs.SkillRun) string {
	if d.RunScreen == nil || d.pictures == nil || !c.can("devices.read") || !c.started(r) || !d.screenText(ctx) {
		return ""
	}
	if r.Status != runs.StatusRunning || r.Work == "" {
		return d.pictures.get(r.ID, time.Now()).url
	}
	if !d.pictures.taking.TryLock() {
		return d.pictures.get(r.ID, time.Now()).url
	}
	defer d.pictures.taking.Unlock()
	now := time.Now()
	if l := d.pictures.get(r.ID, now); l.url != "" && now.Sub(l.at) < pictureEvery {
		return l.url
	}
	sctx, cancel := context.WithTimeout(ctx, screenTimeout)
	defer cancel()
	img, err := d.RunScreen(sctx, r.Work, r.Display)
	if err != nil {
		// The last one may show what this one was refused for.
		if errors.Is(err, agenttools.ErrRejected) || errors.Is(err, agenttools.ErrDenied) {
			d.pictures.drop(r.ID)
			return ""
		}
		return d.pictures.get(r.ID, now).url
	}
	mime, data, ok := cardImage("image/"+img.Format, img.Data)
	if !ok {
		return ""
	}
	l := runPic{url: "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data), at: time.Now()}
	d.pictures.put(r.ID, l)
	return l.url
}

// cardRun is the run a card is about, or the one it goes on as. Only whoever started a run follows it here: work
// shared with another caller ends, and its cards stay in the history.
func (d Deps) cardRun(ctx context.Context, c Caller, args json.RawMessage) (runs.SkillRun, error) {
	in, err := decode[struct {
		Run string `json:"run"`
	}](args)
	if err != nil {
		return runs.SkillRun{}, err
	}
	r, err := d.Runs.Get(ctx, in.Run)
	if err != nil || !c.started(r) {
		return runs.SkillRun{}, skills.ErrNotFound
	}
	if r, err = d.follow(ctx, r, 0); err != nil || !c.started(r) {
		return runs.SkillRun{}, skills.ErrNotFound
	}
	return r, nil
}

func runCardTools(d Deps) []Tool {
	answer := func(ctx context.Context, c Caller, r runs.SkillRun) (Result, error) {
		res, err := jsonText(d.runCard(ctx, c, r))
		if err != nil {
			return Result{}, err
		}
		return d.withRunCard(ctx, c, r, res)
	}
	schema := obj(map[string]prop{"run": str("Run id", 64)}, "run")
	spec := &CardSpec{Name: cards.Run, Calls: []string{RunCard, runStop}}
	return []Tool{
		{
			Name: RunCard, Scope: "skills.run", Group: GroupCard, Card: spec, Schema: schema,
			Description: "What a run card shows now: the run's state, steps, outcome and requests. Models wait with runs_wait.",
			Call: func(ctx context.Context, c Caller, args json.RawMessage) (Result, error) {
				r, err := d.cardRun(ctx, c, args)
				if err != nil {
					return Result{}, err
				}
				return answer(ctx, c, r)
			},
		},
		{
			Name: runStop, Scope: "skills.run", Group: GroupCard, Mutates: true, Card: spec, Schema: schema,
			Description: "The Stop button of a run card: cancels a run of the caller that is queued, runs or waits for the owner.",
			Call: func(ctx context.Context, c Caller, args json.RawMessage) (Result, error) {
				r, err := d.cardRun(ctx, c, args)
				if err != nil {
					return Result{}, err
				}
				if r, err = d.Runs.Cancel(ctx, r.ID); err != nil {
					return Result{}, err
				}
				return answer(ctx, c, r)
			},
		},
	}
}
