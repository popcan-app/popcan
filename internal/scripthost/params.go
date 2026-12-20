package scripthost

import (
	"encoding/json"
	"errors"

	"github.com/danielgtaylor/huma/v2"
)

const paramText = "text"

var errParam = errors.New(`scripthost: a param is "text" or a list of values`)

// ParamSpec is what one param of a page takes: any short value, or one of a list.
type ParamSpec struct {
	Any    bool
	Values []string
}

func (p ParamSpec) MarshalJSON() ([]byte, error) {
	if p.Any {
		return json.Marshal(paramText)
	}
	return json.Marshal(p.Values)
}

func (p *ParamSpec) UnmarshalJSON(raw []byte) error {
	var word string
	if json.Unmarshal(raw, &word) == nil {
		if word != paramText {
			return errParam
		}
		*p = ParamSpec{Any: true}
		return nil
	}
	var list []string
	if err := json.Unmarshal(raw, &list); err != nil {
		return errParam
	}
	*p = ParamSpec{Values: list}
	return nil
}

// PageParams are the params a page declares, by key.
type PageParams map[string]ParamSpec

func (ParamSpec) Schema(huma.Registry) *huma.Schema {
	return &huma.Schema{
		Description: `"text" for any short value, or the values it takes`,
		OneOf: []*huma.Schema{
			{Type: huma.TypeString, Enum: []any{paramText}},
			{Type: huma.TypeArray, Items: &huma.Schema{Type: huma.TypeString}},
		},
	}
}
