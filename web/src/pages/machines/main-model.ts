import type {
  MachineMainBefore,
  MachineMainChange,
  MachineMainFinding,
  MachineMainMove,
  MachineMainTaking,
  MachineMainTarget,
  MachineProblem,
} from "../../api/api.gen"
import { type MessageKey, t } from "../../i18n"
import { isName, panelAt } from "../../lib/aside"
import { bytes } from "../../lib/format"
import { problemText } from "./model"
import type { Phase } from "./progress"

const DAY = 86_400

const STANDS: ReadonlySet<string> = new Set(["freeze", "last", "switch", "begin"])
const STOPPABLE: ReadonlySet<string> = new Set(["check", "prepare", "warm"])

export const mainMoves = (job: MachineMainMove | undefined): job is MachineMainMove & { status: "running" } =>
  job?.status === "running"

/** The server takes the order only while Popcan runs here, and a code means that the move is being undone already. */
export const canStopMain = (job: MachineMainMove): boolean =>
  !job.stopping && job.code === "" && STOPPABLE.has(job.step)

export const workText = (step: string): string =>
  t(
    STANDS.has(step)
      ? "machines.main.workingOff"
      : step === "follow"
        ? "machines.main.workingNew"
        : "machines.main.workingOn",
  )

export const mainPhases = (to: string): Phase[] => [
  { label: t("machines.main.phase.ready", { name: to }), steps: ["check", "prepare"] },
  { label: t("machines.main.phase.warm"), steps: ["warm"], counts: true },
  { label: t("machines.main.phase.off"), steps: ["freeze", "last"], counts: true },
  { label: t("machines.main.phase.start", { name: to }), steps: ["switch", "begin"] },
  { label: t("machines.main.phase.follow"), steps: ["follow"] },
]

const WHY: Readonly<Record<string, MessageKey>> = {
  address: "machines.main.why.address",
  away: "machines.phone.move.why.away",
  busy: "machines.main.why.busy",
  copying: "machines.error.copying",
  data: "machines.main.why.data",
  differs: "machines.phone.move.why.differs",
  disk: "machines.phone.move.why.disk",
  "disk-full": "machines.phone.move.why.disk",
  image: "machines.main.why.image",
  interrupted: "machines.phone.move.why.interrupted",
  late: "machines.phone.move.why.line",
  line: "machines.phone.move.why.line",
  "not-built": "machines.phone.move.why.notBuilt",
  root: "machines.main.why.root",
  shelf: "machines.main.why.shelf",
  state: "machines.main.why.state",
  stopped: "machines.phone.move.why.stopped",
}

export const mainWhy = (code: string): string =>
  t(Object.hasOwn(WHY, code) ? WHY[code]! : "machines.phone.move.why.other")

/** The last move is said for a day when it did not end where it should. */
export const notMovedLately = (job: MachineMainMove | undefined, now: number): job is MachineMainMove =>
  (job?.status === "failed" || job?.status === "back") && now / 1000 - job.ended < DAY

/** The server before is still looked after, so there is no other move than the one back. */
export const staysBefore = (b: Pick<MachineMainBefore, "keeps" | "back" | "heard" | "clearAt">): boolean =>
  b.keeps || (b.back && (!b.heard || b.clearAt > 0))

const OWN: ReadonlySet<string> = new Set(["memory", "disk", "line"])
const KNOWN: ReadonlySet<string> = new Set(["away", "outdated", "leaving"])

/** What speaks against a server for Popcan itself. The words of the phone's page are about the phone. */
export function mainProblem(p: Omit<MachineProblem, "code"> & { code: string }): string {
  if (p.code === "root" || p.code === "image" || p.code === "copying") return t(`machines.main.problem.${p.code}`)
  if (KNOWN.has(p.code)) return problemText(p as MachineProblem)
  if (!OWN.has(p.code)) return t("machines.main.problem.other")
  if (p.code === "line") return t("machines.main.problem.line")
  const code = p.code as "memory" | "disk"
  return p.need && p.have !== undefined
    ? t(`machines.main.problem.${code}`, { need: bytes(p.need), have: bytes(p.have) })
    : t(`machines.main.problem.${code}Short`)
}

const hostOf = (address: string): string => {
  try {
    return new URL(address).host
  } catch {
    return address
  }
}

export interface AddressAfter {
  text: string
  /** Nothing that hangs on the name of the panel breaks */
  same: boolean
  /** The name the owner has to lead to the new server */
  point?: string
}

/** An address with a name keeps all that hangs on it, and only the owner can lead that name to the new server. */
export function addressAfter(
  target: Pick<MachineMainTarget, "panel" | "same">,
  here: string,
  changes: readonly MachineMainChange[] = [],
): AddressAfter {
  const { panel, same } = target
  if (same)
    return {
      text: t("machines.main.address.same", { address: hostOf(panel || here) }),
      same: true,
    }
  const [from, to] = [panelAt(here), panelAt(panel)]
  const named = changes.some((c) => c.thing === "sign-ins" && c.fate === "goes")
  if (from && isName(from.hostname) && (to ? to.host === from.host || (named && !isName(to.hostname)) : named))
    return {
      text: t("machines.main.address.point", { address: from.host }),
      same: true,
      point: from.host,
    }
  if (panel === "") return { text: t("machines.phone.move.unknown"), same: false }
  return { text: hostOf(panel), same: false }
}

type Thing = MachineMainChange["thing"]

/** These hang on the place of the server, all others on its name. */
const PLACE: ReadonlySet<Thing> = new Set<Thing>(["calls", "backups", "agents"])

/** What the owner has to do after a move, in the order of the server. */
export const toDo = (changes: readonly MachineMainChange[], same: boolean): Thing[] =>
  changes.filter((c) => c.fate !== "goes" && (!same || PLACE.has(c.thing))).map((c) => c.thing)

export const thingKey = (thing: Thing) => (thing === "sign-ins" ? "signIns" : thing)

/** After the others were left only the phone still waits for the owner here. */
export const openFindings = (taking: Pick<MachineMainTaking, "things" | "state">): MachineMainFinding[] =>
  taking.things.filter(
    (f) =>
      f.fate !== "known" &&
      f.fate !== "older" &&
      !isMissingApp(f) &&
      (taking.state !== "left" || (f.kind === "phone" && f.fate === "missing")),
  )

const isMissingApp = (f: MachineMainFinding) => f.kind === "app" && f.fate === "missing"

export const missingApps = (taking: Pick<MachineMainTaking, "things">): MachineMainFinding[] =>
  taking.things.filter(isMissingApp)

/** What an app left behind on another server, which the owner can choose also after its copy is back. */
export const otherOne = (
  taking: Pick<MachineMainTaking, "things">,
  f: MachineMainFinding,
): MachineMainFinding | undefined =>
  f.answer === "leave" || f.back === "comes"
    ? undefined
    : taking.things.find((o) => o.fate === "older" && o.kind === f.kind && o.id === f.id)

/** The apps that one order brings back. */
export const appsToBring = (apps: readonly MachineMainFinding[]): MachineMainFinding[] =>
  apps.filter((f) => f.copy !== "none" && ((!f.answer && f.back === "" && f.code !== "asks") || f.back === "failed"))

/** Popcan is taken over, and none of the other servers has come yet. */
export const takingWaits = (taking: Pick<MachineMainTaking, "state" | "machines">): boolean =>
  taking.state === "takes" && !taking.machines.some((m) => m.state === "taken")

export const findingName = (f: Pick<MachineMainFinding, "kind" | "title">): string =>
  f.title || t(f.kind === "phone" ? "machines.one.runs.phone" : "machines.take.app")
