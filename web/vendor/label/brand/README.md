# @popcan/brand

Popcan's mark, wordmark and logo lockup as React components. Exports point at TypeScript source; React is a peer
dependency. The Storybook page is `Brand/Logo` (`apps/storybook/src/brand/logo`).

| Export                                                   | What                                                                                                                               |
| -------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------- |
| `<PopcanMark>` (`PopcanMarkProps`)                       | The symbol: the can seen from above, as in the flat app icon of `Brand/Can`. `variant` `"plain"` (default) or `"tile"`             |
| `<PopcanWordmark>` (`PopcanWordmarkProps`)               | The word `popcan`, lowercase, set as text in the kit's heading font (`font-heading`)                                               |
| `<PopcanLogo>` (`PopcanLogoProps`)                       | Mark and wordmark locked up; `orientation` `"horizontal"` (default) or `"stacked"`, `variant` passed to the mark                   |
| `logoMetrics(size, orientation)`                         | The lockup's mark size, wordmark size and gap in pixels                                                                            |
| `brandSize(value, fallback)`, `BRAND_MAX_SIZE`           | The size rule the three components share                                                                                           |
| `POPCAN_MARK_PATHS`, `POPCAN_TILE_RADIUS`, `POPCAN_WORD` | The mark's paths in a 100×100 viewBox, the tile's corner radius in that box and the word, for an app that needs them outside React |
| `POPCAN_*_DEFAULT_SIZE`                                  | Default sizes: mark 24, wordmark 24, logo 32                                                                                       |

Every component takes `size` (CSS pixels), `className` (merged with `cn`), `label` (the accessible name, default
`"Popcan"`) and `decorative`; other props reach the root element (`svg` for the mark, `span` for the others).

## Guarantees

- **Accessible.** The root is `role="img"` with `aria-label={label}`. With `decorative` it is `aria-hidden` and carries
  neither role nor name, whatever role or name was passed in. In the logo the mark and wordmark inside are always
  decorative, so a screen reader hears one name.
- **Tokens only.** The plain mark and the wordmark draw in `currentColor`; the tile variant paints the tile with
  `fill-brand` and the symbol with `text-brand-foreground`, so it follows every look. No raw colour appears in the
  source or the markup (tested).
- **Sizes.** `size` must be a positive finite number; it is rounded and capped at 1024, anything else falls back to the
  default. The mark's `width` and `height` are attributes, so a CSS size (`size-5`, `[&>svg]:size-4`) overrides them.
  The wordmark's size is its font size and its line height is 1. The horizontal logo sets the wordmark at 0.8 of the
  mark with a gap of 0.28; the stacked logo at 0.42 with a gap of 0.16.
- **Pure.** No state, effects, clock or randomness; equal props render equal markup. The word is marked
  `translate="no"` so page translators leave it alone.

## Geometry

The mark is the flat app icon reduced to one colour: the rim of the can (radius 46 to 39 of 100, the icon's body and
lid rings), the opening (the icon's opening panel at 0.8 scale, lifted clear of the tab) and the tab (the icon's tab
outline at 0.06 scale around the rivet, with the slot, the rivet hole and the finger hole cut out). The tile is the
icon's tile, corner radius 22.5 of 100.

## Consuming

Import `@popcan/brand/styles.css` after the tokens; its `@source "./"` makes Tailwind scan this package's source so
`fill-brand`, `text-brand-foreground` and the wordmark's utilities are generated.
