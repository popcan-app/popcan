import type { MessageKey } from "../../i18n"
import { lineOf, listsBelow, namesBelow, putBelow, type Insert } from "./outline"

/** Lines to write below a path, and the name that tells whether they are there. */
export interface Piece {
  under: readonly string[]
  lines: readonly string[]
}

export interface Example {
  id: string
  title: MessageKey
  text: MessageKey
  pieces: readonly Piece[]
}

const OWN = ["x-popcan"] as const
/** Stands for the first program of the file the example goes into. */
const WEB = "web"

export const EXAMPLES: readonly Example[] = [
  {
    id: "page",
    title: "serverapps.guide.page.title",
    text: "serverapps.guide.page.text",
    pieces: [{ under: OWN, lines: ["web:", "  service: web", "  port: 8080"] }],
  },
  {
    id: "password",
    title: "serverapps.guide.password.title",
    text: "serverapps.guide.password.text",
    pieces: [
      { under: [...OWN, "secrets"], lines: ["DB_PASSWORD:", "  make: password"] },
      { under: ["services", WEB, "environment"], lines: ["DB_PASSWORD: $DB_PASSWORD"] },
    ],
  },
  {
    id: "ask",
    title: "serverapps.guide.ask.title",
    text: "serverapps.guide.ask.text",
    pieces: [
      { under: [...OWN, "secrets"], lines: ["MAIL_PASSWORD:", "  ask: Password of your mail server"] },
      { under: ["services", WEB, "environment"], lines: ["MAIL_PASSWORD: $MAIL_PASSWORD"] },
    ],
  },
  {
    id: "data",
    title: "serverapps.guide.data.title",
    text: "serverapps.guide.data.text",
    pieces: [{ under: ["services", WEB, "volumes"], lines: ["- ./data:/data"] }],
  },
  {
    id: "file",
    title: "serverapps.guide.file.title",
    text: "serverapps.guide.file.text",
    pieces: [{ under: ["services", WEB, "volumes"], lines: ["- ./files/app.conf:/etc/app.conf:ro"] }],
  },
  {
    id: "fill",
    title: "serverapps.guide.fill.title",
    text: "serverapps.guide.fill.text",
    pieces: [{ under: [...OWN, "fill"], lines: ["- files/app.conf"] }],
  },
  {
    id: "start",
    title: "serverapps.guide.start.title",
    text: "serverapps.guide.start.text",
    pieces: [{ under: [...OWN, "start"], lines: ["- from: files/app.conf", "  to: ./data/app.conf"] }],
  },
  {
    id: "memory",
    title: "serverapps.guide.memory.title",
    text: "serverapps.guide.memory.text",
    pieces: [{ under: ["services", WEB], lines: ["mem_limit: 512m"] }],
  },
  {
    id: "copies",
    title: "serverapps.guide.copies.title",
    text: "serverapps.guide.copies.text",
    pieces: [
      { under: OWN, lines: ["copies:", "  when: daily", "  databases:", "    - service: web", "      kind: postgres"] },
    ],
  },
  {
    id: "network",
    title: "serverapps.guide.network.title",
    text: "serverapps.guide.network.text",
    pieces: [{ under: OWN, lines: ["network:", "  exit: none"] }],
  },
  {
    id: "connect",
    title: "serverapps.guide.connect.title",
    text: "serverapps.guide.connect.text",
    pieces: [{ under: [...OWN, "connect"], lines: ["- from: web", "  app: wiki", "  service: db"] }],
  },
]

const nameIn = (line: string) => /^([\w.-]+):/.exec(line)?.[1]

/** An example with the first program of the file in place of web. */
export function fitted(example: Example, text: string): readonly Piece[] {
  const first = namesBelow(text, ["services"])[0] ?? WEB
  return example.pieces.map(({ under, lines }) => ({
    under: under.map((name, i) => (i === 1 && name === WEB && under[0] === "services" ? first : name)),
    lines: lines.map((l) => l.replace(/^(\s*(?:- )?(?:service|from): )web$/, `$1${first}`)),
  }))
}

/** The example as a person reads it, as one piece of a file. */
export function exampleText(pieces: readonly Piece[]): string {
  return pieces
    .map(({ under, lines }) => [
      ...under.map((name, i) => `${"  ".repeat(i)}${name}:`),
      ...lines.map((l) => "  ".repeat(under.length) + l),
    ])
    .map((l) => l.join("\n"))
    .join("\n")
}

export type Put = { put: Insert } | { there: number } | { no: true }

/** How one piece goes into a file: where it goes, in which line it is already, or that it has to be written by hand. */
export function putPiece(text: string, piece: Piece): Put {
  const { under } = piece
  const listed = under.at(-1) === "environment" && listsBelow(text, under)
  const lines = listed ? piece.lines.map((l) => `- ${l.replace(": ", "=")}`) : piece.lines
  const name = nameIn(lines[0] ?? "")
  const there = name === undefined ? undefined : lineOf(text, [...under, name])
  if (there !== undefined) return { there }
  if (name === undefined && text.split("\n").some((l) => l.trim() === lines[0]?.trim())) {
    const line = text.split("\n").findIndex((l) => l.trim() === lines[0]?.trim())
    return { there: line + 1 }
  }
  const block =
    under[0] === "x-popcan" && lineOf(text, ["x-popcan"]) === undefined
      ? putBelow(text, OWN, ["version: 1", ...nest(under.slice(1), lines)])
      : putBelow(text, under, lines)
  return block ? { put: block } : { no: true }
}

const nest = (names: readonly string[], lines: readonly string[]): string[] => [
  ...names.map((name, i) => `${"  ".repeat(i)}${name}:`),
  ...lines.map((l) => "  ".repeat(names.length) + l),
]
