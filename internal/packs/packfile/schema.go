package packfile

import (
	"encoding/json"
	"reflect"
	"strings"
)

// Schema is the form of pack.yaml for editors, as a JSON Schema. It knows each field alone; what fields have to be beside
// each other and beside the files, Read says.
func Schema() []byte {
	s := schemaOf(reflect.TypeFor[Header](), "")
	s["$schema"] = "https://json-schema.org/draft/2020-12/schema"
	s["title"] = "pack.yaml"
	s["description"] = "One pack: a folder about one app that people share for Popcan."
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return nil
	}
	return append(b, '\n')
}

func schemaOf(t reflect.Type, form string) map[string]any {
	is := headerRules[form]
	s := map[string]any{}
	if is.about != "" {
		s["description"] = strings.ToUpper(is.about[:1]) + is.about[1:]
	}
	switch t.Kind() {
	case reflect.Pointer:
		return schemaOf(t.Elem(), form)
	case reflect.Struct:
		fields, needed := map[string]any{}, []string{}
		for f := range t.Fields() {
			name, _, _ := strings.Cut(f.Tag.Get("yaml"), ",")
			if name == "-" {
				continue
			}
			fields[name] = schemaOf(f.Type, at(form, name))
			if headerRules[at(form, name)].need {
				needed = append(needed, name)
			}
		}
		s["type"], s["properties"], s["additionalProperties"] = "object", fields, false
		if len(needed) > 0 {
			s["required"] = needed
		}
		if form == "authors[]" {
			s["minProperties"] = 1
		}
	case reflect.Slice:
		s["type"], s["items"], s["maxItems"] = "array", schemaOf(t.Elem(), form+"[]"), is.max
		if is.need {
			s["minItems"] = 1
		}
	case reflect.Map:
		s["type"], s["additionalProperties"], s["maxProperties"] = "object", schemaOf(t.Elem(), form+".*"), is.max
		s["propertyNames"] = map[string]any{"pattern": is.keys.String()}
		if is.need {
			s["minProperties"] = 1
		}
	case reflect.String:
		s["type"] = "string"
		if is.need {
			s["minLength"] = 1
		}
		if is.max > 0 {
			s["maxLength"] = is.max
		}
		if is.form != nil {
			s["pattern"] = is.form.String()
		}
		if is.link {
			s["pattern"] = "^https://"
		}
		if len(is.oneOf) > 0 {
			s["enum"] = is.oneOf
		}
	case reflect.Int, reflect.Int64:
		s["type"], s["minimum"] = "integer", 1
		if is.zero {
			s["minimum"] = 0
		}
		if is.most > 0 {
			s["maximum"] = is.most
		}
		if form == "format" {
			delete(s, "minimum")
			s["const"] = Format
		}
	case reflect.Bool:
		s["type"] = "boolean"
	}
	return s
}
