# widgetimage

Draws a widget as a PNG without a browser, for home-screen apps that only show an address (KWGT, Scriptable), DECISIONS 241.

- The layout is the kit's own code. `scripts/widget-scene.ts` bundles `web/scene/scene.ts`, a thin wrapper over label's `layoutFace`, into `scene.gen.js`; it answers a flat list of texts, boxes, paths and pictures with every colour and icon resolved. The file runs in `goja` on a widget that `internal/widgetdef` has checked, never on code from anywhere else. A loaded engine is used again after a layout that went well. `testdata/scenes.json` holds the hash of each scene as Bun computes it, for every sample widget, platform, size and theme, and a test compares the server's with them.
- `mask.go` and `path.go` fill and stroke shapes with exact area coverage; `text.go` shapes text with `go-text/typesetting` and wraps it as the scene says; `photo.go` reads and resamples photos, line by line, so that only the rows one line needs are kept; `draw.go` puts it together.
- `Renderer.PNG(ctx, Request)`: `Request` is the widget in view form, `Platform` (`android`, `ios`), `Size` (`s`, `m`, `l`), `Theme` (`light`, `dark`), `Scale` (1 to 4, `MaxScale`) and `Now`. `Request.Tag` names the picture: it changes when the picture may, and once a minute while the widget has a timer.
- `Pictures` reads what a widget refers to: `/media/<id>` and `/media/<id>/blur`. One that cannot be read leaves its place in the plain colour; the picture then comes with `ErrPartial` and is not kept, since the photo may be there the next time.
- Bounds: one picture is drawn at a time and 8 wait (`ErrBusy` for more), 2 s for the layout and 10 s in all, 64 MiB for a decoded photo and 160 MiB for all in a widget one after another (a photo of 4096 by 4096 fits with 8 bits a channel; with 16 bits only up to 8 megapixels, and a larger one is left out). The largest photo at scale 4 takes about 100 MB while it is drawn. 64 pictures and 8 MiB are kept by tag. A widget that cannot be drawn is `ErrInvalid`; a panic in a font or in the layout ends as an error.

## Deviations from the panel

- An Android picture has the kit's rounded corners cut out; an iPhone one is square, because iOS rounds it.
- Emoji have one colour. Chinese, Japanese and Korean letters come in one weight, and Chinese ones have one form for all regions.
- Letters of Arabic, Hebrew, Greek, Thai and the scripts of India, and some symbols, are in no font here: they are drawn as an empty box.
- A widget without a face, which the panel draws as a card, is drawn as a face with the same words and blocks.
- A check, a counter or a choice shows its value; nothing can be pressed.

## Fonts

`fonts/` holds unmodified files, 8.2 MB in the binary; NOTICE and LICENSES have their licences.

| File                        | From                                        | For                              |
| --------------------------- | ------------------------------------------- | -------------------------------- |
| `Geist.ttf`                 | google/fonts `ofl/geist`                    | Latin and Cyrillic, every weight |
| `NotoEmoji.ttf`             | google/fonts `ofl/notoemoji`                | emoji                            |
| `DroidSansFallbackFull.ttf` | AOSP `frameworks/base`, `android-6.0.1_r16` | Chinese and kana                 |
| `NanumGothic-Regular.ttf`   | google/fonts `ofl/nanumgothic`              | Hangul                           |

`FuzzPNG` and `FuzzTrace` are the fuzz targets.
