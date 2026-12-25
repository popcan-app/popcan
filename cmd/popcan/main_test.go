package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/config"
)

func TestOpenAPIAndVersion(t *testing.T) {
	var out, errb bytes.Buffer
	if err := run(context.Background(), []string{"openapi"}, &out, &errb); err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil || doc["paths"] == nil {
		t.Fatalf("bad spec: %v", err)
	}
	out.Reset()
	if err := run(context.Background(), []string{"version"}, &out, &errb); err != nil || out.String() != "dev\n" {
		t.Fatal(out.String(), err)
	}
}

func TestAnUnknownCommandTouchesNoData(t *testing.T) {
	data := filepath.Join(t.TempDir(), "data")
	t.Setenv(config.EnvData, data)
	var out, errb bytes.Buffer
	if err := run(context.Background(), []string{"bogus"}, &out, &errb); err == nil || !strings.Contains(errb.String(), "Usage:") {
		t.Fatal("bogus command accepted", errb.String())
	}
	if _, err := os.Stat(data); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("an unknown command made the data folder and its database", err)
	}
}

func TestSidecarArguments(t *testing.T) {
	var out, errb bytes.Buffer
	if err := run(context.Background(), []string{"sidecar", "copy", "/only-one"}, &out, &errb); err == nil {
		t.Fatal("copy with one path accepted")
	}
	if err := run(context.Background(), []string{"sidecar", "-token-file", t.TempDir() + "/missing"}, &out, &errb); err == nil {
		t.Fatal("sidecar without a token started")
	}
}
