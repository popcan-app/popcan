package agenttools

import (
	"fmt"
	"strings"
)

// Match says whether a node is the one a selector describes, by the rules the phone itself follows, so that checks,
// actions and fixtures agree. A class may leave out its package: Button is android.widget.Button. Index is not looked at.
func (s Selector) Match(n UINode) bool {
	return matchText(n.Text, s.Text, s.Exact) && matchText(n.Desc, s.Desc, s.Exact) && matchText(n.Name, s.Name, s.Exact) &&
		(s.Role == "" || n.Role == s.Role) && MatchID(n.Resource, s.Resource) && MatchClass(n.Class, s.Class)
}

func matchText(have, want string, exact bool) bool {
	if want == "" {
		return true
	}
	if exact {
		return have == want
	}
	return strings.Contains(strings.ToLower(have), strings.ToLower(want))
}

// MatchID takes a resource id in full or only what follows ":id/".
func MatchID(have, want string) bool {
	return want == "" || have == want || strings.HasSuffix(have, ":id/"+want)
}

func MatchClass(have, want string) bool {
	return want == "" || have == want || !strings.Contains(want, ".") && strings.HasSuffix(have, "."+want)
}

// String says in words what a selector looks for.
func (s Selector) String() string {
	var out []string
	for _, p := range [][2]string{{"text", s.Text}, {"desc", s.Desc}, {"name", s.Name}, {"resource", s.Resource}, {"class", s.Class}, {"role", s.Role}} {
		if p[1] != "" {
			out = append(out, fmt.Sprintf("%s %q", p[0], p[1]))
		}
	}
	text := strings.Join(out, ", ")
	if text == "" {
		text = "anything"
	}
	if s.Exact {
		text += " (exact)"
	}
	if s.Index > 0 {
		text += fmt.Sprintf(" at index %d", s.Index)
	}
	return text
}
