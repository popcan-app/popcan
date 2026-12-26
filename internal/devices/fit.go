package devices

import (
	"context"

	"github.com/popcan-app/popcan/internal/phonefit"
)

// DataFitter makes the data of a stopped device fit another processor. A provider without it takes no phone of the other
// type.
type DataFitter interface {
	FitData(ctx context.Context, id string, j phonefit.Job) (phonefit.Report, error)
}

type under interface{ Under() Provider }

func (f filled) Under() Provider { return f.Provider }

// As finds what a provider can do that is not part of Full, also behind those that wrap it.
func As[T any](p Provider) (T, bool) {
	for p != nil {
		if t, ok := p.(T); ok {
			return t, true
		}
		u, ok := p.(under)
		if !ok {
			break
		}
		p = u.Under()
	}
	var none T
	return none, false
}
