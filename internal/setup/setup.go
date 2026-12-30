// Package setup keeps how far the owner's first setup is, so that Home can offer to go on with it.
package setup

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/agreements"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/store/db"
)

type Step string

const (
	Languages Step = "languages"
	Access    Step = "access"
	Services  Step = "services"
	Backups   Step = "backups"
	Agent     Step = "agent"
	Allow     Step = "allow"
	Stash     Step = "stash"
)

var Steps = []Step{Languages, Access, Services, Backups, Agent, Allow, Stash}

// NoAgent and AgentApp are answers of the step Agent; every other one is a provider of models.
const (
	NoAgent  = "none"
	AgentApp = "app"
)

var AgentAnswers = []string{"anthropic", "openai", "gemini", "compatible", AgentApp, NoAgent}

var ErrInvalid = errors.New("setup: invalid answer")

type StepView struct {
	Step   Step   `json:"step" enum:"languages,access,services,backups,agent,allow,stash"`
	Done   bool   `json:"done" doc:"False again when a text the owner accepted in this step has changed"`
	DoneAt int64  `json:"doneAt,omitempty" doc:"When the owner last left the step, in Unix seconds"`
	Answer string `json:"answer,omitempty" enum:"anthropic,openai,gemini,compatible,app,none" doc:"Only of the step agent"`
}

type Phone struct {
	Ready    bool                 `json:"ready" doc:"The phone runs and answers"`
	Off      bool                 `json:"off" doc:"Nobody has turned the phone on, or the owner turned it off"`
	Code     string               `json:"code,omitempty" doc:"Why a phone that should be on is not up, as in device-fault; also while it still starts"`
	Download *fleet.PhoneDownload `json:"download,omitempty" doc:"As in device-get, but only the first one, never that of an update"`
}

type Progress struct {
	Steps      []StepView `json:"steps"`
	Finished   bool       `json:"finished" doc:"No step is open. The phone does not count"`
	AgentReady bool       `json:"agentReady" doc:"What the step agent chose is connected and its last try did not fail, or no agent was chosen"`
	Phone      Phone      `json:"phone"`
}

type Fleet interface {
	Glance(ctx context.Context) (fleet.Device, error)
	Fault(ctx context.Context) (fleet.PhoneFault, error)
}

type Agreements interface {
	Standings(ctx context.Context) ([]agreements.Standing, error)
	Agreed(ctx context.Context) ([]agreements.Agreed, error)
}

type Options struct {
	Q          *db.Queries
	Now        func() time.Time
	Fleet      Fleet
	Agreements Agreements
	// Connected says whether an agent of this answer can work.
	Connected func(ctx context.Context, answer string) (bool, error)
}

type Service struct{ o Options }

func New(o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Service{o: o}
}

// Leave stores that the owner has answered a step.
func (s *Service) Leave(ctx context.Context, step Step, answer string) error {
	if !slices.Contains(Steps, step) || (step == Agent) != (answer != "") || answer != "" && !slices.Contains(AgentAnswers, answer) {
		return ErrInvalid
	}
	return s.o.Q.SetSetupStep(ctx, db.SetSetupStepParams{Step: string(step), Answer: answer, DoneAt: s.o.Now().Unix()})
}

func (s *Service) Progress(ctx context.Context) (Progress, error) {
	rows, err := s.o.Q.SetupSteps(ctx)
	if err != nil {
		return Progress{}, err
	}
	asks, err := s.asks(ctx)
	if err != nil {
		return Progress{}, err
	}
	out := Progress{Steps: make([]StepView, 0, len(Steps)), Finished: true}
	answer := ""
	for _, step := range Steps {
		v := StepView{Step: step}
		if i := slices.IndexFunc(rows, func(r db.SetupStep) bool { return r.Step == string(step) }); i >= 0 {
			v.Done, v.DoneAt, v.Answer = true, rows[i].DoneAt, rows[i].Answer
		}
		if step == Agent {
			answer = v.Answer
		}
		v.Done = v.Done && (!asks[step] || step == Agent && answer == NoAgent)
		out.Finished = out.Finished && v.Done
		out.Steps = append(out.Steps, v)
	}
	switch answer {
	case "":
	case NoAgent:
		out.AgentReady = true
	default:
		if out.AgentReady, err = s.o.Connected(ctx, answer); err != nil {
			return Progress{}, err
		}
	}
	out.Phone = s.phone(ctx)
	return out, nil
}

// asks says in which steps a text waits for the owner's word.
func (s *Service) asks(ctx context.Context) (map[Step]bool, error) {
	out := map[Step]bool{}
	list, err := s.o.Agreements.Standings(ctx)
	if err != nil {
		return nil, err
	}
	for _, st := range list {
		out[Services] = out[Services] || st.Pending()
	}
	agreed, err := s.o.Agreements.Agreed(ctx)
	if err != nil {
		return nil, err
	}
	for _, a := range agreed {
		switch a.ID {
		case agreements.Apps:
			out[Agent] = a.Pending()
		case agreements.Stash:
			out[Stash] = a.Pending()
		}
	}
	return out, nil
}

// phone never fails: an engine that does not answer is itself the reason.
func (s *Service) phone(ctx context.Context) Phone {
	d, err := s.o.Fleet.Glance(ctx)
	if err != nil {
		return Phone{Code: "engine"}
	}
	p := Phone{Ready: d.Ready, Off: d.Desired != "running", Download: d.Download}
	if p.Download != nil && p.Download.Update {
		p.Download = nil
	}
	if p.Ready || p.Off {
		return p
	}
	if f, err := s.o.Fleet.Fault(ctx); err == nil {
		p.Code = f.Code
	}
	return p
}
