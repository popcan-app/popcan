package check

import (
	"context"
	"errors"

	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/takes"
)

type Skills interface {
	Can(ctx context.Context, files map[string]string) (skills.Can, []skills.CodeProblem, error)
	TestFiles(ctx context.Context, slug string, files scripthost.Files) skills.TestRun
	PlayTake(ctx context.Context, files scripthost.Files, t takes.Take, mode takes.Mode) (takes.Result, takes.Take)
}

type Report struct {
	Pack     string             `json:"pack"`
	Problems []packfile.Problem `json:"problems"`
	Look     []string           `json:"look"`
	Can      skills.Can         `json:"can"`
	Before   *skills.Can        `json:"before,omitempty"`
}

func Pack(ctx context.Context, s Skills, before *packfile.Pack, p packfile.Pack, others []packfile.Header) (Report, error) {
	return Report{}, errors.ErrUnsupported
}
