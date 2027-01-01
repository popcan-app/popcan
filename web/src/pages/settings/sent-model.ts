import { has, locale, t, type MessageKey } from "../../i18n"
import { shortCount } from "../../lib/format"
import { humanize } from "../link-model"

export const GROUPS = ["server", "opened", "phone", "agents", "alone", "backups", "inbox", "setup", "other"] as const
export type GroupId = (typeof GROUPS)[number]

export interface Words {
  group: GroupId
  lines: string[]
}

export interface DayWords {
  date: string
  groups: Words[]
}

export interface BatchWords {
  server: string[]
  days: DayWords[]
}

type Numbers = Readonly<Record<string, number>>

const record = (v: unknown): Record<string, unknown> =>
  typeof v === "object" && v !== null && !Array.isArray(v) ? (v as Record<string, unknown>) : {}

const numbers = (v: unknown): Numbers =>
  Object.fromEntries(Object.entries(record(v)).filter((e): e is [string, number] => typeof e[1] === "number"))

const text = (v: unknown): string => (typeof v === "string" || typeof v === "number" ? String(v) : "")

const AGENTS: Readonly<Record<string, string>> = {
  claude: "Claude Code",
  codex: "Codex",
  antigravity: "Antigravity",
  copilot: "GitHub Copilot",
}

function agentName(id: string): string {
  if (id === "other") return t("stats.agent.otherName")
  const key = `agentp.provider.${id}`
  return AGENTS[id] ?? (has(key) ? t(key) : id)
}

const FAULTS: Readonly<Record<string, MessageKey>> = {
  host: "stats.fault.host",
  engine: "stats.fault.engine",
  refused: "stats.fault.refused",
  memory: "stats.fault.memory",
  exited: "stats.fault.exited",
  silent: "stats.fault.silent",
  download: "stats.fault.download",
  space: "stats.fault.space",
}

const AGENT_FAULTS: Readonly<Record<string, MessageKey>> = {
  "key-refused": "stats.agentFault.keyRefused",
  "provider-busy": "stats.agentFault.providerBusy",
  "model-needed": "stats.agentFault.modelNeeded",
  "provider-failed": "stats.agentFault.providerFailed",
}

const FLAGS: Readonly<Record<string, readonly [GroupId, MessageKey]>> = {
  "look.changed": ["opened", "stats.look.changed"],
  "phone.takeovers": ["phone", "stats.phone.takeover"],
  "phone.log_opened": ["phone", "stats.phone.log"],
  "net.rules": ["phone", "stats.phone.rules"],
  "agent.day": ["agents", "stats.agent.day"],
  "used.mcp": ["agents", "stats.agent.mcp"],
  "backups.made": ["backups", "stats.backup.made"],
  "backups.away": ["backups", "stats.backup.away"],
  "backups.failed": ["backups", "stats.backup.failed"],
  "backups.restore_dropped": ["backups", "stats.backup.dropped"],
  "backups.moved_out": ["backups", "stats.backup.movedOut"],
  "backups.moved_in": ["backups", "stats.backup.movedIn"],
  "inbox.app_notes": ["inbox", "stats.inbox.notes"],
  "inbox.replies": ["inbox", "stats.inbox.reply"],
  "used.calls": ["inbox", "stats.inbox.call"],
  "used.sms": ["inbox", "stats.inbox.sms"],
  "used.device_speech": ["inbox", "stats.inbox.speech"],
  "setup.step.power": ["setup", "stats.step.power"],
}

const COUNTS: Readonly<Record<string, readonly [GroupId, (count: number) => string]>> = {
  "phone.ready_minutes": ["phone", (n) => t("stats.phone.ready", { count: n / 60 })],
  "phone.watch_minutes": ["phone", (count) => t("stats.phone.watched", { count })],
  "phone.apps": ["phone", (count) => t("stats.phone.apps", { count })],
  "phone.updates": ["phone", (count) => t("stats.phone.updates", { count })],
  "phone.rollbacks": ["phone", (count) => t("stats.phone.rollbacks", { count })],
  "phone.comebacks": ["phone", (count) => t("stats.phone.comebacks", { count })],
  "chats.started": ["agents", (count) => t("stats.agent.chats", { count })],
  "tasks.runs": ["alone", (count) => t("stats.alone.tasks", { count })],
  "skills.count": ["alone", (count) => t("stats.alone.skills", { count })],
  "backups.restored": ["backups", (count) => t("stats.backup.restored", { count })],
  "server_apps.count": ["server", (count) => t("stats.server.appsCount", { count })],
  "machines.count": ["server", (count) => t("stats.server.machines", { count })],
}

const PAIRS: Readonly<Record<string, readonly [part: string, words: (all: number, part: number) => string]>> = {
  "skills.runs": ["skills.runs_ok", (count, ok) => t("stats.alone.runs", { count, ok })],
  "repairs.done": ["repairs.fixed", (count, fixed) => t("stats.alone.repairs", { count, fixed })],
}

const FAMILIES: Readonly<Record<string, (rest: string, count: number) => readonly [GroupId, string] | undefined>> = {
  "section.": (id) => {
    const key = `shell.section.${id}`
    return has(key) ? ["opened", t(key)] : undefined
  },
  "setup.step.": (id) => {
    const key = `setup.step.${id}`
    return has(key) ? ["setup", t("stats.step.answered", { step: t(key) })] : undefined
  },
  "fail.phone.": (code) => {
    const key = FAULTS[code]
    return key && ["phone", t("stats.phone.down", { reason: t(key) })]
  },
  "fail.agent.": (code) => {
    const key = AGENT_FAULTS[code]
    return key && ["agents", t("stats.agent.failed", { reason: t(key) })]
  },
  "agent.tokens.": (id, count) => [
    "agents",
    t("stats.agent.tokens", { name: agentName(id), count: shortCount(count) }),
  ],
}

const WIDTHS = { "panel.wide": "stats.window.wide", "panel.small": "stats.window.small" } as const

function inWords(key: string, value: number, all: Numbers): readonly [GroupId, string] | undefined {
  const flag = FLAGS[key]
  if (flag && value === 1) return [flag[0], t(flag[1])]
  const count = COUNTS[key]
  if (count) return [count[0], count[1](value)]
  const pair = PAIRS[key]
  if (pair) return ["alone", pair[1](value, all[pair[0]] ?? 0)]
  for (const [prefix, say] of Object.entries(FAMILIES))
    if (key.startsWith(prefix)) return say(key.slice(prefix.length), value)
  return undefined
}

const list = (items: string[]) => new Intl.ListFormat(locale, { type: "conjunction" }).format(items)

function opened(sections: string[], all: Numbers): string[] {
  const widths = Object.entries(WIDTHS).flatMap(([key, word]) => (all[key] ? [t(word)] : []))
  const where = widths.length > 0 ? [list(widths)] : []
  return sections.length > 0 || where.length > 0 ? [[...sections, ...where].join(", ")] : []
}

function dayWords(v: unknown): DayWords {
  const day = record(v)
  const all: Numbers = { ...numbers(day.counters), ...numbers(day.gauges) }
  const lines = new Map<GroupId, string[]>(GROUPS.map((g) => [g, []]))
  const sections: string[] = []
  const said = new Set<string>(Object.keys(WIDTHS))
  for (const [whole, [part]] of Object.entries(PAIRS)) if (whole in all) said.add(part)
  for (const [key, value] of Object.entries(all)) {
    if (said.has(key)) continue
    const [group, line] = inWords(key, value, all) ?? ["other" as const, t("stats.other.value", { key, value })]
    if (key.startsWith("section.") && group === "opened") sections.push(line)
    else lines.get(group)?.push(line)
  }
  lines.get("opened")?.unshift(...opened(sections, all))
  for (const [name, count] of Object.entries(numbers(day.models)))
    lines.get("agents")?.push(
      t("stats.agent.model", {
        name: name === "other" ? t("stats.agent.otherName") : name,
        count: shortCount(count),
      }),
    )
  return {
    date: text(day.date),
    groups: GROUPS.flatMap((group) => {
      const of = lines.get(group) ?? []
      return of.length > 0 ? [{ group, lines: of }] : []
    }),
  }
}

function serverWords(batch: Record<string, unknown>): string[] {
  const server = record(batch.server)
  const kind = `stats.server.kind.${text(server.kind)}`
  const apps = Array.isArray(server.apps) ? server.apps.map(text).filter(Boolean) : []
  return [
    t("stats.server.version", { version: text(server.version), arch: text(server.arch) }),
    has(kind) ? t(kind) : text(server.kind),
    ...(apps.length > 0
      ? [
          t("stats.server.apps", {
            apps: list(apps.map((a) => (a === "other" ? t("stats.server.otherApps") : humanize(a)))),
          }),
        ]
      : []),
    t("stats.server.instance", { name: text(batch.instance), number: text(batch.seq) }),
  ].filter(Boolean)
}

/** A batch in words. A number this panel has no words for is shown under its own name, so nothing that left is hidden. */
export function batchWords(body: string): BatchWords | undefined {
  let batch: Record<string, unknown>
  try {
    batch = record(JSON.parse(body))
  } catch {
    return undefined
  }
  if (!Array.isArray(batch.days) || !batch.server) return undefined
  return { server: serverWords(batch), days: batch.days.map(dayWords) }
}

const day = new Intl.DateTimeFormat(locale, { day: "numeric", month: "long", timeZone: "UTC" })

export function dayText(date: string): string {
  const at = Date.parse(`${date}T00:00:00Z`)
  return Number.isFinite(at) ? day.format(at) : date
}

export const EXAMPLE = JSON.stringify({
  v: 2,
  instance: "in_5kq2w8c9x3m1t7ba",
  seq: 1,
  server: { version: "0.7.0", arch: "amd64", kind: "server", apps: ["immich", "other"] },
  days: [
    {
      date: "2026-12-29",
      counters: {
        "agent.day": 1,
        "agent.tokens.claude": 420000,
        "backups.away": 1,
        "backups.made": 1,
        "chats.started": 5,
        "inbox.app_notes": 1,
        "panel.wide": 1,
        "phone.ready_minutes": 1380,
        "phone.updates": 1,
        "phone.watch_minutes": 40,
        "section.home": 1,
        "section.phone": 1,
        "section.tasks": 1,
        "section.usage": 1,
        "skills.runs": 14,
        "skills.runs_ok": 13,
        "tasks.runs": 10,
      },
      models: { "claude-opus-5-6": 400000, other: 20000 },
      gauges: { "machines.count": 1, "phone.apps": 35, "server_apps.count": 3, "skills.count": 5 },
    },
  ],
})

export const NEVER = [
  "texts",
  "people",
  "places",
  "secrets",
  "apps",
  "models",
  "times",
  "internet",
  "errors",
  "access",
  "security",
  "others",
] as const
