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

func (p prop) says(desc string) prop {
	if desc != "" {
		p["description"] = desc
	}
	return p
}

func text(desc string) prop { return prop{"type": "string"}.says(desc) }

func str(desc string, maxLen int) prop {
	return prop{"type": "string", "maxLength": maxLen}.says(desc)
}

func enum(desc string, values ...string) prop {
	return prop{"type": "string", "enum": values}.says(desc)
}

func integer(desc string, lo, hi int) prop {
	return prop{"type": "integer", "minimum": lo, "maximum": hi}.says(desc)
}

func anyValue(desc string) prop { return prop{"description": desc} }

func object(desc string, props map[string]prop, required ...string) prop {
	p := prop{"type": "object", "properties": props, "additionalProperties": false}.says(desc)
	if len(required) > 0 {
		p["required"] = required
	}
	return p
}

func freeObject(desc string) prop {
	return prop{"type": "object", "description": desc}
}

func array(desc string, items prop, maxItems int) prop {
	return prop{"type": "array", "items": items, "maxItems": maxItems}.says(desc)
}

func profile() prop {
	return integer("Android profile: 0 (default) is personal, 10 and up are managed", 0, agenttools.MaxProfileUser)
}

func display() prop {
	return integer("Display, 0 is the main one; default: the one your work holds, else 0", 0, 64)
}
