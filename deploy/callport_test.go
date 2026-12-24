package deploy

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestTheInstallerOpensOnePortForCallSound(t *testing.T) {
	t.Parallel()
	labelled := func(v string) string {
		return strings.Replace(serverJSON(homePort, dockerMounts), `"Config":{`, `"Config":{"Labels":{"app.popcan.call-port":"`+v+`"},`, 1)
	}
	if labelled("x") == labelled("y") {
		t.Fatal("the fake server has no settings")
	}
	const taken = "  sl  local_address rem_address\n   1: 00000000:4E20 00000000:0000 07\n"
	for name, c := range map[string]struct {
		server string
		udp    string
		args   []string
		code   int
		want   string
		not    string
	}{
		"a new server":                {want: "--label app.popcan.call-port=20000 -p 20000:20000/udp"},
		"a server from before":        {server: serverJSON(homePort, dockerMounts), want: "-p 20000:20000/udp"},
		"another port":                {args: []string{"--call-port", "21000"}, want: "-p 21000:21000/udp", not: "20000"},
		"beside git":                  {args: []string{"--git-port", "2222", "--call-port", "21000"}, want: "app.popcan.git-port=2222 --label app.popcan.call-port=21000 -p 21000:21000/udp"},
		"closed":                      {args: []string{"--call-port", "off"}, want: "app.popcan.call-port=off", not: "/udp"},
		"closed before":               {server: labelled("off"), want: "app.popcan.call-port=off", not: "/udp"},
		"another port before":         {server: labelled("21000"), want: "-p 21000:21000/udp"},
		"the port is somebody else's": {udp: taken, want: "app.popcan.call-port=20000", not: "/udp"},
		"no port":                     {args: []string{"--call-port"}, code: 1},
		"no number":                   {args: []string{"--call-port", "20000/tcp"}, code: 1},
		"a privileged port":           {args: []string{"--call-port", "80"}, code: 1},
		"too high":                    {args: []string{"--call-port", "65536"}, code: 1},
	} {
		t.Run(name, func(t *testing.T) {
			dir, env := fakeDocker(t, c.server)
			write(t, filepath.Join(dir, "udp"), c.udp)
			write(t, filepath.Join(dir, "calls"), "")
			code, out := runWith(t, env, hostStubs+"nohup() { :; }\npull_pinned() { :; }\nPROC_NET="+dir+"\n", "install", c.args...)
			calls := read(t, filepath.Join(dir, "calls"))
			run := ""
			for l := range strings.Lines(calls) {
				if strings.HasPrefix(l, "run ") {
					run = l
				}
			}
			if code != c.code || !strings.Contains(run, c.want) || (c.not != "" && strings.Contains(run, c.not)) {
				t.Fatalf("%d %s\n%s", code, out, calls)
			}
			if c.code != 0 && run != "" {
				t.Fatalf("ran with a bad port: %s", run)
			}
		})
	}
}
