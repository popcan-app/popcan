package widgets

import "github.com/popcan-app/popcan/internal/widgetdef"

func View(w Widget) widgetdef.WidgetDefinition {
	v, _ := viewOf(w, "", nil)
	return v
}
