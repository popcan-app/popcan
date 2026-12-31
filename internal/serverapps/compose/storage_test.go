package compose

import (
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

const storing = `name: photos
services:
  web:
    image: docker.io/example/web:1
    environment:
      STORE: folder
      LEVEL: "3"
  worker:
    image: docker.io/example/web:1
x-popcan:
  version: 1
  secrets:
    KEY: {make: password}
  storage:
    files:
      ask: Pictures
      set:
        web:
          STORE: s3
          URL: ${PopcanS3Address}/${PopcanBucket_files}
          PAIR: $PopcanS3Key:$PopcanS3Secret:$KEY
        worker:
          - BUCKET=$PopcanBucket_files
`

const choice = "x-popcan: {storage: {files: {use: true}}}\n"

func env(t *testing.T, p spec.Plan, service string) string {
	t.Helper()
	s, ok := p.Service(service)
	if !ok {
		t.Fatal("no service", service)
	}
	out := []string{}
	for _, v := range s.Env {
		out = append(out, v.Name+"="+v.Value.String())
	}
	return strings.Join(out, " ")
}

func TestFilesGoIntoABucketOnlyWhenTheOwnerSaysSo(t *testing.T) {
	t.Parallel()
	folder, lines := Read(Files{Compose: []byte(storing)}, berlin)
	if spec.Blocked(lines) || len(folder.Storage) != 1 || folder.Storage[0].Use || len(folder.Ways()) != 0 || len(folder.Given()) != 0 {
		t.Fatalf("%+v %+v", folder.Storage, lines)
	}
	if got := env(t, folder, "web"); got != "LEVEL=3 STORE=folder" {
		t.Error(got)
	}
	if len(folder.Wishes()) != 0 {
		t.Error("a folder needs no yes", folder.Wishes())
	}
	bucket, lines := Read(Files{Compose: []byte(storing), Override: []byte(choice)}, berlin)
	if spec.Blocked(lines) || len(bucket.Ways()) != 1 {
		t.Fatalf("%+v", lines)
	}
	if got := env(t, bucket, "web"); got != "LEVEL=3 PAIR=[given:PopcanS3Key]:[given:PopcanS3Secret]:[stash:photos/KEY] STORE=s3 URL=[given:PopcanS3Address]/[given:PopcanBucket_files]" {
		t.Error(got)
	}
	if got := env(t, bucket, "worker"); got != "BUCKET=[given:PopcanBucket_files]" {
		t.Error(got)
	}
	if got := bucket.Given(); !slices.Equal(got, []string{"PopcanBucket_files", "PopcanS3Address", "PopcanS3Key", "PopcanS3Secret"}) {
		t.Error(got)
	}
	if w := bucket.Wishes(); len(w) != 1 || w[0].Code != spec.OwnBucket || w[0].Subject != "Pictures" {
		t.Error(w)
	}
	a, _ := spec.Hash(folder)
	b, _ := spec.Hash(bucket)
	if a == b {
		t.Error("the choice does not change the plan")
	}
	for _, x := range [][2]spec.Plan{{folder, bucket}, {bucket, folder}} {
		if !slices.ContainsFunc(spec.Diff(x[0], x[1]), func(c spec.Change) bool { return c.What == spec.StorageChanged && c.Weight == spec.Risk }) {
			t.Error("other files is no risk", spec.Diff(x[0], x[1]))
		}
	}
}

func TestTheChoiceIsWrittenIntoTheOverride(t *testing.T) {
	t.Parallel()
	for name, was := range map[string]string{
		"none":     "",
		"others":   "# mine\nservices:\n  web:\n    environment:\n      LEVEL: \"4\"\n",
		"before":   choice,
		"empty":    "x-popcan:\n",
		"the slot": "x-popcan:\n  storage:\n    files:\n      needed: true\n",
	} {
		for _, use := range []bool{true, false} {
			got, err := SetChoices([]byte(was), nil, map[string]bool{"files": use})
			if err != nil {
				t.Fatal(name, err)
			}
			p, lines := Read(Files{Compose: []byte(storing), Override: got}, berlin)
			if spec.Blocked(lines) || len(p.Storage) != 1 || p.Storage[0].Use != use {
				t.Errorf("%s: %s%+v", name, got, lines)
			}
			if name == "others" && (!strings.Contains(string(got), "# mine") || !strings.Contains(env(t, p, "web"), "LEVEL=4")) {
				t.Errorf("%s", got)
			}
		}
	}
	for _, bad := range []string{"- a\n", "x-popcan: 3\n", "x-popcan: {storage: [a]}\n", ":\n  - ]"} {
		if got, err := SetChoices([]byte(bad), nil, map[string]bool{"files": true}); err == nil {
			t.Errorf("%q: %s", bad, got)
		}
	}
}

func TestAFaultInABlockOfStorageIsRefusedWithItsLine(t *testing.T) {
	t.Parallel()
	with := func(old, now string) string { return strings.Replace(storing, old, now, 1) }
	for name, x := range map[string]struct {
		file, over string
		code       spec.Code
		line       int
	}{
		"no words for the owner":     {with("ask: Pictures", "needed: false"), "", spec.Missing, 15},
		"no such service":            {with("        worker:", "        wrker:"), "", spec.UnknownService, 22},
		"a name for no variable":     {with("    files:", "    Files:"), "", spec.BadName, 15},
		"another key":                {with("ask: Pictures", "ask: Pictures\n      size: 3"), "", spec.UnknownLine, 17},
		"a value nobody gives":       {with("$PopcanS3Key:", "$PopcanS3Kee:"), "", spec.NotGiven, 21},
		"a bucket of another slot":   {with("BUCKET=$PopcanBucket_files", "BUCKET=$PopcanBucket_other"), "", spec.NotGiven, 23},
		"a secret that is not there": {storing, "x-popcan: {secrets: {KEY: !reset }}\n", spec.UnknownVariable, 4},
		"a value outside the block":  {with("STORE: folder", "STORE: $PopcanS3Key"), "", spec.NotGiven, 6},
		"files for the browser":      {with("ask: Pictures", "ask: Pictures\n      browser: true"), choice, spec.Later, 17},
		"a service named as Popcan":  {with("  worker:", "  Popcan.Internal:"), "", spec.BadName, 8},
		"another name":               {with("    environment:\n", "    hostname: popcan.internal\n    environment:\n"), "", spec.BadName, 5},
		"an address for it":          {with("    environment:\n", "    extra_hosts: [\"popcan.internal:10.0.0.1\"]\n    environment:\n"), "", spec.BadName, 5},
	} {
		_, lines := Read(Files{Compose: []byte(x.file), Override: []byte(x.over)}, berlin)
		if !slices.ContainsFunc(lines, func(l spec.Line) bool { return l.Answer == spec.Refused && l.Code == x.code && l.Line == x.line }) {
			t.Errorf("%s: %+v", name, lines)
		}
	}
	many := "name: a\nservices: {web: {image: \"docker.io/example/web:1\"}}\nx-popcan: {version: 1, storage: {a: {ask: a}, b: {ask: b}, c: {ask: c}, d: {ask: d}, e: {ask: e}}}\n"
	if _, lines := Read(Files{Compose: []byte(many)}, berlin); !slices.ContainsFunc(lines, func(l spec.Line) bool { return l.Code == spec.TooMuch }) {
		t.Errorf("%+v", lines)
	}
}
