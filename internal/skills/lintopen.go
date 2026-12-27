package skills

import (
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/fetch"
	"github.com/popcan-app/popcan/internal/scripthost"
)

var (
	openCall    = regexp.MustCompile(`\bdevices\.open\(`)
	openAddress = regexp.MustCompile("^\\s*['\"`](https?://[^'\"`$?#]+)")
	openPackage = regexp.MustCompile("[{,\\s]['\"]?package['\"]?\\s*[:,}]")
	commented   = regexp.MustCompile(`^\s*\*|//|/\*`)
)

// lintOpens names each page written in the code that a run would refuse to open.
func lintOpens(files scripthost.Files, meta Meta, fns []scripthost.FnSpec) []scripthost.Problem {
	needs, hosts := slices.Clone(meta.Needs), slices.Clone(meta.Hosts)
	for _, f := range fns {
		needs, hosts = append(needs, f.Needs...), append(hosts, workHosts(f, meta.Hosts)...)
	}
	if slices.Contains(runApps(meta, needs), agenttools.Browser) {
		return nil
	}
	var out []scripthost.Problem
	for file, src := range files {
		if !isCode(file) {
			continue
		}
		for _, at := range openCall.FindAllStringIndex(src, -1) {
			line := src[strings.LastIndexByte(src[:at[0]], '\n')+1 : at[0]]
			args := callArgs(src[at[1]:])
			m := openAddress.FindStringSubmatch(args)
			if m == nil || openPackage.MatchString(args) || commented.MatchString(line) {
				continue
			}
			u, err := url.Parse(m[1])
			if err != nil || u.Hostname() == "" || u.Scheme == "https" && fetch.HostAllowed(fetch.Policy{Allow: hosts}, u.Hostname()) {
				continue
			}
			out = append(out, scripthost.Problem{
				File: file, Line: strings.Count(src[:at[0]], "\n") + 1, Column: len(line) + 1, Severity: scripthost.SeverityError,
				Message: fmt.Sprintf("devices.open: only https pages of meta.hosts open; add %s there if this skill is for that site", u.Hostname()),
			})
		}
	}
	return out
}
