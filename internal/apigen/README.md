# apigen

Turns the server's OpenAPI 3.1 document into `web/src/api/api.gen.ts`: one TypeScript type per component schema and one function per operation (named from its `operationId`), all calling `request` from `web/src/api/request.ts`. Output is deterministic (sorted schemas and operations). It understands what huma emits: `$ref`, objects with `required`, arrays, enums, `additionalProperties`, type arrays with `null`, `oneOf`/`anyOf`; anything else becomes `unknown`. Run through `make gen`.
