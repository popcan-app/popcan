package main

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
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
	if err := run(context.Background(), []string{"bogus"}, &out, &errb); err == nil {
		t.Fatal("bogus command accepted")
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
