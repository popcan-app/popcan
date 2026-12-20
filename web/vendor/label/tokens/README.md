# @popcan/tokens

The design tokens of the Popcan UI kit as plain CSS. No build step: consumers import the stylesheets directly.

| Export                          | File                    | What it will hold                                                                                                                                                                                                                                                       |
| ------------------------------- | ----------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `@popcan/tokens/index.css`      | `src/index.css`         | Imports the stylesheets below in order ; what an app or Storybook imports                                                                                                                                                                                               |
| `@popcan/tokens/fonts.css`      | `src/fonts.css`         | `@font-face` rules of the kit's fonts                                                                                                                                                                                                                                   |
| `@popcan/tokens/tokens.css`     | `src/tokens.css`        | Semantic custom properties for `:root` (light) and `.dark`                                                                                                                                                                                                              |
| `@popcan/tokens/theme.css`      | `src/theme.css`         | Tailwind v4 `@theme inline` mapping the custom properties to utilities, the dark variant, corner utilities, overlay animations (`animate-pop-in/out`, `fade-in/out`, `dialog-in/out`; exits shorter than enters, durations equal to `@popcan/ui/motion`) and `bg-scrim` |
| `@popcan/tokens/widgets.css`    | `src/widgets.css`       | The 24 card palettes of a widget with a face, light and dark, as `--wf-*`; written by `bun packages/tokens/src/widgets.write.ts`, never by hand                                                                                                                         |
| `@popcan/tokens/widgets`        | `src/widgets.ts`        | The same palettes as data, a palette made from an owner's colour and the glass over a photo, each held to 4.5:1                                                                                                                                                         |
| `@popcan/tokens/widget-art`     | `src/widget-art.ts`     | Drawn pictures of widgets as paths in art colours                                                                                                                                                                                                                       |
| `@popcan/tokens/hct`            | `src/hct.ts`            | HCT colour (hue, chroma, tone) after Material Color Utilities, tonal palettes, and the light and dark Material 3 roles from one brand colour (`m3SchemesFrom`) or a widget palette (`widgetPaletteM3`), every text role at 4.5:1 on its ground                          |
| `@popcan/tokens/widget-samples` | `src/widget-samples.ts` | Sample colours for stories and tests                                                                                                                                                                                                                                    |
| `@popcan/tokens/app-paint`      | `src/app-paint.ts`      | The named app colours as data and `cardPaint`: the solid ground of an app card and its darker panel, both moved only as far as 4.5:1 with the ink needs                                                                                                                 |
| `@popcan/tokens/base.css`       | `src/base.css`          | Base layer: body colours, borders, cursor rules, reduced motion (`--motion-k: 0` turns overlay moves into fades)                                                                                                                                                        |

Import `tailwindcss` before `index.css`. `src/exports.test.ts` checks that every export resolves to a file and that
`index.css` imports every other stylesheet; `src/theme.test.ts` checks the scales below.

## Scales

- **Type:** `text-2xs` 11px, `text-label` 11.5px (group labels, tags, table heads, status bar), `text-xs` 12px,
  `text-body` 12.5px (row sublines, card and pane titles), `text-sm` 13px (the body size, so portals match the app),
  `text-base` 14px, `text-title` 15px (page and detail headings), `text-md` 16px (dialog titles). Each step carries its line height.
- **Corners:** `rounded-2xs` 2px (bars, legend swatches), `rounded-xs` 4px, `rounded-sm` 5px, `rounded-sm-plus` 6px
  (small buttons and icon squares), `rounded-md` 7px, `rounded-md-plus` 8px (inputs, segmented controls, thumbnails),
  `rounded-lg` 9px, `rounded-lg-plus` 10px (menus, toasts, grouped boxes), `rounded-xl` 12px, `rounded-2xl` 14px,
  `rounded-3xl` 20px, `rounded-4xl` 40px, `rounded-widget` for a widget with a face.
- **Chart colours:** `chart-1` to `chart-5` (`bg-chart-1`…), a categorical set for parts of a whole (`StorageBar`).
  One set for light looks (`:root`, `[data-scheme="light"]`) and one for dark (`[data-scheme="dark"]`); each colour
  reaches 3:1 on `surface` and `surface-2` of every look of its scheme (`src/chart.test.ts`).
- **Glass:** `backdrop-blur-glass` 28px.
- **Focus:** a 2px ring in `ring`, offset 1px.
- **Live pulse:** `animate-live-pulse` (1.6s, ease-in-out, forever; opacity down to .35 halfway). Under reduced
  motion `--motion-k: 0` keeps it at full opacity.
