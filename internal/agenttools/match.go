package agenttools

import "strings"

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
