package deploy

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestTheInstallerOpensThePortForPagesWhereThePanelIs(t *testing.T) {
	t.Parallel()
	labelled := func(v string) string {
		return strings.Replace(serverJSON(homePort, dockerMounts), `"Config":{`, `"Config":{"Labels":{"app.popcan.pages-port":"`+v+`"},`, 1)
	}
	if labelled("x") == labelled("y") {
		t.Fatal("the fake server has no settings")
	}
	const listening = "  sl  local_address rem_address   st\n   1: 00000000:1F91 00000000:0000 0A\n"
	for name, c := range map[string]struct {
		server string
		listen string
		tcp    string
		args   []string
		code   int
		want   string
		not    string
	}{
		"a new server":                {want: "--label app.popcan.pages-port=8081 -p 8081:8081"},
		"a server from before":        {server: serverJSON(homePort, dockerMounts), want: "-p 127.0.0.1:8081:8081"},
		"one address":                 {listen: "192.0.2.7:80", want: "-p 192.0.2.7:8081:8081"},
		"IPv6":                        {listen: "[2001:db8::7]:8080", want: "-p [2001:db8::7]:8081:8081"},
		"another port":                {args: []string{"--pages-port", "9001"}, want: "-p 9001:8081"},
		"another port before":         {server: labelled("9001"), want: "app.popcan.pages-port=9001 -p 127.0.0.1:9001:8081"},
		"closed":                      {args: []string{"--pages-port", "off"}, want: "app.popcan.pages-port=off", not: ":8081"},
		"closed before":               {server: labelled("off"), want: "app.popcan.pages-port=off", not: ":8081"},
		"the panel is there":          {listen: ":8081", want: "-p 8081:8080", not: ":8081"},
		"git is there":                {args: []string{"--pages-port", "2222", "--git-port", "2222"}, want: "-p 2222:2222 --label app.popcan.git-port=2222", not: ":8081"},
		"git on the port inside":      {args: []string{"--git-port", "8081"}, code: 1},
		"the port is somebody else's": {tcp: listening, want: "app.popcan.pages-port=8081", not: ":8081"},
		"only a connection from it":   {tcp: strings.Replace(listening, " 0A", " 01", 1), want: "-p 8081:8081"},
		"no port":                     {args: []string{"--pages-port"}, code: 1},
		"no number":                   {args: []string{"--pages-port", "x"}, code: 1},
		"a privileged port":           {args: []string{"--pages-port", "443"}, code: 1},
	} {
		t.Run(name, func(t *testing.T) {
			dir, env := fakeDocker(t, c.server)
			write(t, filepath.Join(dir, "tcp"), c.tcp)
			write(t, filepath.Join(dir, "calls"), "")
			if c.listen != "" {
				env = append(env, "POPCAN_LISTEN="+c.listen)
			}
			code, out := runWith(t, env, hostStubs+"nohup() { :; }\npull_pinned() { :; }\nPROC_NET="+dir+"\n", "install", c.args...)
			calls := read(t, filepath.Join(dir, "calls"))
			run := ""
			for l := range strings.Lines(calls) {
				if strings.HasPrefix(l, "run ") {
					run = l
				}
			}
			if code != c.code || !strings.Contains(run, c.want) || c.not != "" && strings.Contains(run, c.not) {
				t.Fatalf("%d %s\n%s", code, out, calls)
			}
			if c.code != 0 && run != "" {
				t.Fatalf("ran with a bad port: %s", run)
			}
		})
	}
}
