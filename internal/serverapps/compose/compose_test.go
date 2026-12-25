package compose

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

var update = flag.Bool("update", false, "rewrite golden files")

var berlin = Vars{TZ: "Europe/Berlin", PUID: "1000", PGID: "1000"}

const (
	wantMark = "-- want --\n"
	overMark = "-- " + OverrideFile + " --\n"
	fileMark = "-- " + File + " --\n"
)

func filesOf(t *testing.T, path string) (Files, string, string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	input, want, _ := strings.Cut(string(b), wantMark)
	return split(input), input, want
}

func readCase(path string) (Files, error) {
	b, err := os.ReadFile(path)
	input, _, _ := strings.Cut(string(b), wantMark)
	return split(input), err
}

func split(input string) Files {
	base, over, _ := strings.Cut(strings.TrimPrefix(input, fileMark), overMark)
	return Files{Compose: []byte(base), Override: []byte(over)}
}

func casesOf(t testing.TB) []string {
	t.Helper()
	paths, err := filepath.Glob("testdata/cases/*.txt")
	if err != nil || len(paths) < 80 {
		t.Fatalf("%d cases, %v", len(paths), err)
	}
	return paths
}

func TestEveryLineOfTheTable(t *testing.T) {
	t.Parallel()
	for _, path := range casesOf(t) {
		t.Run(strings.TrimSuffix(filepath.Base(path), ".txt"), func(t *testing.T) {
			t.Parallel()
			files, input, want := filesOf(t, path)
			plan, lines := Read(files, berlin)
			got := shown(t, plan, lines)
			if *update {
				if err := os.WriteFile(path, []byte(input+wantMark+got), 0o600); err != nil {
					t.Fatal(err)
				}
				return
			}
			if got != want {
				t.Errorf("got\n%s\nwant\n%s", got, want)
			}
		})
	}
}

func shown(t *testing.T, plan spec.Plan, lines []spec.Line) string {
	t.Helper()
	var b strings.Builder
	for _, l := range lines {
		fmt.Fprintf(&b, "%s %s %s:%d:%d %s %q\n", l.Answer, l.Code, l.File, l.Line, l.Column, l.Path, l.Detail)
	}
	if spec.Blocked(lines) || len(spec.Unanswered(lines)) > 0 {
		return b.String()
	}
	raw, err := spec.Encode(plan)
	if err != nil {
		t.Fatal(err)
	}
	var all any
	if err := json.Unmarshal(raw, &all); err != nil {
		t.Fatal(err)
	}
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", " ")
	if err := enc.Encode(short(all)); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// short leaves out what is empty, except an empty command, which means something.
func short(v any) any {
	m, ok := v.(map[string]any)
	if !ok {
		if l, ok := v.([]any); ok {
			for i := range l {
				l[i] = short(l[i])
			}
		}
		return v
	}
	for k, v := range m {
		m[k] = short(v)
		switch x := m[k].(type) {
		case nil:
			delete(m, k)
		case bool:
			if !x {
				delete(m, k)
			}
		case float64:
			if x == 0 {
				delete(m, k)
			}
		case string:
			if x == "" && k != "value" {
				delete(m, k)
			}
		case []any:
			if len(x) == 0 && k != "command" && k != "entrypoint" {
				delete(m, k)
			}
		}
	}
	return m
}
