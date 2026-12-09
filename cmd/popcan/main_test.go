package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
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

func TestDecryptBackupArguments(t *testing.T) {
	var out bytes.Buffer
	if err := decryptBackup(nil, bytes.NewReader(nil), &out); err == nil {
		t.Fatal("no key file accepted")
	}
	key := t.TempDir() + "/key"
	if err := os.WriteFile(key, []byte("PCBK1-NOT-A-KEY"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := decryptBackup([]string{key}, bytes.NewReader([]byte("PCBK")), &out); err == nil || out.Len() != 0 {
		t.Fatal("bad key accepted")
	}
}
