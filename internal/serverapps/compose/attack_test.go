package compose

import (
	"bytes"
	"fmt"
	"path"
	"reflect"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func codes(lines []spec.Line) []spec.Code {
	var out []spec.Code
	for _, l := range lines {
		if l.Answer == spec.Refused {
			out = append(out, l.Code)
		}
	}
	return out
}

func web(body string) string {
	return "name: demo\nservices:\n  web:\n    image: example.com/a:1\n" + body
}

func TestNoWayAroundARule(t *testing.T) {
	t.Parallel()
	for body, want := range map[string]spec.Code{
		"    volumes: ['/var/run//docker.sock:/s']":                                   spec.EngineSocket,
		"    volumes: ['/var/../run/docker.sock:/s']":                                 spec.EngineSocket,
		"    volumes: ['/run/user/2100/podman/podman.sock:/s']":                       spec.EngineSocket,
		"    volumes: ['/var/run:/run2']":                                             spec.MachinePath,
		"    volumes: ['/DATA/AppData/:/all']":                                        spec.AllApps,
		"    volumes: ['./.popcan/web/data:/a']":                                      spec.BadValue,
		"    volumes: ['.popcan:/a']\nvolumes: { .popcan: {} }":                       spec.BadName,
		"    volumes: ['/DATA/./AppData:/all']":                                       spec.AllApps,
		"    volumes: ['/DATAX/a:/a']":                                                spec.MachinePath,
		"    volumes: ['/DATA/AppData/$$AppID/../x:/a']":                              spec.PathUp,
		"    volumes: ['/etc/localtime/../shadow:/a']":                                spec.PathUp,
		"    volumes: ['${UP:-..}/x:/a']":                                             spec.PathUp,
		"    volumes: ['./a:/a/../../proc']":                                          spec.BadTarget,
		"    volumes: [{ type: bind, source: /etc, target: /a, x-popcan: 1 }]":        spec.MachinePath,
		"    volumes: [{ type: volume, source: /etc, target: /a }]":                   spec.UnknownFolder,
		"    network_mode: 'ho${EMPTY:-}st'":                                          spec.HostNetwork,
		"    network_mode: HOST":                                                      spec.OtherNetwork,
		"    privileged: 'true'":                                                      spec.FullRights,
		"    privileged: yes":                                                         spec.BadValue,
		"    <<: { privileged: true }":                                                spec.FullRights,
		"    \"privi\\x6ceged\": true":                                                spec.FullRights,
		"    Privileged: true":                                                        spec.UnknownLine,
		"    cap_add: ALL":                                                            spec.KernelRight,
		"    devices: { a: b }":                                                       spec.Device,
		"    deploy: { resources: { reservations: { devices: x } } }":                 spec.Graphics,
		"    deploy: { resources: { limits: { devices: [x] } } }":                     spec.UnknownLine,
		"    healthcheck: { disable: true, privileged: true }":                        spec.UnknownLine,
		"    extra_hosts: { a: '::1' }":                                               spec.MachineAddress,
		"    extra_hosts: ['a=[::ffff:127.0.0.1]']":                                   spec.MachineAddress,
		"    environment: { A: $" + strings.Repeat("B", 201) + " }":                   spec.BadVariable,
		"    environment: { A: '${B:-$$}' }":                                          spec.BadVariable,
		"    image: example.com/a:1":                                                  spec.KeyTwice,
		"    environment: { A: 1, A: 2 }":                                             spec.KeyTwice,
		"    environment: { \"A\\n\": 1 }":                                            spec.BadName,
		"    environment: { A: \"a\\0b\" }":                                           spec.BadValue,
		"    ports: [010]":                                                            spec.BadValue,
		"    ports: [{ target: 010 }]":                                                spec.BadValue,
		"    extra_hosts: ['a=::ffff:0.0.0.0']":                                       spec.MachineAddress,
		"    volumes: [/a/b, /a-b]":                                                   spec.FolderTwice,
		"    volumes: [{ type: tmpfs, source: /etc, target: /a }]":                    spec.WrongForm,
		"    volumes: [{ type: bind, source: ./a, target: /a, tmpfs: { size: 1m } }]": spec.WrongForm,
		"    volumes: ['v:/v']\nvolumes: { v: { x-popcan: { folder: $OTHER } } }":     spec.BadValue,
		"    mem_limit: 1g\n    deploy: { resources: { limits: { memory: 2g } } }":    spec.KeyTwice,
		"x-popcan: { version: 1, conect: }":                                           spec.UnknownLine,
		"    container_name: 'a b'":                                                   spec.BadName,
		"    env_file: [{ path: /etc/shadow }]":                                       spec.OutsideFiles,
		"    env_file: ../other/app.env":                                              spec.OutsideFiles,
		"    configs: [a]\nconfigs: { a: { file: /etc/shadow } }":                     spec.OutsideFiles,
		"    secrets: [a]\nsecrets: { a: { file: ./files/../../a } }":                 spec.OutsideFiles,
		"x-popcan: { version: 1, secrets: { ../mail/x: { make: password } } }":        spec.BadName,
		"x-popcan: { version: 1, admin: { login: a, password: 'stash:demo/other' } }": spec.OtherStash,
	} {
		plan, lines := Read(Files{Compose: []byte(web(body))}, berlin)
		if !slices.Contains(codes(lines), want) {
			t.Errorf("%s: %v, want %s", body, lines, want)
		}
		if !reflect.DeepEqual(plan, spec.Plan{}) {
			t.Errorf("%s: a plan in spite of a refused line", body)
		}
	}
}

func TestTheOverrideCannotHideAnything(t *testing.T) {
	t.Parallel()
	base := web("    volumes: ['./a:/a']")
	for over, want := range map[string]spec.Code{
		"name: other": "",
		"services: { web: { volumes: ['/etc:/a'] } }":           spec.MachinePath,
		"services: { web: { volumes: !override ['/etc:/b'] } }": spec.MachinePath,
		"services: { web: !override { privileged: true } }":     spec.FullRights,
		"services: { more: { build: . } }":                      spec.NotSupported,
		"services: { web: { image: !reset null } }":             spec.Missing,
	} {
		_, lines := Read(Files{Compose: []byte(base), Override: []byte(over)}, Vars{App: "demo"})
		if want == "" {
			want = spec.OtherName
		}
		if !slices.Contains(codes(lines), want) {
			t.Errorf("%s: %v, want %s", over, lines, want)
		}
	}
}

func TestASecretThatIsNotAskedForIsNotUsed(t *testing.T) {
	t.Parallel()
	base := web("    environment: { A: $KEY }\nx-popcan: { version: 1, secrets: { KEY: { make: password } } }")
	for over, want := range map[string]bool{
		"x-popcan: { secrets: { KEY: !reset null } }":   true,
		"x-popcan: !reset null":                         true,
		"x-popcan: !override { version: 1 }":            true,
		"x-popcan: { secrets: { MORE: { ask: Why } } }": false,
	} {
		_, lines := Read(Files{Compose: []byte(base), Override: []byte(over)}, berlin)
		if got := slices.Contains(codes(lines), spec.UnknownVariable); got != want {
			t.Errorf("%s: %v", over, lines)
		}
	}
}

func TestAnImageIsNotOnTheMachineItself(t *testing.T) {
	t.Parallel()
	for _, image := range []string{"localhost:5000/a:1", "localhost.:5000/a:1", "a.localhost/a:1", "127.0.0.1/a:1", "127.1:80/a:1", "0x7f.1/a:1", "2130706433:80/a:1"} {
		if _, lines := Read(Files{Compose: []byte("name: demo\nservices: { web: { image: '" + image + "' } }")}, berlin); !slices.Contains(codes(lines), spec.BadImage) {
			t.Errorf("%s: %v", image, lines)
		}
	}
}

func TestAnOverrideAddsToTheOtherForm(t *testing.T) {
	t.Parallel()
	plan, lines := Read(Files{
		Compose:  []byte(web("    extra_hosts: { a: 192.0.2.1 }\n    tmpfs: /a\n    ports: ['80']")),
		Override: []byte("services: { web: { extra_hosts: ['b:192.0.2.2'], tmpfs: [/b] }, more: !override { image: 'example.com/b:1', privileged: !reset null } }"),
	}, berlin)
	if spec.Blocked(lines) || len(plan.Services) != 2 {
		t.Fatalf("%v", lines)
	}
	if s, _ := plan.Service("web"); len(s.Hosts) != 2 || len(s.Mounts) != 2 {
		t.Errorf("%v %v", s.Hosts, s.Mounts)
	}
}

func TestALineNamesItsServiceWithADot(t *testing.T) {
	t.Parallel()
	_, lines := Read(Files{Compose: []byte("name: demo\nservices: { my.app: { image: 'example.com/a:1', privileged: true } }")}, berlin)
	if len(lines) != 1 || lines[0].Service != "my.app" {
		t.Errorf("%v", lines)
	}
}

func TestLimits(t *testing.T) {
	t.Parallel()
	many := func(n int, line string) string {
		var b strings.Builder
		for i := range n {
			fmt.Fprintf(&b, line, i)
		}
		return b.String()
	}
	for name, c := range map[string]struct {
		file string
		want spec.Code
	}{
		"size":      {web("# " + strings.Repeat("x", MaxFile)), spec.FileTooLarge},
		"services":  {"name: demo\nservices:\n" + many(MaxServices+1, "  s%d: { image: 'example.com/a:1' }\n"), spec.TooMuch},
		"variables": {web("    environment:\n" + many(maxList+1, "      V%d: 1\n")), spec.TooMuch},
		"mounts":    {web("    volumes:\n" + many(maxList+1, "      - ./a%[1]d:/a%[1]d\n")), spec.TooMuch},
		"nodes":     {web("x-a: [" + strings.Repeat("1,", MaxNodes) + "1]"), spec.TooMuch},
		"flow":      {web("x-a: " + strings.Repeat("[", 9000)), spec.NotYAML},
		"key":       {web("    " + strings.Repeat("k", MaxKey+1) + ": 1"), spec.AboveLimit},
		"text":      {"name: demo\nx-a: &a " + strings.Repeat("t", 200<<10) + "\nx-b: [*a, *a, *a, *a, *a, *a]\n", spec.TooMuch},
		"bad keys":  {"name: demo\nx-a: &a {" + strings.Repeat("[]: ,", 20000) + "}\nx-b: [" + strings.Repeat("*a,", 30000) + "]\n", spec.TooMuch},
		"plan":      {web("    command: [&a \"" + strings.Repeat("<", 200<<10) + "\", *a, *a, *a]"), spec.TooMuch},
		"lines":     {web(many(MaxLines+5, "    unknown%d: 1\n")), spec.TooMuch},
	} {
		_, lines := Read(Files{Compose: []byte(c.file)}, berlin)
		if !slices.Contains(codes(lines), c.want) {
			t.Errorf("%s: %d lines without %s", name, len(lines), c.want)
		}
		if len(lines) > MaxLines+1 {
			t.Errorf("%s: %d lines", name, len(lines))
		}
	}
	if _, lines := Read(Files{Compose: []byte("name: demo\nservices:\n" + many(MaxServices, "  s%d: { image: 'example.com/a:1' }\n"))}, berlin); spec.Blocked(lines) {
		t.Errorf("%v", lines)
	}
}

func TestALineNobodyKnowsIsRefusedEverywhere(t *testing.T) {
	t.Parallel()
	free := []string{"environment", "labels", "extra_hosts", "depends_on", "networks", "volumes", "configs", "secrets", "folders", "services", "logging"}
	tried := 0
	for _, path := range casesOf(t) {
		files, _, _ := filesOf(t, path)
		if _, lines := Read(files, berlin); spec.Blocked(lines) || len(files.Override) > 0 {
			continue
		}
		var doc yaml.Node
		if err := yaml.Unmarshal(files.Compose, &doc); err != nil {
			t.Fatal(err)
		}
		var walk func(n *yaml.Node, key string)
		walk = func(n *yaml.Node, key string) {
			if n.Kind == yaml.MappingNode && !slices.Contains(free, key) {
				kept := n.Content
				n.Content = append(slices.Clone(kept), &yaml.Node{Kind: yaml.ScalarNode, Value: "surprise"}, &yaml.Node{Kind: yaml.ScalarNode, Value: "1"})
				b, err := yaml.Marshal(&doc)
				if err != nil {
					t.Fatal(err)
				}
				n.Content = kept
				tried++
				if _, lines := Read(Files{Compose: b}, berlin); !slices.Contains(codes(lines), spec.UnknownLine) {
					t.Errorf("%s: a new line below %q was not refused: %v", path, key, lines)
				}
			}
			for i, c := range n.Content {
				if n.Kind != yaml.MappingNode {
					walk(c, "")
					continue
				}
				if name := n.Content[i-i%2].Value; i%2 == 1 && (!strings.HasPrefix(name, "x-") || name == "x-popcan") && name != "labels" && name != "logging" {
					walk(c, name)
				}
			}
		}
		walk(&doc, "")
	}
	if tried < 140 {
		t.Errorf("only %d places tried", tried)
	}
}

func TestTheOwnerAnswersForAVariable(t *testing.T) {
	t.Parallel()
	const file = `name: demo
services:
  web:
    image: example.com/a:$VERSION
    ports: ['$PORT:80']
    depends_on: [$OTHER]
    volumes: [{ type: $HOW, source: ./a, target: /a }, 'b$SUFFIX:/b', './b:/c']
    environment: ['A=$WORD-$WORD', 'B=${WORD:-fallback}', 'C=$AppID', 'D=$KEY']
  db: { image: 'example.com/b:1' }
volumes: { b: {}, b2: {} }
x-popcan: { version: 1, secrets: { KEY: { make: password } }, copies: { folders: { b2: skip } } }`
	files := Files{Compose: []byte(file)}
	plan, lines := Read(files, berlin)
	want := []string{"HOW", "OTHER", "PORT", "SUFFIX", "VERSION", "WORD"}
	if got := spec.Unanswered(lines); !slices.Equal(got, want) || spec.Blocked(lines) || !reflect.DeepEqual(plan, spec.Plan{}) {
		t.Fatalf("%v %+v", got, lines)
	}
	vars := berlin
	vars.Answers = map[string]string{"HOW": "bind", "OTHER": "db", "PORT": "8080", "SUFFIX": "2", "VERSION": "1", "WORD": "$TZ", "AppID": "other", "KEY": "mine"}
	plan, lines = Read(files, vars)
	if spec.Blocked(lines) || len(spec.Unanswered(lines)) > 0 {
		t.Fatalf("%+v", lines)
	}
	sound(t, plan)
	web, _ := plan.Service("web")
	var env []string
	for _, v := range web.Env {
		env = append(env, v.Name+"="+v.Value.String())
	}
	if !slices.Equal(env, []string{"A=$TZ-$TZ", "B=$TZ", "C=demo", "D=[stash:demo/KEY]"}) || web.Image.Tag != "1" || len(web.Needs) != 1 || len(web.Mounts) != 3 {
		t.Fatalf("%s %+v", env, web)
	}
}

func TestAnAnswerOpensNoWayAroundARule(t *testing.T) {
	t.Parallel()
	for body, want := range map[string]spec.Code{
		"    privileged: $X":     spec.FullRights,
		"    network_mode: $X":   spec.HostNetwork,
		"    volumes: ['$X:/a']": spec.EngineSocket,
		"    volumes: [{ type: bind, source: $X, target: /a }]": spec.EngineSocket,
		"    volumes: ['./$X:/a']":                              spec.PathUp,
		"    environment: { A: $X }":                            spec.BadValue,
		"    mem_limit: $X":                                     spec.BadValue,
		"    restart: $X":                                       spec.BadValue,
		"    ports: [{ target: $X }]":                           spec.BadValue,
	} {
		answer := map[spec.Code]string{
			spec.FullRights: "true", spec.HostNetwork: "host", spec.EngineSocket: "/run/docker.sock", spec.PathUp: "../hunter2", spec.BadValue: "hunter2\x00",
		}[want]
		vars := berlin
		vars.Answers = map[string]string{"X": answer}
		_, lines := Read(Files{Compose: []byte(web(body))}, vars)
		if !slices.Contains(codes(lines), want) {
			t.Errorf("%s: %v, want %s", body, lines, want)
		}
		for _, l := range lines {
			if strings.Contains(l.Detail, "hunter2") || strings.Contains(l.Detail, "docker.sock") {
				t.Errorf("%s: shows the answer", body)
			}
		}
	}
	vars := berlin
	vars.Answers = map[string]string{"X": strings.Repeat("a", 64<<10)}
	var body strings.Builder
	for i := range 40 {
		fmt.Fprintf(&body, "      A%d: $X\n", i)
	}
	if _, lines := Read(Files{Compose: []byte(web("    environment:\n" + body.String()))}, vars); !slices.Contains(codes(lines), spec.TooMuch) {
		t.Errorf("%v", codes(lines))
	}
	for answer, want := range map[string]spec.Code{"a\x00b": spec.BadValue, "\xff": spec.BadValue, strings.Repeat("a", MaxText+1): spec.TooMuch} {
		vars.Answers = map[string]string{"X": answer}
		for _, body := range []string{"    environment: [X]", "    environment: { X: }"} {
			if _, lines := Read(Files{Compose: []byte(web(body))}, vars); !slices.Contains(codes(lines), want) {
				t.Errorf("%s: %v, want %s", body, codes(lines), want)
			}
		}
	}
}

func TestWhatNoAnswerCanMendIsRefusedAtOnce(t *testing.T) {
	t.Parallel()
	for body, want := range map[string]spec.Code{
		"    devices: ['$X:/dev/a']":    spec.Device,
		"    cap_add: [$X]":             spec.KernelRight,
		"    surprise: { a: $X }":       spec.UnknownLine,
		"    environment: { A: '$X$' }": spec.BadVariable,
	} {
		if _, lines := Read(Files{Compose: []byte(web(body))}, berlin); !slices.Contains(codes(lines), want) || len(spec.Unanswered(lines)) != 1 {
			t.Errorf("%s: %v", body, lines)
		}
	}
}

func FuzzRead(f *testing.F) {
	for _, path := range casesOf(f) {
		b, err := readCase(path)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(b.Compose, b.Override)
	}
	f.Fuzz(func(t *testing.T, base, over []byte) {
		files := Files{Compose: base, Override: over}
		plan, lines := Read(files, berlin)
		again, repeated := Read(files, berlin)
		if !reflect.DeepEqual(plan, again) || !slices.Equal(lines, repeated) {
			t.Fatal("not the same twice")
		}
		if len(lines) > MaxLines+1 {
			t.Fatalf("%d lines", len(lines))
		}
		for _, l := range lines {
			if l.Line < 1 || l.File == "" || l.Code == "" {
				t.Fatal("a line without its place")
			}
		}
		if names := spec.Unanswered(lines); len(names) > 0 {
			if !reflect.DeepEqual(plan, spec.Plan{}) {
				t.Fatal("a plan without a value it needs")
			}
			plan, lines = Read(files, answering(names))
			if len(spec.Unanswered(lines)) > 0 {
				t.Fatal("asks for what it was given")
			}
		}
		if spec.Blocked(lines) {
			return
		}
		sound(t, plan)
	})
}

func answering(names []string) Vars {
	vars := berlin
	vars.Answers = map[string]string{}
	for _, name := range names {
		vars.Answers[name] = "7"
	}
	return vars
}

func sound(t *testing.T, p spec.Plan) {
	t.Helper()
	b, err := spec.Encode(p)
	if err != nil {
		t.Fatal(err)
	}
	back, err := spec.Decode(b)
	if err != nil {
		t.Fatal("a plan that cannot be read back")
	}
	if c, err := spec.Encode(back); err != nil || !bytes.Equal(b, c) {
		t.Fatal("a plan changes when it is stored")
	}
	if len(p.Order) != len(p.Services) || len(p.Services) == 0 {
		t.Fatal("the order misses a service")
	}
	own := func(text spec.Text) {
		for _, part := range text {
			if part.Secret != "" && !strings.HasPrefix(part.Secret, "stash:"+p.App+"/") {
				t.Fatal("a secret of somebody else")
			}
			if part.Secret != "" && !slices.ContainsFunc(p.Secrets, func(s spec.Secret) bool { return s.Ref == part.Secret }) {
				t.Fatal("a secret nobody asks for")
			}
		}
	}
	for _, s := range p.Services {
		if s.Limits.Memory <= 0 || s.Limits.MemoryAndSwap != s.Limits.Memory || s.Limits.Processes <= 0 {
			t.Fatal("no limit")
		}
		for _, v := range s.Env {
			own(v.Value)
		}
		for _, v := range append(slices.Clone(s.Command), s.Entrypoint...) {
			own(v)
		}
		for _, m := range s.Mounts {
			if strings.HasPrefix(m.Name, "/") || climbs(m.Name) || path.Clean(m.Target) != m.Target || !strings.HasPrefix(m.Target, "/") || !mountable(m.Target) {
				t.Fatal("a mount outside")
			}
		}
	}
}
