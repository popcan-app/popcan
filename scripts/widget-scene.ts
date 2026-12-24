import { join } from "node:path"

const entry = join(import.meta.dir, "../web/scene/entry.ts")
const scene = join(import.meta.dir, "../web/scene/scene.ts")
const target = "internal/widgetimage/scene.gen.js"

const classRe = /^const (ignored|wide|upper) =\s*(\/\^.*\$\/u)$/gm

/** The server's JavaScript engine has no Unicode classes, so the kit's three are written out as ranges. */
function ranges(name: string, source: string): string {
  const re = new RegExp(source.slice(1, -2), "u")
  const out: number[] = []
  let end = -2
  for (let c = 0; c <= 0x10ffff; c += 1) {
    if ((c >= 0xd800 && c <= 0xdfff) || !re.test(String.fromCodePoint(c))) continue
    if (c === end + 1) out[out.length - 1] = c
    else out.push(c, c)
    end = c
  }
  return `const ${name} = inRanges(${JSON.stringify(out)})`
}

const inRanges = `
const inRanges = (list: readonly number[]) => ({
  test(char: string) {
    const c = char.codePointAt(0) ?? 0
    let [low, high] = [0, list.length / 2]
    while (low < high) {
      const mid = (low + high) >> 1
      if (c > (list[mid * 2 + 1] ?? 0)) low = mid + 1
      else high = mid
    }
    return low * 2 < list.length && c >= (list[low * 2] ?? 0)
  },
})
`

const made = await Bun.build({
  entrypoints: [entry],
  files: {
    [entry]: `import { sceneOf } from ${JSON.stringify(scene)}\nglobalThis.sceneOf = (widget, platform, size, theme, now) => JSON.stringify(sceneOf({ widget: JSON.parse(widget), platform, size, theme, now }))\n`,
  },
  minify: true,
  target: "browser",
  format: "iife",
  plugins: [
    {
      name: "unicode-classes",
      setup(build) {
        build.onLoad({ filter: /\/widgets\/face\/text\.ts$/ }, async ({ path }) => {
          let found = 0
          const own = (await Bun.file(path).text()).replace(classRe, (_, name: string, source: string) => {
            found += 1
            return ranges(name, source)
          })
          if (found !== 3 || own.includes("\\p{")) throw new Error("the kit's face/text.ts changed its classes")
          return { contents: inRanges + own, loader: "ts" }
        })
      },
    },
  ],
})
if (!made.success) throw new AggregateError(made.logs, "the kit's widget layout did not build")
const code = (await made.outputs[0]!.text()).trim()
await Bun.write(target, `${code}\n`)
console.log(`${target}: ${Math.round(code.length / 1024)} KiB`)

const data = "internal/widgetimage/testdata"
const kitScene = "../web/scene/scene.ts"
const { sceneOf } = (await import(kitScene)) as { sceneOf: (request: object) => unknown }
const widgets = (await Bun.file(`${data}/widgets.json`).json()) as Record<string, object>
const now = 1_766_212_800_000
const vectors = Object.entries(widgets).flatMap(([name, widget]) =>
  ["android", "ios"].flatMap((platform) =>
    ["s", "m", "l"].flatMap((size) =>
      ["light", "dark"].map((theme) => {
        const drawn = JSON.stringify(sceneOf({ widget, platform, size, theme, now }))
        return [name, platform, size, theme, new Bun.CryptoHasher("sha256").update(drawn).digest("hex").slice(0, 16)]
      }),
    ),
  ),
)
await Bun.write(`${data}/scenes.json`, `[\n${vectors.map((v) => JSON.stringify(v)).join(",\n")}\n]\n`)
console.log(`${data}/scenes.json: ${vectors.length} scenes`)
