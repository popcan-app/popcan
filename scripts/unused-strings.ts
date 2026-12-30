import { readFileSync } from "node:fs"
import { parseSync, Visitor, type ESTree } from "vite"

type Messages = Readonly<Record<string, string>>
type Reasons = Readonly<Record<string, string>>

/** Keys no code of the panel names, each with its reason. A `*` at the end stands for all keys that begin so. */
export const KEPT: Reasons = {
  "agentp.chat.fileAfter": "for the chat's box, which comes next",
  "agentp.chat.next.*": "for the message that waits in line, which comes next",
  "agentp.chat.rename": "for renaming a chat, which comes next",
  "agentp.chat.renameLabel": "for renaming a chat, which comes next",
  "agentp.chat.replies": "for the suggested replies, which come next",
  "agentp.chat.repliesHint": "for the suggested replies, which come next",
  "agentp.setting.agent.hints": "for the switch in the agent settings, which comes next",
  "agentp.settingHint.agent.hints": "for the switch in the agent settings, which comes next",
  "common.action.manage": "part of the resources the device app vendors, goes with its next update",
  "common.action.search": "part of the resources the device app vendors, goes with its next update",
  "device.*": "words of the device app",
  "machines.app.onRequest": "for the page of a server app, which comes with the apps themselves",
  "requests.answer.best": "for the new question card, which comes next",
  "requests.answer.several": "for the new question card, which comes next",
  "requests.chat.own": "for the new question card, which comes next",
  "requests.done.again": "for the new question card, which comes next",
  "settings.panel.scope.*": "the key ends with the name of a right, which has a dot",
  "settings.panel.webhooks.event.*": "the key ends with the name of an event, which has a dot",
}

const HOLE = "\0"

/** What an expression can be as text. What only a run knows is a hole. */
function texts(node: ESTree.Node): string[] {
  switch (node.type) {
    case "Literal":
      return [typeof node.value === "string" ? node.value : HOLE]
    case "TemplateLiteral":
      return node.quasis.reduce<string[]>(
        (all, quasi, i) => {
          const hole = node.expressions[i]
          const next = hole ? texts(hole) : [""]
          return all.flatMap((a) => next.map((b) => a + (quasi.value.cooked ?? "") + b))
        },
        [""],
      )
    case "BinaryExpression":
      if (node.operator !== "+") return [HOLE]
      return texts(node.left).flatMap((a) => texts(node.right).map((b) => a + b))
    case "ConditionalExpression":
      return [...texts(node.consequent), ...texts(node.alternate)]
    case "LogicalExpression":
      return [...texts(node.left), ...texts(node.right)]
    case "ParenthesizedExpression":
    case "TSAsExpression":
    case "TSNonNullExpression":
    case "TSSatisfiesExpression":
      return texts(node.expression)
    default:
      return [HOLE]
  }
}

export function textsOf(file: string, code: string): Set<string> {
  const { program, errors } = parseSync(file, code)
  if (errors.length > 0) throw new Error(`${file} cannot be read: ${errors[0]?.message}`)
  const found = new Set<string>()
  const add = (node: ESTree.Node) => {
    for (const text of texts(node)) found.add(text)
  }
  new Visitor({ Literal: add, TemplateLiteral: add, BinaryExpression: add }).visit(program)
  return found
}

const escaped = (text: string) => text.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")

/** The keys that no text of the code is or can become. A hole stands for one part of a key, never for several. */
export function unusedKeys(messages: Messages, found: ReadonlySet<string>): string[] {
  const namespaces = new Set(Object.keys(messages).map((key) => key.slice(0, key.indexOf(".") + 1)))
  const shapes = [...found]
    .filter((text) => text.includes(HOLE) && namespaces.has(text.slice(0, text.indexOf(".") + 1)))
    .map((text) => new RegExp(`^${text.split(HOLE).map(escaped).join("[^.]+")}$`))
  return Object.keys(messages).filter((key) => !found.has(key) && !shapes.some((shape) => shape.test(key)))
}

const covers = (name: string, key: string) => (name.endsWith("*") ? key.startsWith(name.slice(0, -1)) : key === name)

export function problems(messages: Messages, found: ReadonlySet<string>, kept: Reasons = KEPT): string[] {
  const names = Object.keys(kept)
  const unused = unusedKeys(messages, found)
  return [
    ...unused.filter((key) => !names.some((name) => covers(name, key))).map((key) => `${key}: nobody uses it`),
    ...names
      .filter((name) => !unused.some((key) => covers(name, key)))
      .map((name) => `${name}: the exception is no longer needed`),
  ]
}

export function panelTexts(root: string): Set<string> {
  const found = new Set<string>()
  for (const glob of ["web/*.ts", "web/{src,scene}/**/*.{ts,tsx}"]) {
    for (const file of new Bun.Glob(glob).scanSync(root)) {
      if (/\.test\.tsx?$|\/testing\//.test(file)) continue
      for (const text of textsOf(file, readFileSync(`${root}/${file}`, "utf8"))) found.add(text)
    }
  }
  return found
}

if (import.meta.main) {
  const root = `${import.meta.dir}/..`
  const { default: messages } = (await import(`${root}/web/vendor/translations/locales/en.ts`)) as { default: Messages }
  const wrong = problems(messages, panelTexts(root))
  if (wrong.length > 0) {
    console.error(wrong.join("\n"))
    console.error("Remove unused words from popcan-app/translations and run make translations.")
    console.error("A key that code builds in a way scripts/unused-strings.ts cannot see gets a reason in KEPT there.")
    process.exit(1)
  }
}
