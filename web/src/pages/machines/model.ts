import type { Status } from "@popcan/ui"
import type {
  Device,
  MachinePhonePlace,
  MachineProblem,
  MachineServer,
  MachineServerDetail,
  MachineUse,
} from "../../api/api.gen"
import { codeOf } from "../../api/problem"
import { locale, type MessageKey, t } from "../../i18n"
import type { Settings } from "../../lib/settings"
import { bytes } from "../../lib/format"
import { saidWhen } from "../settings/said"

export const MACHINES_KEY = "machines.enabled"
export const NAME_MAX = 40

/** Below this a line is slow for the picture of the phone, in bits per second. */
const SLOW_LINE = 10_000_000

export const machinesOn = (s: Pick<Settings, "get">): boolean => s.get(MACHINES_KEY) === "true"

export const listed = (names: readonly string[]): string =>
  new Intl.ListFormat(locale, { type: "conjunction" }).format(names)

export type Shown = MachineServer["state"] | "tight"
type Dot = Status

export const DOTS: Readonly<Record<Shown, Dot>> = {
  works: "ok",
  away: "error",
  outdated: "warn",
  updating: "busy",
  leaving: "busy",
  tight: "warn",
}

export const shownState = (m: Pick<MachineServer, "state" | "tight">): Shown =>
  m.state === "works" && m.tight.length > 0 ? "tight" : m.state

export interface Said {
  title: string
  text: string
  status?: Dot
}

export function listHead(list: readonly MachineServer[]): Said {
  const say = (state: "away" | "tight", status: Dot): Said | undefined => {
    const of = list.filter((m) => shownState(m) === state)
    const [first] = of
    if (!first) return undefined
    return {
      title: t(`machines.list.${state}.title`, { count: of.length, name: first.name }),
      text: t(`machines.list.${state}.text`),
      status,
    }
  }
  const one = list.length < 2 ? "one" : "all"
  return (
    say("away", "error") ??
    say("tight", "warn") ?? { title: t(`machines.list.${one}.title`), text: t(`machines.list.${one}.text`) }
  )
}

/** What is on a server, in words. Two apps are named, more are counted. */
export function runsText(m: Pick<MachineServer, "main" | "phone" | "apps" | "exit">): string {
  const { apps } = m
  const parts = [
    ...(m.main ? [t("machines.row.popcan")] : []),
    ...(m.phone ? [t("machines.row.phone")] : []),
    ...(apps.length > 2 || (apps.length > 0 && (m.main || m.phone))
      ? [t("machines.row.apps", { count: apps.length })]
      : apps.map((a) => a.title)),
  ]
  if (parts.length === 0) return t(m.exit ? "machines.row.exit" : "machines.row.empty")
  const text = listed(parts)
  return text.charAt(0).toUpperCase() + text.slice(1)
}

export function rowText(m: MachineServer, now: number): string {
  const second = () => {
    if (m.state === "away") return t("machines.row.seen", { when: saidWhen(m.seenAt, now) })
    if (m.state === "outdated") return t("machines.row.outdated")
    if (m.state === "leaving") return t("machines.row.leaving")
    if (m.tight.includes("memory")) return t("machines.row.memory")
    return m.tight.includes("disk") ? t("machines.row.disk") : undefined
  }
  const more = second()
  return more ? `${runsText(m)}. ${more}.` : runsText(m)
}

export function oneHead(m: MachineServer, now: number): Said {
  const { name } = m
  const when = saidWhen(m.seenAt, now)
  const say = (
    id: "works" | "slow" | "away" | "outdated" | "updating" | "leaving" | "memory" | "disk",
    status: Dot,
  ) => ({
    title: t(`machines.one.${id}.title`, { name }),
    text: t(`machines.one.${id}.text`, { when }),
    status,
  })
  if (m.state !== "works") return say(m.state, DOTS[m.state])
  if (m.tight.includes("memory")) return say("memory", "warn")
  if (m.tight.includes("disk")) return say("disk", "warn")
  if (m.main) return { title: t("machines.one.main.title"), text: t("machines.one.main.text"), status: "ok" }
  return m.way === "panel" ? say("slow", "warn") : say("works", "ok")
}

const sizes = (p: MachineProblem) =>
  p.need && p.have !== undefined ? { need: bytes(p.need), have: bytes(p.have) } : undefined

export function problemText(p: MachineProblem): string {
  if (p.code === "shared" || p.code === "connected") return t(`machines.problem.${p.code}`, { name: p.subject ?? "" })
  if (p.code !== "memory" && p.code !== "disk") return t(`machines.problem.${p.code}`)
  const known = sizes(p)
  return known ? t(`machines.problem.${p.code}`, known) : t(`machines.problem.${p.code}Short`)
}

export const hard = (problems: readonly MachineProblem[]): MachineProblem | undefined => problems.find((p) => p.hard)

export function checksHead(m: MachineServerDetail, now: number): Said {
  const when = m.checkedAt > 0 ? saidWhen(m.checkedAt, now) : undefined
  if (m.state === "away")
    return {
      title: t("machines.checks.away.title", { name: m.name }),
      text: when ? t("machines.checks.away.text", { when }) : t("machines.checks.none"),
      status: "error",
    }
  if (m.way === "panel")
    return { title: t("machines.checks.slow.title"), text: t("machines.checks.slow.text"), status: "warn" }
  const looked = when ? t("machines.checks.good.text", { when }) : t("machines.checks.never")
  const bad = m.checks.some((c) => c.status !== "ok")
  return {
    title: t(bad ? "machines.checks.bad.title" : when ? "machines.checks.good.title" : "machines.checks.title"),
    text: looked,
    status: bad ? "warn" : when ? "ok" : undefined,
  }
}

export const slowLine = (speed: number): boolean => speed > 0 && speed < SLOW_LINE

export const speedText = (speed: number): string =>
  t("machines.checks.speed.value", {
    speed: speed < SLOW_LINE ? Math.round(speed / 1e5) / 10 : Math.round(speed / 1e6),
  })

/** Apps of the phone that use the internet from a server. */
export const goingOut = (uses: readonly MachineUse[]): string[] => [
  ...new Set(uses.filter((u) => u.kind === "exit" || u.kind === "routed").map(usedName)),
]

export const usedName = (u: MachineUse): string => u.title || (u.kind === "phone" ? t("machines.one.runs.phone") : u.id)

/** What a move left behind. The server names an app by its id, and the phone as such. */
export const keptName = (u: MachineUse): string => u.title || (u.id === "phone" ? t("machines.one.runs.phone") : u.id)

/** What stands on a server and keeps it from being removed. */
export const standing = (uses: readonly MachineUse[]): MachineUse[] =>
  uses.filter((u) => u.kind === "phone" || u.kind === "app")

export const inUse = (m: Pick<MachineServer, "phone" | "apps">): boolean => m.phone || m.apps.length > 0

export const minutesLeft = (expiresAt: number, now: number): number =>
  Math.max(0, Math.ceil((expiresAt * 1000 - now) / 60_000))

const ERRORS: Readonly<Record<string, MessageKey>> = {
  off: "machines.error.off",
  main: "machines.error.main",
  used: "machines.error.used",
  full: "machines.error.full",
  address: "machines.error.address",
  phone: "machines.error.phone",
  exits: "machines.error.exits",
  busy: "machines.error.busy",
  fit: "machines.error.fit",
  state: "machines.error.state",
  copying: "machines.error.copying",
  outdated: "machines.error.outdated",
  away: "machines.error.away",
  name: "machines.error.name",
  "not-built": "machines.error.notBuilt",
  way: "machines.error.way",
  moving: "machines.error.moving",
  kept: "machines.error.kept",
  newer: "machines.error.newer",
  taken: "machines.error.taken",
  unfinished: "machines.error.unfinished",
  again: "machines.error.again",
  "main-moves": "machines.error.moves",
  taking: "machines.error.taking",
  later: "machines.error.later",
  store: "machines.error.store",
  word: "machines.error.word",
}

/** Runs something about a server and says a refusal in plain words. What else goes wrong stays as it is. */
export async function said<T>(run: () => Promise<T>, own: Readonly<Record<string, MessageKey>> = {}): Promise<T> {
  try {
    return await run()
  } catch (e) {
    const code = codeOf(e)
    const words = { ...ERRORS, ...own }
    if (code !== undefined && Object.hasOwn(words, code)) throw new Error(t(words[code]!), { cause: e })
    throw e
  }
}

/** What root runs on the server of Popcan for all an update does not bring. */
export const SETUP =
  "wget -qO- https://github.com/popcan-app/popcan/archive/refs/heads/main.tar.gz | tar -xz popcan-main/host && sh popcan-main/host/setup.sh"

/** What a fresh machine needs once before it can join. */
export const PREPARE = `${SETUP} --helper`

export type Away = NonNullable<Device["away"]>

/** Whether what was begun goes on once the server answers again. From another Popcan or another place it does not. */
export const comesBack = (a: Pick<Away, "code"> | undefined): boolean => a?.code === "line" || a?.code === "version"

export const awayTitle = (a: Pick<Away, "code">): string => t(`machines.phone.away.${a.code}.title`)

export const awayText = (a: Away, name: string | undefined, now: number): string =>
  t(`machines.phone.away.${a.code}.text`, {
    name: name ?? t("machines.phone.unnamed"),
    when: saidWhen(a.since, now),
  })

export const placeName = (p: MachinePhonePlace): string | undefined =>
  p.places.find((x) => x.machine === p.machine)?.name
