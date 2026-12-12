# Widgets

Home widgets, Usage tiles, wallet faces, action forms and the device picker. The components are listed in the
package [README](../../../README.md); this file describes the data format the Popcan server sends for a widget or a
wallet pass and how the kit reads it.

## Format

A widget definition and a wallet pass are plain JSON, version 1. The TypeScript types live in `schema.ts`
(`WidgetDefinition`, `WidgetBlock`, `WalletPass`); the same format as JSON Schema draft 2020-12 is
`widget.schema.json` (`$defs.widget` is the root, `$defs.walletPass` the pass) for the server to validate or
generate from.

- The root carries `"version": 1`, an `id` and a `title`. Card options: `icon`, `accent`, `tone`, `size`,
  `hideHeader`, `flush`, `mono`, `maker`, `updatedAt` (epoch milliseconds).
- `blocks` is a list discriminated by `type`: `text`, `stat` (optional `ring`), `progress`, `tier`, `list` (items may carry
  an `image`, shown in place of the status dot), `chart`
  (`kind` line, spark or bar with `values`; `kind` stacked-bar with `series` of `id`, `label`, `tone` from
  `widgetChartTones` and non-negative `values`, plus `labels`, `startLabel` and `endLabel`), `code` (`kind` qr with
  `modules` as rows of `"0"`/`"1"`, or barcode with `bars`), `image`, `button`, `row` (nested `blocks`), `divider`,
  `updated`, `caption`, `ring`, `cta`, `shortcuts`, `gallery` and `wallet` (a pass without `version`).
- Colours are never sent: accents, tones, statuses, wallet tones and app colours are the kit's enum names; icons are
  names from `widgetIcons`.
- Buttons, calls to action, shortcuts and gallery items carry an `action` id, never code. A button or call to action
  may carry `fields` (the `ActionForm` field shape) for the app to ask for before it runs the action.
- Images are URL strings: `https:` (no credentials), `data:image/png|jpeg|webp|gif` or a same-origin path under
  `widgetImagePathPrefix` (`/media/`; `parseWidget(input, { imagePathPrefix })` changes it). A path outside the
  prefix, with a `.` or `..` segment, or with an encoded dot, slash or backslash is dropped, so a widget cannot make
  the panel request its own routes with the owner's cookies. Anything else is dropped too. Image blocks render with
  `referrerPolicy="no-referrer"`.
- Times are epoch milliseconds, integers like `updatedAt`, `updated.at`, stamp counts, list `maxItems` and barcode
  bar widths; nothing in the format is a `Date`, a function or markup.
- Ids are printable ASCII without spaces (U+0021 to U+007E). Required labels and texts contain a non-space character.
  QR `modules` has at least one row and every row has the same length.
- Optional properties are omitted, never `null` (a Go struct uses `omitempty` on every optional field). The parser
  reads `null` as absent, but `widget.schema.json` rejects it.
- Lengths count Unicode code points, as JSON Schema `maxLength` does (Go: `utf8.RuneCountInString`, not `len`).
- Two caps are not expressible in JSON Schema and are written in its `description`s: at most `maxBlocks` blocks in
  total across nested rows, and rows nested at most `maxRowDepth` deep. The server checks them with the exported
  constants below; past them the parser drops blocks with an error.

## Versioning

`version` is an integer. The parser accepts only `1` and fails the whole document otherwise. Adding an optional field
or a block type is a compatible change within version 1: an older kit drops the unknown block and reports it. A
removed or renamed field, or a changed meaning, is a new version. `widget.schema.json` changes in the same change as
`schema.ts`; `schema.test.ts` fails when their enums, block types or caps disagree, and checks every sample in
`@popcan/storybook-kit` against both.

## Parsing

`parseWidget(input: unknown, options?)` and `parseWalletPass(input: unknown, options?)` return
`{ ok: true, value, errors } | { ok: false, errors }`. Each error is `{ path, code }`, with a dotted path into the
input (`blocks.2.items.0.title`) and a code from `WidgetErrorCode`.

Guarantees:

- Pure and total: never throws on any input, including throwing getters and proxies; no I/O, clock or randomness.
- Only a root that is not an object, has a version other than 1, or lacks a valid `id` and `title` (pass: `id` and
  `name`) fails. Everything else degrades: an unknown, malformed or throwing block is dropped with an error and the
  rest of the widget renders; a bad optional field is dropped; a bad list item is dropped; duplicate item ids and
  field names keep the first.
- A stacked-bar series value that is negative, non-finite or not a number becomes 0 with a `range` error, so the
  series stay aligned bar for bar; a stacked-bar chart without a valid series is dropped.
- Only known keys are read (own properties only) and the output is built from fresh object literals, so
  `__proto__`, `constructor` and other unknown keys never reach it.
- Strings lose control, bidi embedding and override, isolate, mark and lone surrogate characters, then are cut at
  their cap in code points. Ids are printable ASCII (`isWidgetId`). Numbers must be finite and within range, and
  whole where the format says integer.
- Error entries carry paths and codes, never content. No pattern is built from data.

Caps, exported from `parse.ts`:

| Constant                                | Value  | What                                         |
| --------------------------------------- | ------ | -------------------------------------------- |
| `maxIdLength`                           | 128    | ids and action ids                           |
| `maxLabelLength`                        | 160    | titles, labels, values, captions             |
| `maxTextLength`                         | 2000   | text blocks, notes, field descriptions       |
| `maxUrlLength`                          | 65,536 | image URLs, data URLs included               |
| `maxBlocks`                             | 64     | blocks in a widget, rows included            |
| `maxRowDepth`                           | 3      | rows nested inside rows                      |
| `maxListItems`                          | 50     | list items                                   |
| `maxChartPoints` / `maxChartLabelCount` | 512/24 | chart values and bar labels                  |
| `maxChartBars` / `maxChartSeries`       | 96/8   | stacked bars (values and labels) and series  |
| `maxQrSize`                             | 177    | QR rows and row length                       |
| `maxBarcodeBars`                        | 1024   | barcode bar widths (each 0 to 8)             |
| `maxShortcuts` / `maxGalleryItems`      | 8/24   | shortcuts and gallery items                  |
| `maxFields` / `maxFieldOptions`         | 24/6   | action form fields and select options        |
| `maxPassStamps`                         | 20     | stamps on a pass                             |
| `maxNumber`                             | 1e15   | absolute value of any number                 |
| `maxErrors`                             | 64     | error entries returned; the rest are omitted |

`widgetBlockAt(widget, path)` returns the block at a path of the parsed widget (`blocks.1.blocks.0`).

## Rendering

`<WidgetView widget={parsed} onAction={(actionId, blockPath) => ...} now={...} />` renders a parsed definition
through `WidgetCard` and its blocks. `blockPath` is the path of the block in the parsed widget (`blocks.3`, or the
shortcuts or gallery block that holds the item), so `widgetBlockAt` finds its `fields`. Card props (`tone`, `size`,
`menu`, `loading`, `error`, ...) passed to `WidgetView` override the definition; `formatUpdated` turns `updatedAt`
into the maker label; `now` feeds `updated` blocks; `revealNumbers` reveals numbers on embedded passes; `blockLabels` (`list`, `chart`, `gallery`, `updated`, `wallet`) passes
translated labels to the nested blocks, since the view renders them itself.

`<WalletPassView pass={parsed} />` renders a pass through `WalletFace` with its code, note, stamps and meter. The
number is masked unless `revealNumber` (prop, then the pass) is set.
