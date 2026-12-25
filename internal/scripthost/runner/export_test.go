package runner

import (
	"context"
	"time"

	"github.com/popcan-app/popcan/internal/scripthost"
)

func (h *Host) LintWithin(ctx context.Context, files scripthost.Files, limit time.Duration) ([]scripthost.Problem, error) {
	m, err := h.static(ctx, files, limit, request{Op: opLint})
	return cleanProblems(m.Problems), err
}
