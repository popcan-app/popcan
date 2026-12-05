package apigen

import (
	"strings"
	"testing"
)

const spec = `{
 "paths": {
  "/api/v1/things/{id}": {
   "put": {"operationId": "things-put", "summary": "Put a thing",
    "parameters": [{"in":"path","name":"id","required":true,"schema":{"type":"string"}},{"in":"query","name":"force","schema":{"type":"boolean"}}],
    "requestBody": {"content": {"application/json": {"schema": {"$ref": "#/components/schemas/Thing"}}}},
    "responses": {"200": {"content": {"application/json": {"schema": {"$ref": "#/components/schemas/Thing"}}}}}},
   "delete": {"operationId": "things-delete", "parameters": [{"in":"path","name":"id","required":true,"schema":{"type":"string"}}], "responses": {"204": {}}}
  }
 },
 "components": {"schemas": {
  "Thing": {"type": "object", "required": ["name"], "properties": {
    "name": {"type": "string"}, "tags": {"type": ["array","null"], "items": {"type": "string"}},
    "kind": {"type": "string", "enum": ["a","b"]}, "meta": {"type":"object","additionalProperties":{"type":"integer"}},
    "$schema": {"type": "string"}, "x-y": {"type": "number"}}}
 }}
}`

func TestGenerate(t *testing.T) {
	out, err := Generate([]byte(spec))
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	for _, want := range []string{
		"export type Thing = {",
		"  name: string\n",
		"  tags?: string[] | null\n",
		`  kind?: "a" | "b"`,
		"  meta?: Record<string, number>",
		`  "x-y"?: number`,
		"export function thingsPut(params: { id: string; force?: boolean }, body: Thing, options?: RequestOptions): Promise<Thing>",
		"`/api/v1/things/${encodeURIComponent(String(params.id))}`",
		`{ "force": params.force }`,
		"export function thingsDelete(params: { id: string }, options?: RequestOptions): Promise<void>",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in\n%s", want, s)
		}
	}
	if strings.Contains(s, "$schema") {
		t.Error("$schema leaked")
	}
	if _, err := Generate([]byte("{")); err == nil {
		t.Error("bad json accepted")
	}
}

func FuzzGenerate(f *testing.F) {
	f.Add([]byte(spec))
	f.Fuzz(func(t *testing.T, b []byte) { _, _ = Generate(b) })
}
