import tailwindcss from "@tailwindcss/vite"
import react from "@vitejs/plugin-react"
import { build, type Plugin } from "vite"
import { join } from "node:path"
import { fileURLToPath } from "node:url"
import en from "./vendor/translations/locales/en"
import { cardPage, keptKit, packageOf, usedMessages } from "./cards.page"

const web = fileURLToPath(new URL("./", import.meta.url))
const out = join(web, "../internal/cards/static")
const licences = join(web, "../internal/webui/static/.vite/licenses.md")

const CARDS = [{ name: "widget-preview", title: "Widget preview" }]
const MAX_BYTES = 1 << 20

function slim(): Plugin {
  const wanted = new Set<string>()
  return {
    name: "popcan-card-slim",
    enforce: "pre",
    async buildStart() {
      for await (const file of new Bun.Glob("src/{cards,lib}/**/*.{ts,tsx}").scan(web)) {
        if (file.endsWith("chat-cards.tsx") || (file.startsWith("src/lib/") && !file.endsWith("widget-labels.ts")))
          continue
        for (const m of (await Bun.file(join(web, file)).text()).matchAll(/\bkitProps\.(\w+)/g)) wanted.add(m[1] ?? "")
      }
    },
    transform(code, id) {
      if (id.endsWith("/vendor/translations/locales/en.ts"))
        return { code: "export default globalThis.__popcanMessages", map: null }
      if (id.endsWith("/src/i18n/kit.gen.ts")) return { code: keptKit(code, wanted), map: null }
      const used = id.includes("/src/") && !id.includes("/vendor/") ? [...code.matchAll(/\bkitProps\.(\w+)/g)] : []
      for (const m of used)
        if (!wanted.has(m[1] ?? "")) this.error(`kitProps.${m[1]} is used outside the scanned card sources`)
      return null
    },
  }
}

const known = new Set(
  [...(await Bun.file(licences).text()).matchAll(/^## (\S+) - (\S+) \(/gm)].map((m) => `${m[1]} ${m[2]}`),
)

for (const card of CARDS) {
  const modules = new Set<string>()
  const result = await build({
    root: web,
    configFile: false,
    logLevel: "warn",
    publicDir: false,
    plugins: [slim(), react(), tailwindcss()],
    build: {
      write: false,
      cssCodeSplit: false,
      modulePreload: false,
      rolldownOptions: {
        input: join(web, `src/cards/${card.name}.entry.tsx`),
        output: { format: "iife", codeSplitting: false },
      },
    },
  })
  const bundle = Array.isArray(result) ? result[0] : result
  if (!bundle || !("output" in bundle)) throw new Error(`${card.name}: nothing was built`)
  const scripts: string[] = []
  const styles: string[] = []
  for (const part of bundle.output) {
    if (part.type === "chunk") {
      scripts.push(part.code)
      for (const id of part.moduleIds) modules.add(id)
    } else if (part.fileName.endsWith(".css")) styles.push(String(part.source))
    else throw new Error(`${card.name}: ${part.fileName} is outside the page`)
  }
  if (scripts.length !== 1) throw new Error(`${card.name}: ${scripts.length} scripts, want one`)
  for (const id of modules) {
    const pkg = await packageOf(id)
    if (pkg && !known.has(pkg)) throw new Error(`${card.name}: ${pkg} is not in the panel's licence report`)
  }
  const script = scripts[0] ?? ""
  const html = cardPage({ title: card.title, script, style: styles.join("\n"), messages: usedMessages(script, en) })
  const size = new TextEncoder().encode(html).length
  if (size > MAX_BYTES) throw new Error(`${card.name}: ${size} bytes, the limit is ${MAX_BYTES}`)
  await Bun.write(join(out, `${card.name}.html`), html)
  console.log(`${card.name}.html  ${Math.round(size / 1024)} kB`)
}
