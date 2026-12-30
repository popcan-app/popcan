package check

import (
	"context"

	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/takes"
)

// Skills is what a check needs of internal/skills.
type Skills interface {
	Can(ctx context.Context, files map[string]string) (skills.Can, []skills.CodeProblem, error)
	CheckProblems(ctx context.Context, files scripthost.Files) (skills.Meta, []scripthost.FnSpec, []skills.CodeProblem, error)
	TestFiles(ctx context.Context, slug string, files scripthost.Files) skills.TestRun
	PlayTake(ctx context.Context, files scripthost.Files, t takes.Take, mode takes.Mode) (takes.Result, takes.Take)
}

type Report struct {
	Pack     string             `json:"pack"`
	Problems []packfile.Problem `json:"problems"`
	Look     []string           `json:"look"`
	// Untested are the functions, slug#name, that need a take or a test and have none that counts.
	Untested []string    `json:"untested,omitempty"`
	Can      skills.Can  `json:"can"`
	Before   *skills.Can `json:"before,omitempty"`
}
