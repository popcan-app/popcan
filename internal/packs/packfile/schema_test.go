package packfile

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTheSchemaInTheRepositoryIsTheOneOfTheCode(t *testing.T) {
	file := filepath.Join("testdata", "pack.schema.json")
	if *update {
		if err := os.WriteFile(file, Schema(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := os.ReadFile(file); err != nil || string(got) != string(Schema()) {
		t.Errorf("%s is another one: go test ./internal/packs/packfile -run Schema -update", file)
	}
}
