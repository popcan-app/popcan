# @popcan/can

The Popcan can in three.js: the renderer behind the `Brand/Can` studio and the live can of achievements. It is the
only package with three.js (`three` 0.147.0, see `docs/DECISIONS.md`); `@popcan/ui` never imports it. Exports point
at TypeScript source; React is a peer dependency.

## The contract

`<Can>` (props `CanProps`) and `createCanRenderer(canvas, props, options)` (props `CanRendererProps`) take the same
props and draw one can; no three.js type appears in either, and the package exports no function that takes or returns
one. They fetch nothing,
own no data and read no clock during render.

| Prop               | What                                                                                                                                                                                                                                                                                                                                                       |
| ------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `canTexture`       | The printed side, resolved by the app: an `HTMLImageElement`, `ImageBitmap`, `HTMLCanvasElement`, `OffscreenCanvas` or a URL string. A URL is loaded with an `<img>` (`crossOrigin="anonymous"`), only for `https:`, `http:`, `blob:`, `data:image/` and relative URLs, at most 8 MiB long. Without one, or while it loads, the print is the `base` colour |
| `textureRevision`  | Optional number. When it changes while `canTexture` is the same canvas, the texture is uploaded again, so an editor can redraw one canvas in place; ignored for URLs                                                                                                                                                                                       |
| `letteringTexture` | Accepted and kept, not drawn yet                                                                                                                                                                                                                                                                                                                           |
| `colors`           | `base` (print fallback), `ink` (kept for the lettering), `tab` (`"metal"`, the default, or a colour), `accent` (tints the metal of lid, rim, bottom and a metal tab). `#rgb` or `#rrggbb`; anything else falls back to the default                                                                                                                         |
| `tabIcon`          | An SVG path `d` in a 24×24 viewBox, cut through the tab. Validated with `validateTabIcon`; an invalid or missing path gives a plain tab                                                                                                                                                                                                                    |
| `offsetU`          | Horizontal shift of the print in turns (the texture is sampled at `u + offsetU`, `RepeatWrapping`); wraps, non-finite is 0                                                                                                                                                                                                                                 |
| `variant`          | `"three"` (default, the whole can from above the front), `"side"` (the whole can from the front) or `"lid"`                                                                                                                                                                                                                                                |
| `spin`             | Turns slowly (0.115 rad/s); never with reduced motion. `<Can>` reads `prefers-reduced-motion` itself, the renderer takes `reducedMotion`                                                                                                                                                                                                                   |
| `interactive`      | Orbit by pointer (no pan); off by default                                                                                                                                                                                                                                                                                                                  |

`<Can>` adds `label` (required, the accessible name of the `role="img"` host), `size` (CSS pixels, default 160,
capped at 2048) and `onError(kind)` with `kind` `"webgl"` (no WebGL: the host stays, empty, with
`data-state="unavailable"`) or `"texture"` (a URL that is refused or fails to load: the print stays the base colour).
Other props reach the host `div`; the canvas inside it is created by the component and removed on unmount.

Guarantees:

- A new texture is uploaded when `canTexture` changes identity, or when `textureRevision` changes for the same
  canvas, image or bitmap (`textureChange` decides). A URL string is loaded once per value.
  A texture that finishes loading after a newer one was set, or after `dispose`, is dropped.
- `ImageBitmap` sources are flipped in the texture transform, because WebGL ignores `flipY` for them: create them
  with the default `imageOrientation`, not `"flipY"`.
- Without `spin` and `interactive`, a frame is drawn only after a change or a resize; nothing loops.
- `dispose` (and unmounting `<Can>`) cancels the frame, disconnects the observer and releases the renderer, every
  geometry, material and texture. Each `<Can>` holds one WebGL context, which browsers cap at about sixteen: a long
  list shows static previews and mounts `<Can>` only where it matters.
- `update` after `dispose` does nothing; a texture URL still loading is dropped (its `src` cleared) when the texture
  changes or on `dispose`. Errors carry a kind, never content.

## validateTabIcon

`validateTabIcon(d)` returns `{ ok: true, d }` or `{ ok: false, reason }`. It is a single forward scan with no
regular expression, so its time is linear in the input and bounded by the size cap. A path is accepted when:

- it is a string of at most 2048 characters (2 KiB, since only ASCII is allowed) made of the commands
  `M L H V C S Q T A Z` (either case), numbers (sign, digits, one dot, an exponent; at most 24 characters each,
  finite, at most 1000 in magnitude; a non-zero arc radius is at least 0.001), arc flags, whitespace and commas;
- it starts with `M`, is one shape (no second `M` and nothing after `Z`) and ends with `Z`;
- it has at most 256 commands and flattens to at most 512 points, with a perimeter of at most 400 viewBox units;
- every flattened point, and the exact extremes of every quadratic and cubic segment, lies within 1 to 23 on both
  axes, and the shape encloses at least one square unit. Arcs are flattened every 15 degrees, so one may bulge less
  than one unit past 23 between points; that stays inside the 24×24 viewBox.

Reasons: `not-text`, `empty`, `too-long`, `bad-character` (bidi and control characters, any non-ASCII),
`bad-command`, `bad-number`, `missing-arguments`, `not-closed`, `several-shapes`, `too-complex`, `out-of-bounds`,
`degenerate`. `tracePath` is the same scanner returning the points read before the first problem; the studio's
`ICONS` all validate.

## Measured constants

| Export               | Value                                                                                                                            |
| -------------------- | -------------------------------------------------------------------------------------------------------------------------------- |
| `PRINT_SIZE`         | 4096 × 3072 px: the print wraps once around the can (u 0 to 1) and spans the print profile                                       |
| `PRINT_LENGTH`       | 4.786 can units, the length of `PROFILE.print` (a test checks it against the lathe); the label is 1.313 : 1                      |
| `LETTERING_BOX`      | 1760 × 475 px centred at (2048, 1600): the main text box of the studio's print, checked against the painter                      |
| `TAB`                | `top` −0.3, `bottom` 0.61, `height` 0.91, `topRadius` 0.25, `bottomRadius` 0.27, `iconY` 0.36, `iconSize` 0.24                   |
| `TAB_ICON_VIEWBOX`   | 24; the icon is scaled to `TAB.iconSize` units and centred at `TAB.iconY`                                                        |
| `TAB_ICON_MIN`/`MAX` | 1 and 23                                                                                                                         |
| `TAB_ICON_LIMITS`    | `bytes` 2048, `numberLength` 24, `commands` 256, `points` 512, `perimeter` 400, `minArea` 1, `magnitude` 1000, `minRadius` 0.001 |
| `CAN_VIEWS`          | The camera of each `variant`                                                                                                     |

## The studio engine

The rest of the exports drive the `Brand/Can` studio in `apps/storybook/src/brand/can`:

| Module                       | What                                                                                    |
| ---------------------------- | --------------------------------------------------------------------------------------- |
| `catalog.ts`                 | Icons, colours, lids, flavours, the studio state and how a choice changes it            |
| `patterns/`                  | Twelve label patterns, one per flavour, painted on a 2D canvas                          |
| `textures.ts`                | The printed side, the bottom with its seeded stamp, the lid and its bump map, the grain |
| `geometry.ts`                | The lathe profile, the tab with a validated icon cut out of it, the rivet, dents        |
| `tab-icon.ts`                | The path scanner and `validateTabIcon`                                                  |
| `wear.ts`                    | Seeded wear: scratches, edge chips, rubs, lid scratches and soft dents from the serial  |
| `flat-icon.ts`               | The flat app icon                                                                       |
| `stage.ts`                   | Renderer, lights, materials and meshes shared by the studio scene and the renderer      |
| `scene.ts`                   | The studio scene: repaint queue, camera views and flights, the render loop              |
| `renderer.ts`                | `createCanRenderer`, the contract above                                                 |
| `can.tsx`                    | `<Can>`                                                                                 |
| `fake-canvas.test-helper.ts` | A recording 2D context for tests (not exported, dropped by the vendor copy)             |

- Painters, patterns and geometry are deterministic: the same state draws the same thing. Randomness is seeded from
  the flavour id, the word `grain` or the bottom text; nothing reads the clock or `Math.random`.
- Patterns tile horizontally (x runs once around the can) and paint the whole canvas; a pattern that throws falls
  back to its palette's base colour.
- `scene.set` repaints only the textures a change touches, on the next animation frame. `dispose` releases the
  renderer, every geometry, material and texture, the observers and listeners.
- Wear comes from the can's serial (1 to 99999). The serial gives a float below 0.38 and a tier: Factory New
  (below 0.07, a few hairlines, no dents), Minimal Wear (below 0.15, at most one dent) or Field-Tested (up to three
  dents no deeper than 0.03 can units). Dents move the vertices of the printed side inward with analytic normals.
- Texts are capped: 24 characters on the side and bottom, 32 on the lid.
- The painters ask for the Unbounded and Inter families (`CAN_FONTS`) and fall back to `system-ui`; loading the fonts
  is the app's job (the studio loads them from Fontsource, SIL Open Font License 1.1). `<Can>` paints no text.

Artwork colours (palettes, metals, paint) are data, not chrome, so they are literal colours here; `formula.toml`
allows `UI-TOKENS` for `packages/can/src` with that reason.

## Tests

`bun test` runs the painters against `fake-canvas.test-helper.ts`, the geometry, the scanner with its attack tests (oversized,
garbage, NaN and exponent tricks, unclosed, out of bounds, repeated commands, bidi and control characters, random
input), the renderer's pure helpers, its failure without WebGL and `<Can>`'s markup. Nothing here needs WebGL.
