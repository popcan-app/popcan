package compose

import (
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func withFiles(compose, over string, texts map[string]string) (spec.Plan, []spec.Line) {
	own := map[string]Own{"logo.png": {Sum: strings.Repeat("c", 64), Size: 9, Binary: true}}
	for name, text := range texts {
		own[name] = Own{Sum: strings.Repeat("a", 64), Size: int64(len(text)), Text: text}
	}
	return Read(Files{Compose: []byte(compose), Override: []byte(over), Own: own}, berlin)
}

const envBase = `name: notes
services:
  web:
    image: example.org/notes:1
    environment: {LEVEL: high, EMPTY: }
    env_file: %
x-popcan:
  version: 1
  web: {service: web, port: 80}
  secrets: {DB_PASSWORD: {make: password}}
`

func envOf(list string) string { return strings.Replace(envBase, "%", list, 1) }

func TestVariablesOfAnEnvFile(t *testing.T) {
	t.Parallel()
	p, lines := withFiles(envOf("[./files/a.env, {path: files/b.env, format: raw}, {path: ./files/none.env, required: false}]"),
		"services: {web: {env_file: ./files/c.env}}", map[string]string{
			"a.env": "# note\r\n\r\nLEVEL=low\r\nEMPTY=filled\nexport PLAIN = a b  # note\nHASH=a#b\nDB=postgres://u:$DB_PASSWORD@db/${NAME:-x}\n" +
				"SINGLE='$HOME \\n # x' # note\nDOUBLE=\"one\\n\\\"two\\\" \\$HOME $PUID\"\nLONG=\"first\nsecond\"\nAPP_URL=http://localhost\nLATER=1\nNONE=\nALONE\nPUID\n",
			"b.env": "RAW=\"$HOME\" # x\n",
			"c.env": "LATER=2\n",
		})
	if spec.Blocked(lines) || len(spec.Unanswered(lines)) > 0 {
		t.Fatalf("%+v", lines)
	}
	got := map[string]string{}
	for _, v := range p.Services[0].Env {
		got[v.Name] = v.Value.String()
	}
	for name, want := range map[string]string{
		"LEVEL": "high", "EMPTY": "filled", "PLAIN": "a b", "HASH": "a#b", "DB": "postgres://u:[stash:notes/DB_PASSWORD]@db/x", "SINGLE": "$HOME \\n # x",
		"DOUBLE": "one\n\"two\" $HOME 1000", "LONG": "first\nsecond", "APP_URL": "[address:whole]", "LATER": "2", "NONE": "", "PUID": "1000", "RAW": "\"$HOME\" # x",
	} {
		if v, ok := got[name]; !ok || v != want {
			t.Errorf("%s is %q, want %q", name, v, want)
		}
	}
	if len(got) != 13 {
		t.Errorf("%v", got)
	}
	if len(p.Files) != 3 || len(said(lines, spec.FileUnused)) != 1 {
		t.Errorf("%+v %+v", p.Files, lines)
	}
	if got := said(lines, spec.NoFile); !slices.Equal(got, []string{"dropped compose.yaml ./files/none.env"}) {
		t.Error(got)
	}
	if got := said(lines, spec.NoValue); !slices.Equal(got, []string{"dropped files/a.env ALONE"}) {
		t.Error(got)
	}
	if got := said(lines, spec.AddressHere); !slices.Equal(got, []string{"said files/a.env APP_URL"}) {
		t.Error(got)
	}
}

func TestAPasswordInAnEnvFileIsNamed(t *testing.T) {
	t.Parallel()
	const word = "q8Zr2LxV7mKp4TdW9sBn"
	_, lines := withFiles(envOf("./files/a.env"), "", map[string]string{"a.env": "LEVEL=1\nMAIL_PASSWORD=" + word + "\nOTHER_PASSWORD=" + word + "\nKEY=<your key>\n"})
	i := slices.IndexFunc(lines, func(l spec.Line) bool { return l.Code == spec.LooksSecret })
	if i < 0 || lines[i].Line != 2 || lines[i].Detail != "files/a.env" || lines[i].Answer != spec.Said || len(said(lines, spec.LooksSecret)) != 1 {
		t.Errorf("%+v", lines)
	}
	if got := spec.Unanswered(lines); !slices.Equal(got, []string{"KEY"}) {
		t.Error(got)
	}
	for _, l := range lines {
		if strings.Contains(l.Detail, word) {
			t.Errorf("the password is told: %+v", l)
		}
	}
}

func TestEveryFaultOfAnEnvFile(t *testing.T) {
	t.Parallel()
	for _, x := range []struct {
		list, text, file string
		code             spec.Code
	}{
		{".env", "", File, spec.OutsideFiles},
		{"[/etc/environment]", "", File, spec.OutsideFiles},
		{"[{path: ../a.env, required: false}]", "", File, spec.OutsideFiles},
		{"./files/none.env", "", File, spec.NoFile},
		{"./files/conf", "", File, spec.BadValue},
		{"./files/logo.png", "", File, spec.BadValue},
		{"[{required: true}]", "", File, spec.Missing},
		{"[{path: ./files/a.env, format: json}]", "", File, spec.BadValue},
		{"[{path: ./files/a.env, more: 1}]", "", File, spec.UnknownLine},
		{"./files/a.env", "A=1\nq8Zr2LxV 7mKp4\n", "files/a.env", spec.WrongForm},
		{"./files/a.env", "A=\"open\n", "files/a.env", spec.WrongForm},
		{"./files/a.env", "A='a' b\n", "files/a.env", spec.WrongForm},
		{"./files/a.env", "A=${B\n", "files/a.env", spec.BadVariable},
		{"./files/a.env", strings.Repeat("A=1\n", maxList+1), "files/a.env", spec.TooMuch},
	} {
		p, lines := withFiles(envOf(x.list), "", map[string]string{"a.env": x.text, "conf/b.env": "B=1"})
		if got := said(lines, x.code); len(got) != 1 || !strings.HasPrefix(got[0], "refused "+x.file) || p.App != "" {
			t.Errorf("%s %q: %+v", x.list, x.text, lines)
		}
	}
}

func TestAFileOfOpenQuotesIsNotReadOverAndOver(t *testing.T) {
	t.Parallel()
	_, lines := withFiles(envOf("./files/a.env"), "", map[string]string{"a.env": strings.Repeat("A='\n", 3) + strings.Repeat("A=\"\n", spec.MaxFill/4-3)})
	if got := said(lines, spec.WrongForm); len(got) == 0 || len(got) > maxSaid {
		t.Error(len(got))
	}
	_, lines = withFiles(envOf("./files/a.env"), "", map[string]string{"a.env": strings.Repeat("A\n=", spec.MaxFill/3)})
	if got := said(lines, spec.WrongForm); len(got) != maxSaid {
		t.Error(len(got))
	}
}

const textsBase = `name: notes
services:
  web:
    image: example.org/notes:1
    configs: [short, {source: long, target: /etc/app.conf}]
    secrets: [db, {source: other, target: key}, {source: other, target: /etc/key, mode: 0400}]
configs:
  short: {content: a}
  long: {file: ./files/app.conf}
secrets:
  db: {file: ./files/db.txt}
  other: {file: ./files/other.txt}
x-popcan:
  version: 1
  fill: [./files/db.txt]
  secrets: {DB_PASSWORD: {make: password}}
`

func TestFilesOfConfigsAndSecrets(t *testing.T) {
	t.Parallel()
	texts := map[string]string{"app.conf": "level = $5", "db.txt": "$DB_PASSWORD", "other.txt": "hunter2"}
	p, lines := withFiles(textsBase, "", texts)
	if spec.Blocked(lines) {
		t.Fatalf("%+v", lines)
	}
	var got []string
	for _, m := range p.Services[0].Mounts {
		if !m.ReadOnly {
			t.Errorf("%s can be written", m.Target)
		}
		got = append(got, m.Target+" "+string(m.Kind)+" "+m.Name)
	}
	if want := []string{
		"/etc/app.conf files app.conf", "/etc/key files other.txt", "/run/secrets/db files db.txt", "/run/secrets/key files other.txt", "/short config short",
	}; !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
	if len(p.Configs) != 1 || len(p.Files) != 3 {
		t.Errorf("%+v %+v", p.Configs, p.Files)
	}
	if got := said(lines, spec.LooksSecret); !slices.Equal(got, []string{"said files/other.txt files/other.txt"}) {
		t.Error(got)
	}
	p.Services[0].Image.Digest = "sha256:" + strings.Repeat("e", 64)
	if err := spec.Check(p); err != nil {
		t.Error("a machine would refuse the plan")
	}
	for from, to := range map[string]struct {
		text string
		code spec.Code
	}{
		"{file: ./files/app.conf}":  {"{file: ./app.conf}", spec.OutsideFiles},
		"{file: ./files/db.txt}":    {"{file: ./files/none}", spec.NoFile},
		"{file: ./files/other.txt}": {"{environment: X}", spec.NotSupported},
		"{content: a}":              {"{content: a, file: ./files/app.conf}", spec.WrongForm},
		"[db,":                      {"[gone,", spec.UnknownFolder},
		"db: {file":                 {"db: {name: x}\n  more: {file", spec.Missing},
	} {
		p, lines := withFiles(strings.Replace(textsBase, from, to.text, 1), "", texts)
		if got := said(lines, to.code); len(got) != 1 || !strings.HasPrefix(got[0], "refused") || p.App != "" {
			t.Errorf("%s: %+v", to.text, lines)
		}
	}
}
