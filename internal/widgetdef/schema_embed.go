package widgetdef

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"sync"
)

//go:embed schema.json
var schemaFile []byte

var compactSchema = sync.OnceValue(func() json.RawMessage {
	var b bytes.Buffer
	if json.Compact(&b, schemaFile) != nil {
		return schemaFile
	}
	return b.Bytes()
})

// Schema is the JSON Schema of a definition as agents and skills write it: the label kit's widget.schema.json with codes given as format and value, images as asset references and actions as skill functions.
func Schema() json.RawMessage { return compactSchema() }
