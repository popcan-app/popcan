package calls

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"testing"

	wire "github.com/popcan-app/contracts/calls"
)

var update = flag.Bool("update", false, "write the panel's copies of the contract's examples")

func TestThePanelTestsReadTheContractsExamples(t *testing.T) {
	t.Parallel()
	for name, want := range map[string][]byte{"calls-messages.json": wire.Examples(), "calls-flows.json": wire.Flows()} {
		path := filepath.Join("../../web/src/lib/testdata", name)
		if *update {
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, want, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, want) {
			t.Fatalf("%s is not the contract's; run go test ./internal/calls -run Examples -update", name)
		}
	}
}
