package speech_test

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"testing"

	wire "github.com/popcan-app/contracts/speech"
)

var update = flag.Bool("update", false, "write the panel's copies of the contract")

func TestThePanelHasTheContractsWordsAndCuts(t *testing.T) {
	t.Parallel()
	for name, want := range map[string][]byte{"lib/hearing/speech.gen.ts": wire.TypeScript(), "lib/testdata/speech-messages.json": wire.Examples(), "lib/testdata/speech-cuts.json": wire.Cuts()} {
		path := filepath.Join("../../web/src", name)
		if *update {
			if err := os.WriteFile(path, want, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, want) {
			t.Fatalf("%s is not the contract's; run go test ./internal/speech -run Contracts -update", name)
		}
	}
}
