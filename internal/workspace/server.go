package workspace

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/serverapps/compose"
)

// The files of an app on the server, server/<app>/.
const (
	Server          = "server"
	ComposeFile     = "compose.yaml"
	OverrideFile    = "compose.override.yaml"
	AnswersFile     = "answers.json"
	ServerGuide     = "GUIDE.md"
	ServerNotes     = "NOTES.md"
	maxServerAnswer = 100
)

var errAnswers = errors.New("workspace: answers.json must be an object of at most 100 texts")

// PlanFiles are the files the plan of a server app is made from.
func PlanFiles() []string { return []string{ComposeFile, OverrideFile, AnswersFile} }

// ServerFile is the app a path of server/ belongs to and whether its plan is made from the file.
func ServerFile(p string) (app string, plan, ok bool) {
	segs := strings.Split(p, "/")
	if len(segs) != 3 || segs[0] != Server || !compose.ValidName(segs[1]) {
		return "", false, false
	}
	plan = slices.Contains(PlanFiles(), segs[2])
	return segs[1], plan, plan || segs[2] == ServerGuide || segs[2] == ServerNotes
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
