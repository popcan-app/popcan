import { StringStream } from "@codemirror/streamparser"
import { tags, type Highlighter, type Tag } from "@lezer/highlight"

/** What the small modes for files read line by line have in common. */
export interface LineMode<State> {
  startState?: (indentUnit: number) => State
  token: (stream: StringStream, state: State) => string | null
  blankLine?: (state: State, indentUnit: number) => void
}

const TAB = 4
const INDENT = 2
const TRIES = 10

const names: Readonly<Record<string, string>> = {
  variable: "variableName",
  "variable-2": "variableName.special",
  "string-2": "string.special",
  def: "variableName.definition",
  tag: "tagName",
  attribute: "attributeName",
  type: "typeName",
  builtin: "variableName.standard",
  qualifier: "modifier",
  error: "invalid",
  header: "heading",
  property: "propertyName",
}
const known: Readonly<Record<string, Tag | ((tag: Tag) => Tag) | undefined>> = Object.assign(Object.create(null), tags)

function tagsOf(style: string): Tag[] {
  return style.split(" ").flatMap((name) => {
    let found: Tag | undefined
    for (const part of (names[name] ?? name).split(".")) {
      const value = known[part]
      if (typeof value === "function") found = found && value(found)
      else found ??= value
    }
    return found ?? []
  })
}

/** Names the parts of a text with a mode that reads line by line, without the editor such modes are made for. False when the time ran out. */
export function highlightLines<State>(
  mode: LineMode<State>,
  code: string,
  highlighter: Highlighter,
  onPart: (from: number, to: number, classes: string) => void,
  goesOn: () => boolean,
): boolean {
  const classes = new Map<string, string | null>()
  const state = mode.startState?.(INDENT) as State
  let start = 0
  for (const line of code.split("\n")) {
    if (!goesOn()) return false
    if (line === "") mode.blankLine?.(state, INDENT)
    const stream = new StringStream(line, TAB, INDENT)
    while (!stream.eol()) {
      stream.start = stream.pos
      let style: string | null = null
      for (let i = 0; i < TRIES && stream.pos <= stream.start; i += 1) style = mode.token(stream, state)
      if (stream.pos <= stream.start) return false
      if (!style) continue
      let name = classes.get(style)
      if (name === undefined) {
        name = highlighter.style(tagsOf(style))
        classes.set(style, name)
      }
      if (name) onPart(start + stream.start, start + stream.pos, name)
    }
    start += line.length + 1
  }
  return true
}
