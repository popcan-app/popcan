package app

import (
	"slices"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/store"
)

func TestLargeBodiesHaveTimeForASlowLine(t *testing.T) {
	t.Parallel()
	a, err := Build(t.Context(), config.Config{DataDir: t.TempDir(), Listen: ":0"}, ":memory:", store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	seen := []string{}
	for _, item := range a.API.API.OpenAPI().Paths {
		for _, op := range []*huma.Operation{item.Post, item.Put, item.Patch} {
			if op == nil || op.MaxBodyBytes <= 1<<20 {
				continue
			}
			seen = append(seen, op.OperationID)
			if least := time.Duration(op.MaxBodyBytes/(64<<10)) * time.Second; op.BodyReadTimeout < least {
				t.Errorf("%s: %d bytes in %s", op.OperationID, op.MaxBodyBytes, op.BodyReadTimeout)
			}
		}
	}
	for _, id := range []string{"bucket-files-put", "bucket-upload-part", "server-apps-files-upload", "server-apps-data-upload-part", "server-apps-import", "pages-capture"} {
		if !slices.Contains(seen, id) {
			t.Errorf("%s is not among %v", id, seen)
		}
	}
}
