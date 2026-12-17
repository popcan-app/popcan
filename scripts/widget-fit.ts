import { join } from "node:path"

const kit = join(import.meta.dir, "../web/vendor/label/ui/src/components/widgets/face")
const entry = join(import.meta.dir, "../web/src/widget-fit.entry.ts")
const target = "internal/skills/widget-fit.gen.js"

const source = `
import { facePlatforms, widgetFaceLabels } from ${JSON.stringify(join(kit, "context.ts"))}
import { layoutFace } from ${JSON.stringify(join(kit, "engine.ts"))}
import { problems } from ${JSON.stringify(join(kit, "fit.ts"))}
import { faceInput } from ${JSON.stringify(join(kit, "input.ts"))}
globalThis.measured = (widget, asked) => {
  const size = asked === "w" ? "m" : asked
  const input = faceInput(widget)
  return Object.entries(facePlatforms).flatMap(([name, device]) => {
    const [w, h] = device[size]
    const c = { w, h, size, tap: device.tap, pill: device.pill, paged: device.paged, title: widget.title, labels: widgetFaceLabels, values: {}, pages: {}, open: new Set(), now: Date.now() }
    return problems(layoutFace(input, c), c, true).map((p) => name + ": " + p)
  })
}
`

const made = await Bun.build({
  entrypoints: [entry],
  files: { [entry]: source },
  minify: true,
  target: "browser",
  format: "iife",
})
if (!made.success) throw new AggregateError(made.logs, "the kit's widget layout did not build")
const code = (await made.outputs[0]!.text()).replace("globalThis.measured", "measured").trim()
await Bun.write(target, `(function () { var measured; ${code}\nreturn measured })()\n`)
console.log(`${target}: ${Math.round(code.length / 1024)} KiB`)
