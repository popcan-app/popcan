import tailwindcss from "@tailwindcss/vite"
import react from "@vitejs/plugin-react"
import { build, type Plugin } from "vite"
import { join } from "node:path"
import { fileURLToPath } from "node:url"
import en from "./vendor/translations/locales/en"
import { cardPage, packageOf, usedMessages } from "./cards.page"

const web = fileURLToPath(new URL("./", import.meta.url))
const out = join(web, "../internal/cards/static")
const licences = join(web, "../internal/webui/static/.vite/licenses.md")

const CARDS: { name: string; title: string; plain?: boolean; folds?: false; slides?: false }[] = [
  { name: "ask", title: "Question" },
  { name: "code", title: "Code" },
  { name: "diff", title: "Changes" },
  { name: "repair", title: "Repair" },
  { name: "run", title: "Run" },
  { name: "sign-in", title: "Sign in" },
  { name: "skill-diff", title: "Skill changes" },
  { name: "wallet", title: "Wallet" },
  { name: "widget-preview", title: "Widget preview", folds: false },
  { name: "widget", title: "Widget", slides: false },
  { name: "page", title: "Page", plain: true, slides: false },
  { name: "variants", title: "Variants", slides: false },
]
const MAX_BYTES = 1 << 20

// The page carries only the messages its script names, so the module of all of them reads those.
const ownMessages: Plugin = {
  name: "popcan-card-messages",
  enforce: "pre",
  transform: (_, id) =>
    id.endsWith("/vendor/translations/locales/en.ts")
      ? { code: "export default globalThis.__popcanMessages", map: null }
      : null,
}

// Grammars and the code block's tabs do not fit beside the widget kit in 1 MiB, so such a card's Markdown shows code as
// plain text, still capped, as the code card does for hosts.
const plainParts: Record<string, string> = {
  "/components/data-display/highlight.ts": [
    "export const highlightLanguages = []",
    "export function resolveLanguage() { return undefined }",
    "export function highlightCode() { return undefined }",
  ].join("\n"),
  "/components/data-display/code-block.tsx": `export { CodeBlock, codeBlockLabels } from ${JSON.stringify(join(web, "src/cards/plain-code.tsx"))}`,
}
const swap = (name: string, parts: Record<string, string>): Plugin => ({
  name,
  enforce: "pre",
  transform: (_, id) => {
    const part = Object.keys(parts).find((end) => id.endsWith(end))
    return part ? { code: parts[part] ?? "", map: null } : null
  },
})
const plainCode = swap("popcan-card-plain-code", plainParts)

// A card whose segmented controls all have `fold="never"` does without the list they fold into.
const noList = swap("popcan-card-no-list", {
  "/ui/src/components/select.tsx": [
    "Select",
    "SelectContent",
    "SelectItem",
    "SelectTrigger",
    "SelectGroup",
    "SelectLabel",
    "SelectSeparator",
  ]
    .map((name) => `export const ${name} = () => null`)
    .join("\n"),
})

// Nothing in a card is dragged, and only a mark that slides from one choice to another moves with the layout.
const noDrag = swap("popcan-card-no-drag", {
  "/framer-motion/dist/es/motion/features/drag.mjs": "export const drag = {}",
})
const noSlide = swap("popcan-card-no-slide", {
  "/framer-motion/dist/es/motion/features/layout.mjs": "export const layout = {}",
})
const sliding = /\/vendor\/label\/ui\/src\/(?:motion\/indicator|components\/(?:tabs|segmented-control))\.tsx$/

const known = new Set(
  [...(await Bun.file(licences).text()).matchAll(/^## (\S+) - (\S+) \(/gm)].map((m) => `${m[1]} ${m[2]}`),
)

const sizes = await Promise.all(CARDS.map(make))
for (const [i, card] of CARDS.entries()) console.log(`${card.name}.html  ${Math.round((sizes[i] ?? 0) / 1024)} kB`)

async function make(card: (typeof CARDS)[number]) {
  const modules = new Set<string>()
  const result = await build({
    root: web,
    configFile: false,
    logLevel: "warn",
    publicDir: false,
    plugins: [
      ownMessages,
      ...(card.plain ? [plainCode] : []),
      ...(card.folds === false ? [noList] : []),
      noDrag,
      ...(card.slides === false ? [noSlide] : []),
      react(),
      tailwindcss(),
    ],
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
    if (card.slides === false && sliding.test(id))
      throw new Error(`${card.name}: ${id} slides, but the card has no layout`)
    const pkg = await packageOf(id)
    if (pkg && !known.has(pkg)) throw new Error(`${card.name}: ${pkg} is not in the panel's licence report`)
  }
  const script = scripts[0] ?? ""
  const html = cardPage({ title: card.title, script, style: styles.join("\n"), messages: usedMessages(script, en) })
  const size = new TextEncoder().encode(html).length
  if (size > MAX_BYTES) throw new Error(`${card.name}: ${size} bytes, the limit is ${MAX_BYTES}`)
  await Bun.write(join(out, `${card.name}.html`), html)
  return size
}
