package toolbox

import (
	"encoding/json"

	"github.com/popcan-app/popcan/internal/agenttools"
)

type prop map[string]any

func obj(props map[string]prop, required ...string) json.RawMessage {
	if props == nil {
		props = map[string]prop{}
	}
	s := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	if len(required) > 0 {
		s["required"] = required
	}
	b, _ := json.Marshal(s)
	return b
}

func str(desc string, maxLen int) prop {
	return prop{"type": "string", "description": desc, "maxLength": maxLen}
}

func enum(desc string, values ...string) prop {
	return prop{"type": "string", "description": desc, "enum": values}
}

func integer(desc string, lo, hi int) prop {
	return prop{"type": "integer", "description": desc, "minimum": lo, "maximum": hi}
}

func anyValue(desc string) prop { return prop{"description": desc} }

func object(desc string, props map[string]prop, required ...string) prop {
	p := prop{"type": "object", "description": desc, "properties": props, "additionalProperties": false}
	if len(required) > 0 {
		p["required"] = required
	}
	return p
}

func freeObject(desc string) prop {
	return prop{"type": "object", "description": desc}
}

func array(desc string, items prop, maxItems int) prop {
	return prop{"type": "array", "description": desc, "items": items, "maxItems": maxItems}
}

func profile() prop {
	return integer("Android profile user id (0 is personal, 10+ are managed profiles); default 0", 0, agenttools.MaxProfileUser)
}

func display() prop {
	return integer("Display id, 0 is the main display; without it the display your work holds, else 0", 0, 64)
}
