package fixes

import (
	"slices"

	"github.com/popcan-app/popcan/internal/mirror"
)

// VoiceCommand is a command of the owner's for the app on the screen: an element to activate or a touch to make.
type VoiceCommand struct {
	Phrase  string   `json:"phrase"`
	ID      string   `json:"id,omitempty"`
	Role    string   `json:"role,omitempty"`
	Name    string   `json:"name,omitempty"`
	Gesture *Gesture `json:"gesture,omitempty"`
}

var guessable = []string{"button", "link", "checkbox", "switch", "radio", "tab", "slider"}

// Apply changes the windows of pkg the way the owner's fixes say, after the guessed labels, so the owner's word wins.
// It answers the voice commands that can be used on this screen.
func Apply(s *mirror.Screen, pkg string, fs []Fix, guesses map[string]string) []VoiceCommand {
	if pkg == "" {
		return nil
	}
	byKey := map[string]Fix{}
	hidden := map[string]bool{}
	var groups []Fix
	for _, f := range fs {
		switch f.Kind {
		case Rename, SetRole:
			byKey[f.Kind+"\n"+f.Target] = f
		case Hide:
			hidden[f.Target] = true
		case Group:
			groups = append(groups, f)
		}
	}
	for i := range s.Windows {
		w := &s.Windows[i]
		if w.Package != pkg {
			continue
		}
		w.Nodes = fixNodes(w.Nodes, byKey, hidden, groups, guesses)
	}
	var out []VoiceCommand
	for _, f := range fs {
		if f.Kind != Command {
			continue
		}
		if f.Gesture != nil {
			g := *f.Gesture
			out = append(out, VoiceCommand{Phrase: f.Phrase, Gesture: &g})
			continue
		}
		if n, ok := byKeyIn(*s, pkg, f.Target); ok {
			out = append(out, VoiceCommand{Phrase: f.Phrase, ID: n.ID, Role: n.Role, Name: n.Name})
		}
	}
	return out
}

func fixNodes(ns []mirror.Node, byKey map[string]Fix, hidden map[string]bool, groups []Fix, guesses map[string]string) []mirror.Node {
	out := make([]mirror.Node, 0, len(ns))
	for _, n := range ns {
		if n.Key != "" && hidden[n.Key] {
			continue
		}
		if n.Name == "" && n.Key != "" && slices.Contains(guessable, n.Role) {
			if g := guesses[n.Key]; g != "" {
				n.Name, n.Origin = g, mirror.OriginGuessed
			}
		}
		if f, ok := byKey[Rename+"\n"+n.Key]; ok && n.Key != "" {
			n.Name, n.Origin = f.Name, ""
		}
		if f, ok := byKey[SetRole+"\n"+n.Key]; ok && n.Key != "" {
			n.Role = f.Role
		}
		n.Children = fixNodes(n.Children, byKey, hidden, groups, guesses)
		if len(n.Children) == 0 {
			n.Children = nil
		}
		out = append(out, n)
	}
	for _, g := range groups {
		out = group(out, g)
	}
	return out
}

// group puts the elements of one group that are siblings here into one named group, where the first of them was.
func group(ns []mirror.Node, g Fix) []mirror.Node {
	first, members := -1, 0
	for i, n := range ns {
		if n.Key != "" && slices.Contains(g.Targets, n.Key) {
			if first < 0 {
				first = i
			}
			members++
		}
	}
	if members < 2 {
		return ns
	}
	box := mirror.Node{ID: "g:" + g.ID, Role: "group", Name: g.Name}
	out := make([]mirror.Node, 0, len(ns)-members+1)
	for i, n := range ns {
		switch {
		case i == first:
			box.Children = append(box.Children, n)
			out = append(out, mirror.Node{})
		case n.Key != "" && slices.Contains(g.Targets, n.Key):
			box.Children = append(box.Children, n)
		default:
			out = append(out, n)
		}
	}
	for i := range out {
		if out[i].ID == "" {
			out[i] = box
		}
	}
	return out
}

func byKeyIn(s mirror.Screen, pkg, key string) (mirror.Node, bool) {
	for _, w := range s.Windows {
		if w.Package != pkg {
			continue
		}
		if n, ok := findKey(w.Nodes, key); ok {
			return n, true
		}
	}
	return mirror.Node{}, false
}

func findKey(ns []mirror.Node, key string) (mirror.Node, bool) {
	for _, n := range ns {
		if n.Key == key {
			return n, true
		}
		if c, ok := findKey(n.Children, key); ok {
			return c, true
		}
	}
	return mirror.Node{}, false
}

// Candidate is an unnamed control a model may name.
type Candidate struct {
	ID  string
	Key string
}

// Unnamed lists the controls of pkg's windows that have no name, at most n.
func Unnamed(s mirror.Screen, pkg string, n int) []Candidate {
	var out []Candidate
	var walk func([]mirror.Node)
	walk = func(ns []mirror.Node) {
		for _, x := range ns {
			if len(out) >= n {
				return
			}
			if x.Name == "" && x.Key != "" && !x.Disabled && len(x.Bounds) == 4 && slices.Contains(guessable, x.Role) {
				out = append(out, Candidate{ID: x.ID, Key: x.Key})
			}
			walk(x.Children)
		}
	}
	for _, w := range s.Windows {
		if w.Package == pkg {
			walk(w.Nodes)
		}
	}
	return out
}
