package skills

import (
	"context"
	"errors"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/takes"
)

func (s *Service) PlayTake(ctx context.Context, files scripthost.Files, t takes.Take, mode takes.Mode) (takes.Result, takes.Take) {
	return takes.Result{Error: errors.ErrUnsupported.Error()}, takes.Take{}
}
