package workspace

import (
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/serverapps/compose"
)

// The files of an app on the server, server/<app>/.
const (
	Server       = "server"
	ComposeFile  = "compose.yaml"
	OverrideFile = "compose.override.yaml"
	AnswersFile  = "answers.json"
	ServerGuide  = "GUIDE.md"
	ServerNotes  = "NOTES.md"
	// ServerOwn is the folder with the owner's own files, which the compose file names as ./files/.
	ServerOwn       = "files"
	maxServerAnswer = 100
	// MaxServerOwn is the longest name below files/.
	MaxServerOwn = 200
)

// agentPlaces are where the programs of agents look for rules, skills and tools, in every folder they work in.
var agentPlaces = []string{
	Agents, ".claude", ".codex", ".copilot", ".cursor", ".gemini", ".opencode", ".antigravity", ".mcp.json", ".cursorrules", ".windsurfrules", "copilot-instructions.md", "skill.md",
}

var errAnswers = errors.New("workspace: answers.json must be an object of at most 100 texts")

// PlanFiles are the files the plan of a server app is made from.
func PlanFiles() []string { return []string{ComposeFile, OverrideFile, AnswersFile} }

// ServerFile is the app a path of server/ belongs to and whether its plan is made from the file.
func ServerFile(p string) (app string, plan, ok bool) {
	segs := strings.Split(p, "/")
	if len(segs) > 3 && segs[2] == ServerOwn && segs[0] == Server && compose.ValidName(segs[1]) {
		if CheckServerOwn(strings.Join(segs[3:], "/")) != nil {
			return "", false, false
		}
		return segs[1], true, true
	}
	if len(segs) != 3 || segs[0] != Server || !compose.ValidName(segs[1]) {
		return "", false, false
	}
	plan = slices.Contains(PlanFiles(), segs[2])
	return segs[1], plan, plan || segs[2] == ServerGuide || segs[2] == ServerNotes
}

// ServerOwnFile is the app and the name below files/ of one of the owner's own files.
func ServerOwnFile(p string) (app, name string, ok bool) {
	app, plan, _ := ServerFile(p)
	name, own := strings.CutPrefix(p, Server+"/"+app+"/"+ServerOwn+"/")
	return app, name, plan && own
}

// CheckServerOwn says whether one of the owner's own files can have this name below files/. A clone has to give the same
// files on every computer, so the characters are those every one of them has, and no name changes what git does.
func CheckServerOwn(name string) error {
	if name == "" || len(name) > MaxServerOwn {
		return refuse(name, fmt.Sprintf("is empty or longer than %d characters", MaxServerOwn))
	}
	if strings.ContainsFunc(name, func(r rune) bool { return r < 0x20 || r > 0x7e || strings.ContainsRune(`\:*?"<>|$`, r) }) {
		return refuse(name, "has a character that not every computer allows in a name")
	}
	if path.Clean(name) != name || name[0] == '/' || name == ".." || strings.HasPrefix(name, "../") {
		return refuse(name, "is not a plain path")
	}
	for s := range strings.SplitSeq(name, "/") {
		low := strings.ToLower(s)
		switch {
		case strings.HasSuffix(s, ".") || strings.TrimSpace(s) != s:
			return refuse(name, "has a name that ends with a dot or a space")
		case strings.HasPrefix(low, ".git"):
			return refuse(name, "has a name that git reads as an order")
		case low == NodeModules || low == Generated:
			return refuse(name, "is in a folder that is never saved")
		case slices.Contains(guides, low) || slices.Contains(agentPlaces, low):
			return refuse(name, "has a name that agents read as directions")
		}
	}
	return nil
}

// ParseAnswers reads answers.json: the values of the variables a compose file leaves open.
func ParseAnswers(text string) (map[string]string, error) {
	if text == "" {
		return nil, nil
	}
	var out map[string]string
	if !utf8.ValidString(text) || json.Unmarshal([]byte(text), &out) != nil || out == nil || len(out) > maxServerAnswer {
		return nil, errAnswers
	}
	return out, nil
}

// EncodeAnswers writes what ParseAnswers reads, and no file for no answers.
func EncodeAnswers(answers map[string]string) (string, error) {
	if len(answers) == 0 {
		return "", nil
	}
	b, err := json.MarshalIndent(answers, "", "  ")
	return string(b) + "\n", err
}
