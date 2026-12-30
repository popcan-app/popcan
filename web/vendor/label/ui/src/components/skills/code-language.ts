import { javascript } from "@codemirror/lang-javascript"
import { json } from "@codemirror/lang-json"
import { SQLite, sql } from "@codemirror/lang-sql"
import { foldService, getIndentUnit, indentService, StreamLanguage, type StreamParser } from "@codemirror/language"
import { css } from "@codemirror/legacy-modes/mode/css"
import { dockerFile } from "@codemirror/legacy-modes/mode/dockerfile"
import { nginx } from "@codemirror/legacy-modes/mode/nginx"
import { properties } from "@codemirror/legacy-modes/mode/properties"
import { python } from "@codemirror/legacy-modes/mode/python"
import { shell } from "@codemirror/legacy-modes/mode/shell"
import { toml } from "@codemirror/legacy-modes/mode/toml"
import { xml } from "@codemirror/legacy-modes/mode/xml"
import { yaml } from "@codemirror/legacy-modes/mode/yaml"
import type { EditorState, Extension } from "@codemirror/state"
import type { CodeLanguage } from "./code-editor-model"
import { markdownMode } from "./code-markdown"

const maxFoldLines = 5000

type FoldStyle = "indent" | "section"

const indentOf = (text: string) => text.length - text.trimStart().length

/** Where the block that begins in a line ends, or undefined when the line begins none. */
export function foldEnd(state: EditorState, from: number, style: FoldStyle): number | undefined {
  const first = state.doc.lineAt(from)
  const text = first.text.trim()
  if (text === "") return undefined
  if (style === "section" && !text.startsWith("[")) return undefined
  const indent = indentOf(first.text)
  const item = text === "-" || text.startsWith("- ")
  let end: number | undefined
  const last = Math.min(state.doc.lines, first.number + maxFoldLines)
  for (let number = first.number + 1; number <= last; number += 1) {
    const line = state.doc.line(number)
    const next = line.text.trim()
    if (next === "") continue
    if (style === "section") {
      if (next.startsWith("[")) break
    } else {
      const deeper = indentOf(line.text) - indent
      const listed = deeper === 0 && !item && text.endsWith(":") && (next === "-" || next.startsWith("- "))
      if (deeper < 0 || (deeper === 0 && !listed)) break
    }
    end = line.to
  }
  return end
}

const folds = (style: FoldStyle) =>
  foldService.of((state, from, to) => {
    const end = foldEnd(state, from, style)
    return end !== undefined && end > to ? { from: to, to: end } : null
  })

const opensBlock = /(?:^|\s)[^\s#][^#]*:\s*(?:[|>][+-]?\d?)?\s*$|^\s*[^\s#:]+:\s*(?:[|>][+-]?\d?)?\s*$/

const yamlIndent = indentService.of((context, pos) => {
  const before = context.lineAt(pos, -1)
  const text = before.text.slice(0, Math.max(0, pos - before.from))
  if (text.length > 1000 || !opensBlock.test(text)) return undefined
  const inner = /^\s*(?:-\s+)*/.exec(text)?.[0].length ?? 0
  return inner + getIndentUnit(context.state)
})

const settingsMode: StreamParser<unknown> = {
  ...properties,
  token: (stream, state) => {
    const style = properties.token(stream, state)
    return style === "def" ? "atom" : style
  },
}

const stream = <State>(mode: StreamParser<State>, ...more: Extension[]): Extension => [
  StreamLanguage.define(mode),
  ...more,
]

const made = new Map<CodeLanguage, Extension>()

const makers: Record<CodeLanguage, () => Extension> = {
  typescript: () => javascript({ typescript: true }),
  json: () => json(),
  sql: () => sql({ dialect: SQLite }),
  yaml: () => stream(yaml, folds("indent"), yamlIndent),
  python: () => stream(python, folds("indent")),
  shell: () => stream(shell, folds("indent")),
  ini: () => stream(settingsMode, folds("section")),
  toml: () => stream(toml, folds("section")),
  nginx: () => stream(nginx, folds("indent")),
  dockerfile: () => stream(dockerFile),
  xml: () => stream(xml, folds("indent")),
  css: () => stream(css, folds("indent")),
  markdown: () => stream(markdownMode),
  plain: () => [],
}

export function languageExtension(language: CodeLanguage): Extension {
  const known = made.get(language)
  if (known) return known
  const extension = makers[language]()
  made.set(language, extension)
  return extension
}
