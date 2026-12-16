import { dirname, join } from "node:path"

// The host sets the real policy; this keeps the page closed under a host that sets a loose one.
const POLICY =
  "img-src data:; media-src 'none'; font-src 'none'; connect-src 'none'; frame-src 'none'; worker-src 'none'; object-src 'none'; base-uri 'none'; form-action 'none'"

export interface PageParts {
  title: string
  script: string
  style: string
  messages: Readonly<Record<string, string>>
}

export function inlineScript(code: string): string {
  return code.replaceAll(/<(?=\/script|!--|script)/gi, "\\x3c")
}

function checkStyle(css: string): string {
  if (/<\/style/i.test(css)) throw new Error("the style closes its own element")
  const outside = /@import|@font-face|url\((?!["']?(?:data:|#))/i.exec(css)
  if (outside) throw new Error(`the style loads something: ${css.slice(outside.index, outside.index + 80)}`)
  return css
}

export function cardPage({ title, script, style, messages }: PageParts): string {
  const strings = JSON.stringify(messages).replaceAll("<", "\\u003c")
  return [
    '<!doctype html><html lang="en" data-look="milk" data-scheme="light"><head><meta charset="utf-8">',
    `<meta http-equiv="Content-Security-Policy" content="${POLICY}">`,
    '<meta name="viewport" content="width=device-width, initial-scale=1"><meta name="color-scheme" content="light dark">',
    `<title>${title}</title><style>${checkStyle(style)}</style></head><body><div id="root"></div>`,
    `<script>globalThis.__popcanMessages=${strings}</script><script>${inlineScript(script)}</script></body></html>\n`,
  ].join("")
}

/** The messages whose keys are still string literals in the built script. */
export function usedMessages(script: string, all: Readonly<Record<string, string>>): Record<string, string> {
  const found = new Set([...script.matchAll(/(["'`])([A-Za-z][\w-]*(?:\.[\w-]+)+)\1/g)].map((m) => m[2] ?? ""))
  return Object.fromEntries(Object.entries(all).filter(([key]) => found.has(key)))
}

export async function packageOf(moduleId: string): Promise<string | undefined> {
  const path = moduleId.replace(/^\0/, "").split("?")[0] ?? ""
  if (!path.includes("/node_modules/")) return undefined
  for (let dir = dirname(path); dir.includes("/node_modules/"); dir = dirname(dir)) {
    const manifest = Bun.file(join(dir, "package.json"))
    if (!(await manifest.exists())) continue
    const json = (await manifest.json()) as { name?: string; version?: string }
    if (json.name && json.version) return `${json.name} ${json.version}`
  }
  return undefined
}
