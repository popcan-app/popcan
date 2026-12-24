package deviceapi_test

import (
	"encoding/json"
	"errors"
	"flag"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

var updateNames = flag.Bool("update-names", false, "write testdata/device-names.json from the device checkout beside this one")

const (
	namesFile = "testdata/device-names.json"
	deviceDir = "../../../device"
)

type deviceNames struct {
	Methods  []string `json:"methods"`
	Events   []string `json:"events"`
	Features []string `json:"features"`
}

var (
	javaMethod   = regexp.MustCompile(`case "([A-Za-z0-9]+(?:\.[A-Za-z0-9]+)+|ping)":`)
	javaEmit     = regexp.MustCompile(`\bemit\("([A-Za-z0-9.]+)"`)
	javaFeatures = regexp.MustCompile(`(?s)static void features\(JSONArray \w+\) \{.*?\n    \}`)
	javaPut      = regexp.MustCompile(`\.put\("([A-Za-z0-9]+)"\)`)
	protoMethods = regexp.MustCompile(`(?s)var Methods = \[\]string\{(.*?)\n\}`)
	protoEvent   = regexp.MustCompile(`(?m)^\s*(?:const )?Event\w+\s+= "([^"]+)"`)
	protoFeature = regexp.MustCompile(`(?m)^\s*(?:const )?Feature\w+\s+= "([^"]+)"`)
	quoted       = regexp.MustCompile(`"([^"\n]+)"`)
	wireName     = regexp.MustCompile(`^[a-z][A-Za-z0-9]*(\.[A-Za-z0-9]+)+$`)
)

// Events of the protocol package that no Java code sends.
var neverSent = []string{"autofill.save"}

func found(re *regexp.Regexp, src string) []string {
	set := map[string]bool{}
	for _, m := range re.FindAllStringSubmatch(src, -1) {
		set[m[1]] = true
	}
	return slices.Sorted(maps.Keys(set))
}

func sources(t *testing.T, pattern string) string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(deviceDir, pattern))
	if err != nil || len(files) == 0 {
		t.Fatal("nothing matches", pattern, err)
	}
	var b strings.Builder
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		c, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		b.Write(c)
	}
	return b.String()
}

func protoNames(t *testing.T) deviceNames {
	t.Helper()
	src := sources(t, "proto/*.go")
	list := protoMethods.FindStringSubmatch(src)
	if list == nil {
		t.Fatal("the protocol package has no list of methods")
	}
	return deviceNames{Methods: found(quoted, list[1]), Events: found(protoEvent, src), Features: found(protoFeature, src)}
}

func missing(have, want []string) []string {
	return slices.DeleteFunc(slices.Clone(want), func(n string) bool { return slices.Contains(have, n) })
}

func same(t *testing.T, what string, got, want []string) {
	t.Helper()
	if a, b := missing(got, want), missing(want, got); len(a)+len(b) > 0 {
		t.Errorf("%s: missing %v, unexpected %v", what, a, b)
	}
}

func readNames(t *testing.T) deviceNames {
	t.Helper()
	b, err := os.ReadFile(namesFile)
	if err != nil {
		t.Fatal(err)
	}
	var n deviceNames
	if err := json.Unmarshal(b, &n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestThePhoneAndTheProtocolPackageUseTheSameNames(t *testing.T) {
	if _, err := os.Stat(deviceDir); errors.Is(err, fs.ErrNotExist) {
		t.Skip("no checkout of device beside this repository")
	}
	want := protoNames(t)
	java := sources(t, "apps/device/src/app/popcan/device/*.java")
	features := javaFeatures.FindAllString(java, -1)
	for l := range strings.Lines(java) {
		if strings.Contains(l, `"features"`) {
			features = append(features, l)
		}
	}
	same(t, "methods in Java", found(javaMethod, java), want.Methods)
	same(t, "features in Java", found(javaPut, strings.Join(features, "\n")), want.Features)
	if n := missing(want.Events, found(javaEmit, java)); len(n) > 0 {
		t.Errorf("Java sends events the protocol package does not know: %v", n)
	}
	if n := missing(append(found(quoted, java), neverSent...), want.Events); len(n) > 0 {
		t.Errorf("Java never sends %v", n)
	}
	if *updateNames {
		b, err := json.MarshalIndent(want, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(namesFile, append(b, '\n'), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got := readNames(t)
	same(t, "methods in "+namesFile, got.Methods, want.Methods)
	same(t, "events in "+namesFile, got.Events, want.Events)
	same(t, "features in "+namesFile, got.Features, want.Features)
}

func literal(e ast.Expr) string {
	if l, ok := e.(*ast.BasicLit); ok && l.Kind == token.STRING {
		s, _ := strconv.Unquote(l.Value)
		return s
	}
	return ""
}

func TestPopcanUsesNamesThePhoneKnows(t *testing.T) {
	t.Parallel()
	known := readNames(t)
	used := map[string]map[string]string{"method": {}, "event": {}, "feature": {}}
	err := filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		inClient := filepath.Dir(path) == "../deviceapi"
		inFake := filepath.Dir(path) == "../deviceapi/deviceapitest"
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		if inClient || inFake || slices.ContainsFunc(f.Imports, func(i *ast.ImportSpec) bool { return strings.HasSuffix(literal(i.Path), "internal/deviceapi") }) {
			ast.Inspect(f, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.CallExpr:
					fn, ok := n.Fun.(*ast.SelectorExpr)
					if !ok || (!inClient && fn.Sel.Name != "Call") || len(n.Args) < 2 {
						return true
					}
					if s := literal(n.Args[1]); wireName.MatchString(s) {
						used["method"][s] = path
					}
				case *ast.IndexExpr:
					if x, ok := n.X.(*ast.SelectorExpr); inFake && ok && x.Sel.Name == "handlers" && literal(n.Index) != "" {
						used["method"][literal(n.Index)] = path
					}
				case *ast.ValueSpec:
					for i, name := range n.Names {
						if !inClient || i >= len(n.Values) || literal(n.Values[i]) == "" {
							continue
						}
						switch {
						case strings.HasPrefix(name.Name, "Event"):
							used["event"][literal(n.Values[i])] = path
						case strings.HasPrefix(name.Name, "Feature"):
							used["feature"][literal(n.Values[i])] = path
						}
					}
				}
				return true
			})
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(used["method"]) < 100 || len(used["event"]) < 5 || len(used["feature"]) < 20 {
		t.Fatalf("found only %d methods, %d events and %d features", len(used["method"]), len(used["event"]), len(used["feature"]))
	}
	for kind, names := range map[string][]string{"method": known.Methods, "event": known.Events, "feature": known.Features} {
		for name, path := range used[kind] {
			if !slices.Contains(names, name) {
				t.Errorf("%s: the phone has no %s %s", path, kind, name)
			}
		}
	}
}
