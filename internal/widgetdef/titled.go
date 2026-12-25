package widgetdef

import "slices"

// KnownIcon is icon when the kit has it, else nothing.
func KnownIcon(icon string) string {
	if slices.Contains(Icons, icon) {
		return icon
	}
	return ""
}

// Titled gives charts, progress bars and calls to action without a label or text the widget's title.
func Titled(bs Blocks, title string) {
	walk(bs, func(b Block) {
		switch v := b.(type) {
		case *Chart:
			if v.Label == "" {
				v.Label = title
			}
		case *Progress:
			if v.Label == "" {
				v.Label = title
			}
		case *CTA:
			if v.Text == "" {
				v.Text = title
			}
		}
	})
}
