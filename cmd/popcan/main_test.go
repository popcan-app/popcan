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

func TestWithoutAWordNoServerStarts(t *testing.T) {
	data := filepath.Join(t.TempDir(), "data")
	t.Setenv(config.EnvData, data)
	var out, errb bytes.Buffer
	if err := run(context.Background(), nil, &out, &errb); err != nil || out.String() != usage || errb.Len() > 0 {
		t.Fatal(out.String(), errb.String(), err)
	}
	if _, err := os.Stat(data); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("a second server made its data folder", err)
	}
}

func TestHelperArguments(t *testing.T) {
	t.Setenv(config.EnvData, t.TempDir())
	var out, errb bytes.Buffer
	for want, args := range map[string][]string{
		"usage: popcan helper":  {"helper", "leave"},
		"not a code":            {"helper", "join", "https://panel.example.com", "PCJ1-0"},
		"https://panel.example": {"helper", "join", "panel.example.com", "PCJ1-0000-0000-0000-0000-0000-0000-0000-0000"},
	} {
		if err := run(context.Background(), args, &out, &errb); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: %v", args, err)
		}
	}
	ctx, stop := context.WithCancel(context.Background())
	stop()
	if err := run(ctx, []string{"helper"}, &out, &errb); err != nil || !strings.Contains(errb.String(), "msg=waiting ") {
		t.Errorf("a machine that has not joined: %v %s", err, errb.String())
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
