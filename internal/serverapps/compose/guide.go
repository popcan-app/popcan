package compose

import (
	"encoding/json"
	"fmt"
	"strings"
)

// FieldTexts is where the words of the fields are in the translations.
const FieldTexts = "serverapps.field."

var shapes = map[Form]string{ASize: "size such as 512M", ASpan: "time such as 30s", AFlag: "true or false", AnyShape: "any"}

// FieldsGuide is the list as agents read it: what Popcan alone reads in full, since they know it from nowhere else, and the names of
// everything else.
func FieldsGuide() string {
	var own strings.Builder
	names := map[Use][]string{}
	for _, f := range Fields() {
		path, ours := strings.CutPrefix(f.Path, popcanBlock+".")
		ours = ours || strings.HasPrefix(f.Path, packBlock+".")
		if !ours || f.Use != Used {
			names[f.Use] = append(names[f.Use], strings.ReplaceAll(f.Path, "services.*.", ""))
			continue
		}
		form := shapes[f.Form]
		switch {
		case f.Form == OneOf:
			form = strings.Join(f.Values, " or ")
		case form == "":
			form = string(f.Form)
		}
		if f.Form == AnyShape {
			fmt.Fprintf(&own, "- %s: %s\n", path, f.Says)
			continue
		}
		fmt.Fprintf(&own, "- %s (%s): %s Example: %s\n", path, form, f.Says, f.Example)
	}
	list := func(u Use) string { return strings.Join(names[u], ", ") }
	return "## Every line of x-popcan and x-popcan-pack\n\nA star is a name you choose, [] an item of a list. Any other name is refused.\n\n" + own.String() +
		"\n## Every other line\n\nNames without services, volumes, networks or configs before them are those of a service.\n\n- Used: " + list(Used) +
		".\n- Left out, the app works without: " + list(Dropped) + ".\n- Refused: " + list(Refused) + ".\n"
}

// PanelFields is the list as a file of the panel. Its sentences are in the translations.
func PanelFields() ([]byte, error) {
	var b strings.Builder
	b.WriteString(`// Written by make gen from internal/serverapps/compose/fields.go. Do not edit.
import type { MessageKey } from "../../i18n"

export interface ComposeField {
  /** A star is a name the owner chooses, [] an item of a list. */
  path: string
  form: "any" | "flag" | "list" | "map" | "number" | "one-of" | "size" | "span" | "text"
  values?: readonly string[]
  use: "used" | "dropped" | "refused"
  /** Why it is not used, one of the codes of a line. */
  code?: string
  text?: MessageKey
  /** The YAML behind the name, on one line. */
  example: string
}

export const COMPOSE_FIELDS: readonly ComposeField[] = [
`)
	for _, f := range Fields() {
		x := struct {
			Path    string   `json:"path"`
			Form    Form     `json:"form"`
			Values  []string `json:"values,omitempty"`
			Use     Use      `json:"use"`
			Code    string   `json:"code,omitempty"`
			Text    string   `json:"text,omitempty"`
			Example string   `json:"example"`
		}{Path: f.Path, Form: f.Form, Values: f.Values, Use: f.Use, Code: string(f.Code), Example: f.Example}
		if f.Use == Used {
			x.Text = FieldTexts + f.Key()
		}
		line, err := json.Marshal(x)
		if err != nil {
			return nil, err
		}
		b.WriteString("  ")
		b.Write(line)
		b.WriteString(",\n")
	}
	b.WriteString("]\n")
	return []byte(b.String()), nil
}
