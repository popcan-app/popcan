import { readFileSync } from "node:fs"
const kitPath = "../web/vendor/label/ui/src/index.ts"
const enPath = "../web/vendor/translations/locales/en.ts"
const kit = (await import(kitPath)) as Record<string, unknown>
const en = ((await import(enPath)) as { default: Record<string, string> }).default

const target = "web/src/i18n/kit.gen.ts"
const widgetTarget = "web/src/i18n/kit-widgets.gen.ts"
const messages: Record<string, string> = en
const shared = ["appState", "deviceState", "actor", "vaultKind", "eventStatus", "keyboardMode"]
const sharedObjects = new Map<unknown, string>()
for (const s of shared) sharedObjects.set(kit[`${s}Labels`], s)

const weekdays = ["sun", "mon", "tue", "wed", "thu", "fri", "sat"]
const months = ["jan", "feb", "mar", "apr", "may", "jun", "jul", "aug", "sep", "oct", "nov", "dec"]
const missing: string[] = []
const overrides: Record<string, string> = {
  "ui.storageTree.usageText":
    '(used, total) => t("ui.storageTree.usageText", { used: formatSize(used), total: formatSize(total) })',
  "ui.uploadDialog.limits": `({ maxSize, maxFiles }) => {
      const files = maxFiles !== undefined && Number.isFinite(maxFiles) ? Math.max(0, Math.floor(maxFiles)) : undefined
      const size = maxSize !== undefined && Number.isFinite(maxSize) ? formatBytes(maxSize) : undefined
      if (files === undefined && size === undefined) return undefined
      return t("ui.uploadDialog.limits", { maxSize: size ?? "none", maxFiles: files ?? 0 })
    }`,
  "ui.permissionsDelta.riskySummary":
    '(risky) => t("ui.permissionsDelta.riskySummary", { count: risky.length, first: risky[0]?.label ?? "" })',
}

const camel = (s: string) => s.replace(/-([a-z0-9])/g, (_, c: string) => c.toUpperCase())
const prop = (k: string) => (/^[A-Za-z_$][\w$]*$/.test(k) ? k : JSON.stringify(k))

function args(key: string): string[] {
  const src = messages[key] ?? ""
  const names: string[] = []
  let depth = 0
  for (let i = 0; i < src.length; i++) {
    if (src[i] === "'") {
      const end = src.indexOf("'", i + 1)
      if (end > i + 1) i = end
      continue
    }
    if (src[i] === "{") {
      if (depth % 2 === 0) {
        const m = /^\s*([A-Za-z_][\w]*)\s*(,|\})/.exec(src.slice(i + 1))
        if (m && !names.includes(m[1]!)) names.push(m[1]!)
      }
      depth++
    } else if (src[i] === "}") depth--
  }
  return names
}

function params(fn: (...a: never[]) => unknown): { list: string; names: string[]; body: string } {
  const s = String(fn)
  const m = /^\s*(?:function[^(]*)?\(([^)]*)\)|^\s*([A-Za-z_$][\w$]*)\s*=>/.exec(s)
  const raw = (m?.[1] ?? m?.[2] ?? "").trim()
  if (raw.startsWith("{")) {
    const names = raw
      .replace(/[{}]/g, "")
      .split(",")
      .map((x) => x.trim().split(/[:=\s]/)[0]!)
      .filter(Boolean)
    return { list: "o", names: names.map((n) => `o.${n}`), body: s }
  }
  const names = raw
    .split(",")
    .map((x) => x.trim().split(/[=\s]/)[0]!)
    .filter(Boolean)
  return { list: names.join(", "), names, body: s }
}

function fnExpr(key: string, fn: (...a: never[]) => unknown): string {
  const p = params(fn)
  const want = args(key)
  const src = messages[key] ?? ""
  if (key in overrides) return overrides[key]!
  const pairs = want.map((a, i) => {
    let v: string | undefined
    const own = p.names.find((n) => n === a || n === `o.${a}`)
    if (own) {
      const esc = own.replace(".", "\\.")
      const field = new RegExp(`\\$\\{${esc}\\.(\\w+)\\s*\\}`).exec(p.body)?.[1]
      const join = new RegExp(`\\$\\{${esc}\\.join\\(("[^"]*")\\)\\s*\\}`).exec(p.body)?.[1]
      v = field ? `${own}.${field}` : join ? `${own}.join(${join})` : own
    }
    if (!v && !own) {
      const field = p.names.find((n) => new RegExp(`\\$\\{${n.replace(".", "\\.")}\\.${a}\\b`).test(p.body))
      v = field ? `${field}.${a}` : undefined
    }
    if (!v && !own) {
      const holder = p.names.find((n) => new RegExp(`\\b${n.replace(".", "\\.")}\\.\\w+`).test(p.body))
      const f = holder
        ? new RegExp(`\\b${holder.replace(".", "\\.")}\\.(\\w+)(?!\\s*\\()`).exec(p.body)?.[1]
        : undefined
      v = holder && f && a === holder ? `${holder}.${f}` : undefined
    }
    if (!v && p.names[i] && want.length === p.names.length) v = p.names[i]
    if (!v) {
      missing.push(`${key}: argument ${a} has no parameter in (${p.list})`)
      v = "undefined"
    }
    const none = new RegExp(`\\{\\s*${a}\\s*,\\s*select\\s*,[^]*\\bnone\\s*\\{`).test(src)
    const select = new RegExp(`\\{\\s*${a}\\s*,\\s*select\\s*,`).test(src)
    if (none) v = `${v} == null ? "none" : String(${v})`
    else if (select) v = `String(${v})`
    else if (/^\w+$/.test(v) && /=>\s*jsx/.test(p.body)) v = `prim(${v})`
    return `${prop(a)}: ${v}`
  })
  const used = new Set(pairs.join(" ").match(/[A-Za-z_$][\w$]*/g))
  const list =
    p.list === "o"
      ? used.has("o")
        ? "o"
        : "_o"
      : p.list
          .split(", ")
          .filter(Boolean)
          .map((n) => (used.has(n) ? n : `_${n}`))
          .join(", ")
  return `(${list}) => t(${JSON.stringify(key)}${pairs.length ? `, { ${pairs.join(", ")} }` : ""})`
}

function value(key: string, v: unknown, depth: number, ref: string): string {
  const pad = "  ".repeat(depth)
  if (typeof v === "string") {
    if (key in messages) return `t(${JSON.stringify(key)})`
    missing.push(`${key}: no message`)
    return ref
  }
  if (typeof v === "function") {
    if (key in messages) return fnExpr(key, v as (...a: never[]) => unknown)
    missing.push(`${key}: no message`)
    return ref
  }
  if (Array.isArray(v)) {
    const names = v.length === 7 ? weekdays : v.length === 12 ? months : v.map((_, i) => String(i))
    return `[${v.map((x, i) => value(`${key}.${names[i]}`, x, depth + 1, `${ref}[${i}]!`)).join(", ")}]`
  }
  if (v && typeof v === "object") {
    const s = sharedObjects.get(v)
    if (s && !key.endsWith(`ui.${s}`)) return `kit.${s}`
    const lines = Object.entries(v).map(
      ([k, x]) => `${pad}  ${prop(k)}: ${value(`${key}.${camel(k)}`, x, depth + 1, `${ref}[${JSON.stringify(k)}]`)},`,
    )
    return `{\n${lines.join("\n")}\n${pad}}`
  }
  return JSON.stringify(v)
}

const entries = Object.entries(kit)
  .filter(([k, v]) => k.endsWith("Labels") && k !== "Labels" && v && typeof v === "object" && !Array.isArray(v))
  .toSorted(([a], [b]) => {
    const sa = shared.includes(a.slice(0, -6)) ? 0 : 1
    const sb = shared.includes(b.slice(0, -6)) ? 0 : 1
    return sa - sb || a.localeCompare(b)
  })

const body = entries.map(([k, v]) => {
  const c = k.slice(0, -6)
  return `  ${prop(c)}: ${value(`ui.${c}`, v, 1, `KV.${k}`)} satisfies typeof K.${k},`
})

const sources = [...new Bun.Glob("web/vendor/label/ui/src/**/*.tsx").scanSync(".")]
  .filter((f) => !f.includes(".stories."))
  .map((f) => ({ f, s: readFileSync(f, "utf8") }))

const manualProps: Record<string, Record<string, string>> = {
  kindPickerLabels: { labels: "kit.kindPicker.labels" },
  kpiTileLabels: { directionLabels: "kit.kpiTile.directionLabels" },
  stageControlsLabels: { label: "kit.stageControls.label", labels: "kit.stageControls" },
  taskStatusPillLabels: { statusLabels: "kit.taskStatusPill.statusLabels" },
  widgetFaceLabels: { labels: "kit.widgetFace" },
}

function propsFor(k: string): Map<string, string> {
  const c = k.slice(0, -6)
  const out = new Map<string, string>()
  if (manualProps[k]) return new Map(Object.entries(manualProps[k]))
  const file = sources.find((x) => x.s.includes(`export const ${k}`))
  if (!file) return out
  const s = file.s
  const rename = (name: string) => new RegExp(`\\b(\\w+)\\s*:\\s*${name}\\b\\s*[,}=]`).exec(s)?.[1] ?? name
  for (const m of s.matchAll(new RegExp(`\\{\\s*\\.\\.\\.${k}((?:\\.\\w+)*)\\s*,\\s*\\.\\.\\.(\\w+)\\s*\\}`, "g")))
    out.set(rename(m[2]!), `kit.${c}${m[1]}`)
  for (const m of s.matchAll(
    new RegExp(
      `(?<!(?:const|let|var)\\s+)\\b([a-z]\\w*)(?:\\s*:\\s*[A-Z]\\w*)?\\s*=\\s*${k}((?:\\.\\w+)*)\\s*[,}\\n]`,
      "g",
    ),
  ))
    out.set(m[1]!, `kit.${c}${m[2]}`)
  for (const m of s.matchAll(new RegExp(`\\b(\\w+)\\?\\.(\\w+)\\s*\\?\\?\\s*${k}\\.\\2\\b`, "g")))
    out.set(m[1]!, `kit.${c}`)
  return out
}

const props = entries.flatMap(([k]) => {
  const c = k.slice(0, -6)
  const C = c[0]!.toUpperCase() + c.slice(1)
  if (!(C in kit)) return []
  const m = propsFor(k)
  if (!m.size) return []
  const fields = [...m].toSorted(([a], [b]) => a.localeCompare(b)).map(([p, v]) => `${prop(p)}: ${v}`)
  return [[k, `  ${prop(c)}: { ${fields.join(", ")} } satisfies Partial<ComponentProps<typeof K.${C}>>,`] as const]
})

// The widget sets live in a module of their own, so a chat card does not carry the labels of the whole kit.
const own = (k: string) => k === "walletFaceLabels" || /^widget[A-Z]/.test(k)
const setsOf = (pick: (k: string) => boolean) => body.filter((_, i) => pick(entries[i]![0])).join("\n")
const propsOf = (pick: (k: string) => boolean) =>
  props
    .filter(([k]) => pick(k))
    .map(([, line]) => line)
    .join("\n")
const head = (code: string) => `// Code generated by scripts/kit-labels.ts from label and translations. DO NOT EDIT.
import type { ComponentProps } from "react"
import type * as K from "@popcan/ui"
${code.includes("KV.") ? 'import * as KV from "@popcan/ui"\n' : ""}`

const widgetSets = setsOf(own)
const widgets = `${head(widgetSets)}import { t } from "./index"

const kit = {
${widgetSets}
}

export { kit as widgetKit }

export const widgetProps = {
${propsOf(own)}
}
`

const isShared = (k: string) => shared.includes(k.slice(0, -6))
const sharedSets = setsOf((k) => !own(k) && isShared(k))
const restSets = setsOf((k) => !own(k) && !isShared(k))
const prim = `${sharedSets}\n${restSets}`.includes("prim(")
  ? '\nconst prim = (x: unknown) => (typeof x === "string" || typeof x === "number" ? x : String(x ?? ""))\n'
  : ""
const text = `${head(`${sharedSets}\n${restSets}`)}import { formatBytes, formatSize } from "@popcan/ui"
import { t } from "./index"
import { widgetKit, widgetProps } from "./kit-widgets.gen"
${prim}
const kit = {} as {
${entries.map(([k]) => `  ${prop(k.slice(0, -6))}: typeof K.${k}`).join("\n")}
}

Object.assign(kit, widgetKit, {
${sharedSets}
})

Object.assign(kit, {
${restSets}
})

export { kit }

export const kitProps = {
  ...widgetProps,
${propsOf((k) => !own(k))}
}
`
await Bun.write(target, text)
await Bun.write(widgetTarget, widgets)
if (missing.length) {
  console.error(missing.join("\n"))
  console.error(`${missing.length} kit labels have no message in translations`)
  process.exit(1)
}
console.log(`${target}: ${entries.length} label sets, ${props.length} components`)
