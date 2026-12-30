package compose

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func mine() map[string]Own {
	text := func(s string) Own { return Own{Sum: strings.Repeat("a", 64), Size: int64(len(s)), Text: s} }
	return map[string]Own{
		"nginx.conf":       text("proxy_pass http://app; # $host $DB_PASSWORD ${PopcanHost} $$DB_PASSWORD\nuser $OTHER_NAME;\n"),
		"conf.d/a.conf":    text("a"),
		"conf.d/b.conf":    text("b"),
		"init/run.sh":      {Sum: strings.Repeat("b", 64), Size: 9, Run: true, Text: "#!/bin/sh"},
		"logo.png":         {Sum: strings.Repeat("c", 64), Size: 9, Binary: true},
		"big.txt":          {Sum: strings.Repeat("d", 64), Size: spec.MaxFill + 1},
		"plain.txt":        text("costs $5"),
		"unused/README.md": text("hello"),
	}
}

const filesBase = `name: notes
services:
  web:
    image: example.org/notes:1
    volumes: [%s]
x-popcan:
  version: 1
  web: {service: web, port: 80}
  secrets: {DB_PASSWORD: {make: password}}
%s`

func readOwn(volumes, block string) (spec.Plan, []spec.Line) {
	return Read(Files{Compose: fmt.Appendf(nil, filesBase, volumes, block), Own: mine()}, berlin)
}

func said(lines []spec.Line, code spec.Code) []string {
	var out []string
	for _, l := range lines {
		if l.Code == code {
			out = append(out, string(l.Answer)+" "+l.File+" "+l.Detail)
		}
	}
	return out
}

func TestOwnFilesArePartOfThePlan(t *testing.T) {
	t.Parallel()
	p, lines := readOwn(
		"./files/nginx.conf:/etc/nginx/nginx.conf:ro, './files/conf.d:/etc/conf.d', ./data:/data, './config:/config'",
		"  fill: [./files/nginx.conf]\n  start:\n    - {from: ./files/init/run.sh, to: ./data/bin/run.sh}\n    - {from: ./files/conf.d, to: ./config}\n    - {from: ./files/nginx.conf, to: ./data/nginx.conf}\n",
	)
	if spec.Blocked(lines) {
		t.Fatalf("%+v", lines)
	}
	var names []string
	for _, f := range p.Files {
		names = append(names, f.Path)
	}
	if want := []string{"conf.d/a.conf", "conf.d/b.conf", "init/run.sh", "nginx.conf"}; !slices.Equal(names, want) {
		t.Fatal(names)
	}
	if !p.Files[2].Run {
		t.Error("a script lost its mark")
	}
	if got, want := p.Files[3].Fill.String(), "proxy_pass http://app; # $host [stash:notes/DB_PASSWORD] [address:host] $DB_PASSWORD\nuser $OTHER_NAME;\n"; got != want {
		t.Errorf("filled:\n%s\nwant:\n%s", got, want)
	}
	for code, want := range map[spec.Code]string{
		spec.FileReadOnly: "said compose.yaml ./files/conf.d", spec.FillLeft: "said files/nginx.conf OTHER_NAME",
		spec.StartSecret: "said compose.yaml ./files/nginx.conf",
	} {
		if got := said(lines, code); !slices.Equal(got, []string{want}) {
			t.Errorf("%s: %q", code, got)
		}
	}
	if got := said(lines, spec.FileUnused); len(got) != 4 {
		t.Error(got)
	}
	for i := range p.Services {
		p.Services[i].Image.Digest = "sha256:" + strings.Repeat("e", 64)
	}
	if err := spec.Check(p); err != nil {
		t.Error("a machine would refuse the plan")
	}
	b, err := spec.Encode(p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := spec.Decode(b); err != nil {
		t.Error("the plan does not come back")
	}
	q := p
	q.Files = slices.Clone(p.Files)
	q.Files[0].Sum = strings.Repeat("f", 64)
	if d := spec.Diff(p, q); len(d) != 1 || d[0].What != spec.OwnFile || d[0].Weight != spec.More || d[0].Subject != "conf.d/a.conf" {
		t.Errorf("%+v", d)
	}
}

func TestAFileThatDoesNotReachTheAppIsSaid(t *testing.T) {
	t.Parallel()
	_, lines := readOwn("./nginx.conf:/etc/nginx/nginx.conf:ro, './conf.d:/x', './app.yaml:/etc/app.yaml', './site.d:/site.d', ./.ssh:/root/.ssh, './init:/init'",
		"  start: [{from: ./files/init, to: ./init}]\n")
	if got := said(lines, spec.OwnBeside); !slices.Equal(got, []string{"said compose.yaml nginx.conf", "said compose.yaml conf.d"}) {
		t.Error(got)
	}
	if got := said(lines, spec.OwnFileMissing); !slices.Equal(got, []string{"said compose.yaml app.yaml"}) {
		t.Error(got)
	}
}

func TestEveryFaultOfOwnFiles(t *testing.T) {
	t.Parallel()
	const data = "./data:/data"
	start := func(from, to string) string { return "  start: [{from: '" + from + "', to: '" + to + "'}]\n" }
	fill := func(name string) string { return "  fill: ['" + name + "']\n" }
	for _, x := range []struct {
		volumes, block string
		code           spec.Code
	}{
		{"./files/nothing:/x:ro", "", spec.NoFile},
		{"./files/conf:/x:ro", "", spec.NoFile},
		{"./files/../data:/x", "", spec.PathUp},
		{data, fill("nginx.conf"), spec.OutsideFiles},
		{data, fill("/etc/passwd"), spec.OutsideFiles},
		{data, fill("./files/../x"), spec.OutsideFiles},
		{data, fill("./files/none"), spec.NoFile},
		{data, fill("./files/conf.d"), spec.FillFolder},
		{data, fill("./files/logo.png"), spec.FillBinary},
		{data, fill("./files/big.txt"), spec.FillLarge},
		{data, "  fill: ./files/nginx.conf\n", spec.WrongForm},
		{data, start("./data/x", "./data/y"), spec.OutsideFiles},
		{data, start("./files/none", "./data/y"), spec.NoFile},
		{data, start("./files/plain.txt", "./data/../y"), spec.PathUp},
		{data, start("./files/plain.txt", "./files/y"), spec.StartTarget},
		{data, start("./files/plain.txt", "./.popcan/y"), spec.StartTarget},
		{data, start("./files/plain.txt", "/DATA/Photos/y"), spec.StartTarget},
		{data, start("./files/plain.txt", "./data"), spec.StartTarget},
		{data, start("./files/plain.txt", "./other/y"), spec.StartFolder},
		{data, "  start: [{from: ./files/plain.txt}]\n", spec.Missing},
		{data, "  start: [{to: ./data/x}]\n", spec.Missing},
		{data, "  start: [{from: ./files/plain.txt, to: ./data/x, mode: 1}]\n", spec.UnknownLine},
		{data, "  start: [./files/plain.txt]\n", spec.WrongForm},
		{data, "  start: [{from: ./files/plain.txt, to: ./data/x}, {from: ./files/conf.d, to: ./data/x/y}]\n", spec.TargetTwice},
	} {
		p, lines := readOwn(x.volumes, x.block)
		if got := said(lines, x.code); len(got) != 1 || !strings.HasPrefix(got[0], "refused") || p.App != "" {
			t.Errorf("%s %s: %+v", x.volumes, x.block, lines)
		}
	}
	if _, lines := readOwn("./files/plain.txt:/x:ro", fill("./files/plain.txt")); spec.Blocked(lines) || len(said(lines, spec.FillNothing)) != 1 {
		t.Errorf("%+v", lines)
	}
	if p, lines := Read(Files{Compose: []byte("name: a\nservices: {w: {image: x/y:1, volumes: ['files:/f', '/DATA/AppData/a/files:/g']}}\nvolumes: {files: {}}\n")}, berlin); len(said(lines, spec.NoFile)) != 0 {
		t.Errorf("a volume of that name is the app's own: %+v %+v", p, lines)
	}
}

func TestAMachineRefusesFilesThatDoNotFit(t *testing.T) {
	t.Parallel()
	good, lines := readOwn("./files/conf.d:/etc/conf.d:ro, ./data:/data", "  start: [{from: ./files/plain.txt, to: ./data/x}]\n")
	if spec.Blocked(lines) {
		t.Fatal(lines)
	}
	good.Services[0].Image.Digest = "sha256:" + strings.Repeat("e", 64)
	if err := spec.Check(good); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(p *spec.Plan){
		"up":        func(p *spec.Plan) { p.Files[0].Path = "../x" },
		"sum":       func(p *spec.Plan) { p.Files[0].Sum = "x" },
		"size":      func(p *spec.Plan) { p.Files[0].Size = spec.MaxFile + 1 },
		"order":     func(p *spec.Plan) { p.Files[0], p.Files[1] = p.Files[1], p.Files[0] },
		"writable":  func(p *spec.Plan) { p.Services[0].Mounts[1].ReadOnly = false },
		"not there": func(p *spec.Plan) { p.Services[0].Mounts[1].Name = "none" },
		"from":      func(p *spec.Plan) { p.Start[0].From = "none" },
		"to":        func(p *spec.Plan) { p.Start[0].To = "elsewhere/x" },
		"kept":      func(p *spec.Plan) { p.Start[0].To = ".popcan/x" },
	} {
		p := good
		p.Files, p.Start = slices.Clone(good.Files), slices.Clone(good.Start)
		p.Services = slices.Clone(good.Services)
		p.Services[0].Mounts = slices.Clone(good.Services[0].Mounts)
		change(&p)
		if spec.Check(p) == nil {
			t.Error(name, "was taken")
		}
	}
}
