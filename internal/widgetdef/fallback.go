package widgetdef

import (
	"strconv"
	"strings"

	"github.com/popcan-app/popcan/internal/textcap"
)

func (f *fallback) fill(text string) {
	if f.Fallback == "" {
		f.Fallback = textcap.Line(text, MaxLabelLength)
	}
}

func join(label, rest string) string {
	if label == "" || rest == "" {
		return label + rest
	}
	return label + ": " + rest
}

// plainText is an interactive block in one line, for a screen that cannot draw it.
func plainText(b Block) string {
	switch v := b.(type) {
	case *Scroll:
		titles := make([]string, 0, len(v.Items))
		for _, it := range v.Items {
			titles = append(titles, it.Title)
		}
		return join(v.Label, strings.Join(titles, ", "))
	case *Prompt:
		return v.Label
	case *Checklist:
		done := 0
		for _, it := range v.Items {
			if it.Done {
				done++
			}
		}
		return join(v.Label, strconv.Itoa(done)+" / "+strconv.Itoa(len(v.Items)))
	case *Counter:
		s := number(v.Value)
		if v.Goal != nil {
			s += " / " + number(*v.Goal)
		}
		return join(v.Label, strings.TrimSpace(s+" "+v.Unit))
	case *Choice:
		for _, o := range v.Options {
			if o.ID == v.Chosen {
				return join(v.Label, o.Label)
			}
		}
		return v.Label
	case *Reveal:
		return v.Label
	case *Timer:
		return v.Label
	case *Steps:
		if len(v.Items) == 0 {
			return v.Label
		}
		return join(v.Label, v.Items[min(v.At, len(v.Items)-1)].Label)
	case *Heatmap:
		return v.Label
	case *Split:
		return v.Label
	}
	return ""
}
