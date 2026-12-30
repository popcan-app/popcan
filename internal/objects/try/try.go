package try

import (
	"context"

	"github.com/popcan-app/popcan/internal/objects"
)

// Outside tests a storage with c and tells every result. It writes only below objects.TryFolder and deletes what it wrote.
func Outside(_ context.Context, _ objects.Client, _ string, _ func(objects.StorageTried)) (objects.Can, error) {
	return objects.Can{}, objects.ErrNotBuilt
}
