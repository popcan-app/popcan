package typecheck

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/npmget"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/workspace"
)

var ErrUnavailable = errors.New("typecheck: no TypeScript compiler")

const (
	Timeout       = 10 * time.Second
	maxTypeOutput = 256 << 10
)

const pageConfig = `{
  "compilerOptions": {
    "strict": true,
    "noEmit": true,
    "target": "es2022",
    "module": "esnext",
    "moduleResolution": "bundler",
    "lib": ["es2022", "dom", "dom.iterable"],
    "types": [],
    "skipLibCheck": true,
    "isolatedModules": true,
    "jsx": "react-jsx",
    "pretty": false
  },
  "include": ["index.tsx", ".popcan/*.d.ts"]
}
`

const tsconfig = `{
  "compilerOptions": {
    "strict": true,
    "noEmit": true,
    "target": "es2022",
    "module": "esnext",
    "moduleResolution": "bundler",
    "lib": ["es2022"],
    "types": [],
    "skipLibCheck": true,
    "allowImportingTsExtensions": true,
    "resolveJsonModule": true,
    "isolatedModules": true,
    "jsx": "react-jsx",
    "jsxImportSource": "popcan",
    "pretty": false
  },
  "include": ["**/*.ts", "**/*.tsx", ".popcan/*.d.ts"]
}
`

var typeLine = regexp.MustCompile(`^(.{1,200})\((\d{1,7}),(\d{1,7})\): (error|warning) (TS\d{1,6}): (.*)$`)

// Checker runs the TypeScript compiler (Bin, the native tsc of TypeScript 7) over a
// copy of the files with Decls as the declarations of the popcan module.
type Checker struct {
	Bin   string
	Decls string
	// React is the node_modules folder with React's types, for CheckPage.
	React string
}

func (t Checker) Available() bool { return t.Bin != "" }

func (t Checker) Check(ctx context.Context, files scripthost.Files) ([]scripthost.Problem, error) {
	all := map[string]string{"tsconfig.json": tsconfig, ".popcan/popcan.d.ts": t.Decls, ".popcan/npm.d.ts": packageDecls(files)}
	for name, src := range files {
		ext := filepath.Ext(name)
		if ext != ".ts" && ext != ".tsx" && ext != ".json" || path.Base(name) == workspace.Manifest || !scripthost.Lintable(name, src) {
			continue
		}
		all[name] = src
	}
	return t.run(ctx, all, "")
}

// CheckPage checks a page for visitors, one file index.tsx, with React's own types and decls, those of popcan/public.
func (t Checker) CheckPage(ctx context.Context, source, decls string) ([]scripthost.Problem, error) {
	if t.React == "" {
		return nil, fmt.Errorf("%w with the types of React", ErrUnavailable)
	}
	if !scripthost.Lintable("index.tsx", source) {
		return nil, scripthost.ErrTooLarge
	}
	return t.run(ctx, map[string]string{"tsconfig.json": pageConfig, ".popcan/popcan.d.ts": t.Decls, ".popcan/public.d.ts": decls, "index.tsx": source}, t.React)
}

func (t Checker) run(ctx context.Context, files map[string]string, modules string) ([]scripthost.Problem, error) {
	if t.Bin == "" {
		return nil, ErrUnavailable
	}
	dir, err := os.MkdirTemp("", "popcan-types-")
	if err != nil {
		return nil, ErrUnavailable
	}
	defer func() { _ = os.RemoveAll(dir) }()
	if out := outside(files); len(out) > 0 {
		return out, nil
	}
	if modules != "" {
		if err := os.Symlink(modules, filepath.Join(dir, "node_modules")); err != nil {
			return nil, ErrUnavailable
		}
	}
	for name, content := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if os.MkdirAll(filepath.Dir(p), 0o700) != nil || os.WriteFile(p, []byte(content), 0o600) != nil {
			return nil, ErrUnavailable
		}
	}
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, t.Bin, "-p", "tsconfig.json")
	cmd.Dir, cmd.Env, cmd.WaitDelay = dir, []string{}, time.Second
	out := &capped{max: maxTypeOutput}
	cmd.Stdout, cmd.Stderr = out, out
	err = cmd.Run()
	if ctx.Err() != nil {
		return nil, fmt.Errorf("%w: type check", scripthost.ErrTimeout)
	}
	if ee, ok := errors.AsType[*exec.ExitError](err); err != nil && (!ok || ee.ExitCode() < 0) {
		return nil, ErrUnavailable
	}
	return scripthost.SortProblems(parseTypeErrors(out.b.Bytes())), nil
}

type capped struct {
	b   bytes.Buffer
	max int
}

func (c *capped) Write(p []byte) (int, error) {
	if room := c.max - c.b.Len(); room > 0 {
		c.b.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}

func parseTypeErrors(out []byte) []scripthost.Problem {
	var ps []scripthost.Problem
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 0, 64<<10), maxTypeOutput)
	for sc.Scan() && len(ps) < scripthost.MaxProblems {
		line := sc.Text()
		m := typeLine.FindStringSubmatch(line)
		if m == nil {
			if len(ps) > 0 && strings.HasPrefix(line, " ") {
				last := &ps[len(ps)-1]
				last.Message = scripthost.ProblemMessage(last.Message + " " + strings.TrimSpace(line))
			}
			continue
		}
		ln, _ := strconv.Atoi(m[2])
		col, _ := strconv.Atoi(m[3])
		sev := scripthost.SeverityError
		if m[4] == "warning" {
			sev = scripthost.SeverityWarning
		}
		ps = append(ps, scripthost.Problem{File: filepath.ToSlash(m[1]), Line: max(ln, 1), Column: max(col, 1), Severity: sev, Message: scripthost.ProblemMessage(m[5] + ": " + m[6])})
	}
	return ps
}

// Find returns the compiler shipped beside the binary (exe/../lib/popcan/typescript/tsc)
// or, for development, the one bun installed into a node_modules at dir or above it.
func Find(exe, dir string) string {
	var cands []string
	if exe != "" {
		cands = append(cands, filepath.Join(filepath.Dir(exe), "..", "lib", "popcan", "typescript", "tsc"))
	}
	arch := runtime.GOARCH
	if arch == "amd64" {
		arch = "x64"
	}
	for d := dir; d != ""; {
		cands = append(cands, filepath.Join(d, "node_modules", "@typescript", "typescript-"+runtime.GOOS+"-"+arch, "lib", "tsc"))
		parent := filepath.Dir(d)
		if parent == d {
			break
		}
		d = parent
	}
	for _, c := range cands {
		if st, err := os.Stat(c); err == nil && st.Mode().IsRegular() && st.Mode()&0o111 != 0 {
			return c
		}
	}
	return ""
}

// FindReact returns the node_modules folder with React's types beside the compiler of the binary, or, for development,
// the one at dir or above it.
func FindReact(exe, dir string) string {
	var cands []string
	if exe != "" {
		cands = append(cands, filepath.Join(filepath.Dir(exe), "..", "lib", "popcan", "types", "node_modules"))
	}
	for d := dir; d != ""; d = filepath.Dir(d) {
		cands = append(cands, filepath.Join(d, "node_modules"))
		if filepath.Dir(d) == d {
			break
		}
	}
	for _, c := range cands {
		if st, err := os.Stat(filepath.Join(c, "@types", "react", "index.d.ts")); err == nil && st.Mode().IsRegular() {
			return c
		}
	}
	return ""
}

// packageDecls declares the packages a widget module pins as modules of any type: their own types are not read.
// A skill's package.json pins nothing, as at run time.
func packageDecls(files scripthost.Files) string {
	src, ok := files[workspace.Manifest]
	_, skill := files[workspace.Entry]
	_, module := files[workspace.WidgetEntry]
	if !ok || skill || !module {
		return ""
	}
	pins, err := npmget.ParsePins([]byte(src))
	if err != nil {
		return ""
	}
	var b strings.Builder
	for _, name := range pins.Names() {
		fmt.Fprintf(&b, "declare module %q;\n", name)
	}
	return b.String()
}
