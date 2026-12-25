package host

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestThePhoneListIsComplete(t *testing.T) {
	t.Parallel()
	calls, tests := map[string][]string{}, []string{}
	for _, pattern := range []string{"../internal/app/it_*test.go", "../internal/devices/docker/it_*test.go"} {
		files, err := filepath.Glob(pattern)
		if err != nil || len(files) == 0 {
			t.Fatal(pattern, err)
		}
		for _, name := range files {
			f, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			for _, d := range f.Decls {
				fn, ok := d.(*ast.FuncDecl)
				if !ok || fn.Recv != nil {
					continue
				}
				if strings.HasPrefix(fn.Name.Name, "TestIT") {
					tests = append(tests, fn.Name.Name)
				}
				ast.Inspect(fn, func(n ast.Node) bool {
					if c, ok := n.(*ast.CallExpr); ok {
						if id, ok := c.Fun.(*ast.Ident); ok {
							calls[fn.Name.Name] = append(calls[fn.Name.Name], id.Name)
						}
					}
					return true
				})
			}
		}
	}
	var boots func(name string, seen map[string]bool) bool
	boots = func(name string, seen map[string]bool) bool {
		if name == "leaveNoPhone" || name == "itProvider" {
			return true
		}
		if seen[name] {
			return false
		}
		seen[name] = true
		return slices.ContainsFunc(calls[name], func(c string) bool { return boots(c, seen) })
	}
	m := regexp.MustCompile(`(?m)^names='([A-Za-z ]+)'$`).FindStringSubmatch(read(t, "../scripts/it-phone.sh"))
	if m == nil {
		t.Fatal("scripts/it-phone.sh names no tests")
	}
	listed := strings.Fields(m[1])
	for _, name := range tests {
		if short := strings.TrimPrefix(name, "TestIT"); boots(name, map[string]bool{}) != slices.Contains(listed, short) {
			t.Errorf("%s boots a phone: %v, in scripts/it-phone.sh: %v", name, !slices.Contains(listed, short), slices.Contains(listed, short))
		}
	}
	for _, short := range listed {
		if !slices.Contains(tests, "TestIT"+short) {
			t.Errorf("scripts/it-phone.sh names TestIT%s, which is gone", short)
		}
	}
}

func TestPhoneRunNeedsEveryTestToPass(t *testing.T) {
	t.Parallel()
	log := filepath.Join(t.TempDir(), "log")
	for _, c := range []struct {
		name, log string
		code      int
	}{
		{"both passed", "--- PASS: TestITOne (1.00s)\n--- PASS: TestITTwo (1.00s)\n", 0},
		{"one is gone", "--- PASS: TestITOne (1.00s)\n", 1},
		{"one is skipped", "--- PASS: TestITOne (1.00s)\n--- SKIP: TestITTwo (1.00s)\n", 1},
		{"one like it passed", "--- PASS: TestITOne (1.00s)\n--- PASS: TestITTwoMore (1.00s)\n", 1},
	} {
		write(t, log, c.log, 0o644)
		cmd := exec.Command("bash", "../scripts/it-phone.sh", "--passed", log, "One", "Two")
		out, _ := cmd.CombinedOutput()
		if cmd.ProcessState.ExitCode() != c.code {
			t.Errorf("%s: %d %s", c.name, cmd.ProcessState.ExitCode(), out)
		}
	}
}

func TestDockerfileKeepsSQLiteOffTheSmallTmp(t *testing.T) {
	t.Parallel()
	if !strings.Contains(read(t, "../images/popcan/Dockerfile"), "\nENV POPCAN_DATA=/data SQLITE_TMPDIR=/data\n") {
		t.Fatal("SQLite sorts and vacuums in /tmp, which holds 64 MiB")
	}
	for _, script := range []string{"../scripts/image-smoke.sh", sbin + "popcan-server"} {
		if !strings.Contains(read(t, script), "--cap-drop ALL --security-opt no-new-privileges --read-only --tmpfs /tmp:rw,noexec,nosuid,nodev,size=64m ") {
			t.Errorf("%s starts another container", script)
		}
	}
}
