import type { Status } from "@popcan/ui"
import type { SystemMachine, SystemUpdate } from "../../api/api.gen"
import { t, type MessageKey } from "../../i18n"
import { listed } from "../machines/model"
import { saidWhen } from "./said"

export type UpdateAct = "install" | "restart" | "quiet" | "not" | "look"

export interface UpdateHead {
  /** work: something goes on. bad: it wants the owner before anything smaller. plain: it can wait */
  weight: "work" | "bad" | "plain"
  status: Status
  title: string
  text?: string
  acts: readonly UpdateAct[]
  /** The command of the setup goes with it */
  setup?: true
  /** The first act is a second try */
  again?: boolean
}

const MINUTE = 60_000
const LONG_MS = 10 * MINUTE
const BLIND_SECONDS = 3 * 86_400

const WHY: Record<string, MessageKey> = {
  offline: "settings.system.updates.why.offline",
  unwell: "settings.system.updates.why.unwell",
  "disk-full": "settings.system.updates.why.diskFull",
  "boot-full": "settings.system.updates.why.bootFull",
  "no-kernel": "settings.system.updates.why.noKernel",
  failed: "settings.system.updates.why.failed",
  "went-back": "settings.system.updates.why.wentBack",
  "cut-off": "settings.system.updates.why.cutOff",
  "no-way-back": "settings.system.updates.why.noWayBack",
  lost: "settings.system.updates.why.lost",
}

export const UPDATE_ERRORS: Readonly<Record<string, MessageKey>> = {
  unavailable: "settings.system.updates.error.unavailable",
  away: "settings.system.updates.error.away",
  doing: "settings.system.updates.error.doing",
  busy: "settings.system.updates.error.busy",
  used: "settings.system.updates.error.used",
  nothing: "settings.system.updates.error.nothing",
  "service-time": "settings.system.updates.error.serviceTime",
}

const BUSY = {
  backup: "settings.system.updates.busy.backup",
  phone: "settings.system.updates.busy.phone",
  move: "settings.system.updates.busy.move",
  apps: "settings.system.updates.busy.apps",
  disks: "settings.system.updates.busy.disks",
  "phone-in-use": "settings.system.updates.busy.phoneInUse",
  call: "settings.system.updates.busy.call",
  chats: "settings.system.updates.busy.chats",
  runs: "settings.system.updates.busy.runs",
} as const

const HARD: ReadonlySet<string> = new Set(["backup", "phone", "move", "apps", "disks"])

/** What has to end before a restart, and what a restart would cut off. */
export function inTheWay(m: SystemMachine): { hard: string; used: string } {
  const names = (hard: boolean) => listed(m.busy.filter((b) => HARD.has(b) === hard).map((b) => t(BUSY[b])))
  return { hard: names(true), used: names(false) }
}

const kernelWaits = (m: SystemMachine) => m.restart === "kernel" || m.updates.some((u) => u.kernel)
const smallWait = (m: SystemMachine) => m.updates.some((u) => !u.kernel)

/** How many things the owner is told about beside the server's name. */
export const waitingCount = (m: SystemMachine | undefined): number =>
  !m || m.state !== "works" ? 0 : m.updates.length || (m.restart || m.setup ? 1 : 0)

const RESTART = ["restart", "quiet"] as const

function missed(m: SystemMachine): UpdateHead | undefined {
  const last = m.last
  const why = last?.code && Object.hasOwn(WHY, last.code) ? WHY[last.code] : undefined
  if (!last || last.do === "look" || !why) return undefined
  const noWay = last.code === "no-way-back"
  const pending = last.do === "restart" ? kernelWaits(m) || m.restart !== undefined : smallWait(m)
  if (!pending && !noWay) return undefined
  return {
    weight: "bad",
    status: noWay ? "error" : "warn",
    title: t(
      last.code === "went-back"
        ? "settings.system.updates.back.title"
        : last.do === "restart"
          ? "settings.system.updates.refusedRestart.title"
          : "settings.system.updates.refused.title",
    ),
    text: t(why),
    acts: !pending ? [] : last.do === "restart" ? RESTART : ["install"],
    again: true,
  }
}

const DOING = {
  look: ["settings.system.updates.looking.title", "settings.system.updates.looking.text"],
  update: ["settings.system.updates.updating.title", "settings.system.updates.updating.text"],
  restart: ["settings.system.updates.restarting.title", "settings.system.updates.restarting.text"],
  settle: ["settings.system.updates.settling.title", "settings.system.updates.settling.text"],
} as const

/** What a server says first about its updates; nothing when all is well or when it cannot be known. goneMs is how long nobody answered. */
export function updateHead(m: SystemMachine, now: number, goneMs = 0): UpdateHead | undefined {
  if (m.state === "unknown") return undefined
  if (m.doing) {
    if (goneMs >= LONG_MS && m.doing !== "look")
      return {
        weight: "work",
        status: "warn",
        title: t("settings.system.updates.long.title"),
        text: t("settings.system.updates.long.text", { minutes: Math.floor(goneMs / MINUTE) }),
        acts: [],
      }
    const [title, text] = DOING[m.doing]
    return { weight: "work", status: "busy", title: t(title), text: t(text), acts: [] }
  }
  if (m.state === "away") return undefined
  if (m.quiet)
    return {
      weight: "work",
      status: "busy",
      title: t("settings.system.updates.waits.title"),
      text: t("settings.system.updates.waits.text"),
      acts: ["not", "restart"],
    }
  const failed = missed(m)
  if (failed) return failed
  const small = smallWait(m)
  const kernel = kernelWaits(m)
  const more = t(kernel ? "settings.system.updates.ready.more" : "settings.system.updates.ready.text")
  if (m.holes > 0)
    return {
      weight: "bad",
      status: "error",
      title: t("settings.system.updates.hole.title", { count: m.holes }),
      text: small ? more : t("settings.system.updates.kernelReady.text"),
      acts: small ? ["install"] : RESTART,
    }
  if (m.setup)
    return {
      weight: "bad",
      status: "warn",
      title: t("settings.system.updates.setup.title"),
      text: t(`settings.system.updates.setup.${m.setup}`),
      acts: m.setup === "settings" ? RESTART : [],
      setup: true,
    }
  if (m.failedAt && now / 1000 - m.checkedAt > BLIND_SECONDS)
    return {
      weight: "bad",
      status: "warn",
      title: t("settings.system.updates.blind.title"),
      text: m.checkedAt
        ? t("settings.system.updates.blind.text", { when: saidWhen(m.checkedAt, now) })
        : t("settings.system.updates.blind.never"),
      acts: ["look"],
    }
  if (small)
    return {
      weight: "plain",
      status: "warn",
      title: t("settings.system.updates.ready.title"),
      text: more,
      acts: ["install"],
    }
  if (kernel)
    return {
      weight: "plain",
      status: "warn",
      title: t("settings.system.updates.kernelReady.title"),
      text: t("settings.system.updates.kernelReady.text"),
      acts: RESTART,
    }
  if (m.restart)
    return {
      weight: "plain",
      status: "warn",
      title: t("settings.system.updates.restartDue.title"),
      text: t("settings.system.updates.restartDue.text"),
      acts: RESTART,
    }
  return undefined
}

export function updateHint(u: SystemUpdate): string {
  return [
    t("settings.system.updates.change", { from: u.from, to: u.to }),
    ...(u.kernel ? [t("settings.system.updates.withRestart")] : []),
    ...(u.holes.length > 0
      ? [t("settings.system.updates.closes", { count: u.holes.length, names: listed(u.holes) })]
      : []),
  ].join(", ")
}
