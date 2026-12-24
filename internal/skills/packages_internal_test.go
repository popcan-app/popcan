package skills

import (
	"errors"
	"testing"

	"github.com/popcan-app/popcan/internal/scripthost"
)

func TestPinsAModuleWasSavedWithoutStopNoRun(t *testing.T) {
	t.Parallel()
	files := scripthost.Files{"index.tsx": "export default 1", "package.json": `{"dependencies":{"left-pad":"^1.3.0"}}`}
	e := engine{}
	env, err := e.packages(t.Context(), files, scripthost.Env{}, forRun)
	if err != nil || env.Packages != nil {
		t.Fatalf("a run of a module saved before packages: %v", err)
	}
	if _, err := e.packages(t.Context(), files, scripthost.Env{}, forCheck); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a save: %v", err)
	}
	ok := scripthost.Files{"index.tsx": "export default 1", "package.json": `{"dependencies":{"left-pad":"1.3.0"}}`}
	if _, err := e.packages(t.Context(), ok, scripthost.Env{}, forRun); !errors.Is(err, scripthost.ErrUnavailable) {
		t.Fatalf("no bundler: %v", err)
	}
}
