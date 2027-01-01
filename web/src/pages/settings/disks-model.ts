import type { Status } from "@popcan/ui"
import type {
  Disk,
  DiskDrive,
  DiskEraseInput,
  DiskList,
  DiskOrder,
  DiskReason,
  DiskServer,
  DiskThing,
} from "../../api/api.gen"
import { t, type MessageKey } from "../../i18n"
import { listed } from "../machines/model"
import { serverAppPath } from "../server-apps/paths"
import { storagePath } from "../storage/paths"
import { settingsPath } from "./map"
import { saidWhen } from "./said"

export type Use = "backups" | "large" | "none"

const DAY = 86_400

export const DISK_ERRORS: Readonly<Record<string, MessageKey>> = {
  unavailable: "disks.error.unavailable",
  away: "disks.error.away",
  "not-ready": "disks.error.notReady",
  doing: "disks.error.doing",
  working: "disks.why.working",
  "used-by": "disks.error.usedBy",
  unclear: "disks.error.unclear",
  name: "disks.error.name",
  changed: "disks.why.changed",
  used: "disks.why.used",
  double: "disks.why.double",
  typed: "disks.error.typed",
  "not-built": "disks.error.notBuilt",
}

const ENDED: Readonly<Record<Exclude<NonNullable<DiskOrder["code"]>, "ok">, MessageKey>> = {
  changed: "disks.why.changed",
  used: "disks.why.used",
  double: "disks.why.double",
  busy: "disks.why.busy",
  working: "disks.why.working",
  away: "disks.why.away",
  broken: "disks.why.broken",
  older: "disks.why.older",
  foreign: "disks.why.foreign",
  unreadable: "disks.why.unreadable",
  old: "disks.why.old",
  "cut-off": "disks.why.cutOff",
  failed: "disks.why.failed",
  lost: "disks.why.lost",
}

/** A size as it stands on the box of a disk, where a TB has 1,000 GB. The server writes what has to be typed the same way. */
export function diskSize(n: number): string {
  const gb = n / 1e9
  if (gb > 0 && gb < 0.995) return `${Math.max(1, Math.round(n / 1e6))} MB`
  return Math.round(gb) >= 1000 ? `${Math.round(n / 1e10) / 100} TB` : `${Math.round(gb)} GB`
}

export const diskKey = (s: Pick<DiskServer, "machine">, d: Pick<Disk, "id">) => d.id || `main:${s.machine}`

export const diskPath = (key: string) => `${settingsPath("system/disk")}/${encodeURIComponent(key)}`

export const drivePath = (d: Pick<DiskDrive, "print">) =>
  d.print ? `${settingsPath("system/drive")}/${d.print}` : undefined

export const placePath = (disk: string) => `/backups?disk=${encodeURIComponent(disk)}`

export function diskName(d: Pick<Disk, "main" | "name">, s: Pick<DiskServer, "name">, several: boolean): string {
  if (!d.main) return d.name
  return several && s.name ? t("disks.main.of", { server: s.name }) : t("disks.main.name")
}

export const isSeveral = (all: DiskList) => all.servers.length > 1

const KIND = (d: DiskDrive): MessageKey =>
  d.bus === "virtio" ? "disks.drive.virtual" : d.turning ? "disks.drive.turning" : "disks.drive.ssd"

export const driveKind = (d: DiskDrive) => t(KIND(d))

export const driveModel = (d: DiskDrive) => [d.maker, d.model].filter(Boolean).join(" ")

/** A drive nobody named yet, as somebody would describe it. */
export const driveName = (d: DiskDrive) =>
  [driveModel(d) || t(d.bus === "virtio" ? "disks.drive.virtual" : "disks.drive.nameless"), diskSize(d.size)].join(", ")

/** What tells this drive from others of its kind. */
export const driveMarks = (d: DiskDrive) =>
  [
    t(`disks.drive.bus.${d.bus}`),
    d.serial ? t("disks.drive.serial", { serial: d.serial }) : t("disks.drive.noSerial"),
  ].join(" · ")

const WINDOWS = new Set(["ntfs", "refs", "bitlocker"])
const CARD = new Set(["vfat", "exfat", "fat32"])
const MAC = new Set(["apfs", "hfs", "hfsplus"])
const LINUX = new Set(["ext2", "ext3", "ext4", "xfs", "btrfs", "f2fs", "zfs_member", "jfs", "reiserfs"])

export function typeName(type: string): string {
  if (WINDOWS.has(type)) return t("disks.contents.type.windows")
  if (CARD.has(type)) return t("disks.contents.type.card")
  if (MAC.has(type)) return t("disks.contents.type.mac")
  return t(LINUX.has(type) ? "disks.contents.type.linux" : "disks.contents.type.other")
}

const SMALL = 1e9

/** The parts of a drive somebody would know, the largest first, and how many are left. */
export function partsOf(d: DiskDrive): { known: string[]; rest: number } {
  const known = d.parts
    .filter((p) => p.type !== "" && (p.label !== "" || p.size >= SMALL || d.parts.length === 1))
    .toSorted((a, b) => b.size - a.size)
  return {
    known: known.map((p) => {
      const what = typeName(p.type)
      return t("disks.contents.part", {
        what: p.label ? t("disks.contents.named", { what, label: p.label }) : what,
        size: diskSize(p.size),
      })
    }),
    rest: d.parts.length - known.length,
  }
}

/** Popcan may still know what a disk had last, but only a connected one has a print. */
export const isConnected = (d: Pick<Disk, "drives">) => d.drives.some((x) => x.print !== undefined)

export const isUsed = (d: DiskDrive) => d.contents === "system" || d.contents === "other" || d.erase.refused === "used"

export const contentsName = (d: DiskDrive) =>
  t(
    isUsed(d)
      ? "disks.contents.used"
      : `disks.contents.${d.contents as Exclude<DiskDrive["contents"], "system" | "other">}`,
  )

export const popcanDisk = (d: DiskDrive) => d.parts.find((p) => p.disk)?.disk

export const shortName = (x: DiskThing) =>
  x.kind === "popcan" || x.kind === "phone" || x.kind === "backups" ? t(`disks.thing.${x.kind}`) : x.title

export const namesOn = (d: Pick<Disk, "things">) => listed([...new Set(d.things.map(shortName))])

export function thingPath(x: DiskThing): string | undefined {
  if (x.kind === "phone") return "/phone/space"
  if (x.kind === "backups") return "/backups"
  if (x.kind === "app" && x.id) return serverAppPath(x.id)
  if (x.kind === "storage" && x.id) return storagePath(x.id)
  return undefined
}

export function backupText(x: DiskThing, now: number): string | undefined {
  if (x.kind === "backups") return undefined
  const what = t(`disks.backup.${x.backup}`)
  if (x.backup === "none" || !x.backupAt) return what
  const when = saidWhen(x.backupAt, now)
  return x.backupOn ? t("disks.backup.on", { what, place: x.backupOn, when }) : t("disks.backup.at", { what, when })
}

export function reasonText(r: DiskReason): string {
  const what = t(`disks.reason.${r.what}`, { count: r.count ?? 0 })
  return r.more ? t("disks.reason.more", { what, more: r.more }) : what
}

export interface Said {
  /** What is worst is said first. 0 is nothing to tell. */
  weight: number
  status: Status
  title: string
  text: string
  /** The same in a few words, for a row */
  mark: string
}

type SaidKey =
  | "away"
  | "resting"
  | "closed"
  | "out"
  | "broken"
  | "readOnly"
  | "held"
  | "double"
  | "older"
  | "unknown"
  | "soon"
  | "full"
  | "stops"
  | "cable"
  | "fine"

/** What is to be said about one disk. */
export function diskSaid(d: Disk, name: string): Said {
  const say = (weight: number, status: Status, key: SaidKey, mark: MessageKey, text?: string): Said => ({
    weight,
    status,
    title: t(`disks.said.${key}.title`, { name }),
    text: text ?? t(`disks.said.${key}.text`, { name }),
    mark: t(mark),
  })
  switch (d.state) {
    case "here":
      break
    case "away":
      return d.comes
        ? say(0, "off", "resting", "disks.state.resting")
        : say(
            90,
            "error",
            "away",
            "disks.state.away",
            [
              t("disks.said.away.text"),
              ...(d.things.length > 0 ? [t("disks.said.away.waits", { names: namesOn(d) })] : []),
            ].join(" "),
          )
    case "closed":
      return isConnected(d)
        ? say(0, "ok", "closed", "disks.state.closed")
        : say(0, "off", d.comes ? "resting" : "out", d.comes ? "disks.state.resting" : "disks.state.out")
    case "broken":
      return say(100, "error", "broken", "disks.state.broken")
    case "read-only":
      return say(95, "error", "readOnly", "disks.state.readOnly")
    case "held":
      return say(92, "error", "held", "disks.state.held")
    case "double":
      return say(88, "error", "double", "disks.state.double")
    case "older":
      return say(87, "error", "older", "disks.state.older")
    default:
      return say(60, "warn", "unknown", "disks.state.unknown")
  }
  if (d.health === "soon")
    return say(85, "error", "soon", "disks.state.soon", t(d.main ? "disks.said.soon.main" : "disks.said.soon.text"))
  if (d.low === "full") return say(80, "error", "full", "disks.state.full")
  if (d.low === "stops") return say(75, "error", "stops", "disks.state.full")
  if (d.health === "cable") return say(70, "warn", "cable", "disks.state.cable")
  if (d.low === "almost")
    return {
      weight: 50,
      status: "warn",
      title: t("disks.said.almost.title", { name }),
      text: t("disks.said.almost.text", { free: diskSize(d.free), total: diskSize(d.size) }),
      mark: t("disks.state.almost"),
    }
  return d.health === "silent"
    ? say(0, "ok", "fine", "disks.state.silent", t("disks.said.fine.silent"))
    : say(0, "ok", "fine", "disks.state.fine")
}

/** A drive the owner can do something with. */
export const isOffer = (d: DiskDrive) => !isUsed(d) && d.print !== undefined

export interface HeadSaid {
  status: Status
  title: string
  text: string
  /** The page that says more */
  to?: string
  do?: MessageKey
}

/** The worst that is true of any disk now. */
function worstOf(all: DiskList, now: number): HeadSaid | undefined {
  const several = isSeveral(all)
  const said: (Said & { to?: string })[] = all.servers.flatMap((s) =>
    s.state === "works"
      ? s.disks.map((d) => Object.assign(diskSaid(d, diskName(d, s, several)), { to: diskPath(diskKey(s, d)) }))
      : [serverSaid(s, now)],
  )
  const [worst] = said.filter((x) => x.weight > 0).toSorted((a, b) => b.weight - a.weight)
  return worst && { ...worst, ...(worst.to && { do: "disks.list.show" }) }
}

function newOf(all: DiskList): HeadSaid | undefined {
  const fresh = all.servers.filter((s) => s.state === "works").flatMap((s) => s.new.filter(isOffer))
  return (
    fresh[0] && {
      status: "off",
      title: t("disks.new.title", { name: driveName(fresh[0]) }),
      text: t("disks.new.text"),
      to: drivePath(fresh[0]),
      do: "disks.new.see",
    }
  )
}

/** The one sentence about all disks. */
export function headOf(all: DiskList, now: number): HeadSaid | undefined {
  const [first] = all.servers
  const head = worstOf(all, now) ?? newOf(all)
  if (head || !first) return head
  if (isOnly(all))
    return {
      status: "ok",
      title: t(first.kind === "mac" ? "disks.one.titleMac" : "disks.one.title"),
      text: oneText(first),
      ...(first.kind === "mac" && { to: "/backups", do: "disks.backups" }),
    }
  const resting = all.servers.flatMap((s) => 
    s.disks
      .filter((d) => (d.state === "away" && d.comes) || (d.state === "closed" && !isConnected(d)))
      .map((d) => d.name),
  )
  return {
    status: "ok",
    title: t("disks.fine.title"),
    text: resting.length > 0 ? t("disks.fine.resting", { names: listed(resting) }) : t("disks.fine.text"),
  }
}

/** The same in a few words, for the row on the page of the system. */
export const shortHead = (all: DiskList, now: number): Pick<HeadSaid, "status" | "title"> | undefined =>
  worstOf(all, now) ??
  newOf(all) ??
  (all.servers.length > 0 ? { status: "ok", title: t("disks.fine.title") } : undefined)

/** One server with one disk and nothing new beside it. */
export const isOnly = (all: DiskList) =>
  all.servers.length === 1 && all.servers[0]?.disks.length === 1 && all.servers[0].new.length === 0

/** Why there is only one disk and what the owner can do about it. */
export const oneText = (s: Pick<DiskServer, "kind">) =>
  t(s.kind === "mac" ? "disks.one.mac" : s.kind === "server" ? "disks.one.server" : "disks.one.pc")

/** What is said about a server whose disks are not known now. */
export function serverSaid(s: DiskServer, now: number): Said {
  if (s.state === "away")
    return {
      weight: 65,
      status: "error",
      title: t("disks.server.away", { name: s.name }),
      text: t("disks.server.awayText", { when: saidWhen(s.at, now) }),
      mark: t("disks.state.oneServer"),
    }
  return {
    weight: 64,
    status: "warn",
    title: s.name ? t("disks.server.unknownOf", { name: s.name }) : t("disks.server.unknown"),
    text: t("disks.server.unknownText"),
    mark: t("disks.state.oneServer"),
  }
}

export const isGoing = (o: DiskOrder | undefined): o is DiskOrder => o !== undefined && o.code === undefined

export const isLively = (all: DiskList | undefined) =>
  all?.servers.some((s) => isGoing(s.order) || s.disks.some((d) => d.work)) ?? false

/** An order that did not work, told for a day. */
export function missed(o: DiskOrder | undefined, now: number): { title: string; text: string } | undefined {
  if (!o?.code || o.code === "ok" || now / 1000 - (o.endedAt ?? o.at) > DAY) return undefined
  return {
    title: t(`disks.failed.${o.do}`),
    text: t(Object.hasOwn(ENDED, o.code) ? ENDED[o.code] : "disks.why.failed"),
  }
}

const TRIED_IN_VAIN: ReadonlySet<DiskOrder["code"]> = new Set(["unreadable", "broken", "failed"])
const CLOSED_TO_US: ReadonlySet<DiskDrive["contents"]> = new Set(["unknown", "locked", "member", "unfinished"])

/** The last order of a server if it is about this drive. mine is the number of one given from this page. */
export const orderFor = (s: Pick<DiskServer, "order">, print: string, mine?: number): DiskOrder | undefined =>
  s.order && (s.order.drive?.print === print || s.order.number === mine) ? s.order : undefined

/** The last order of a server if it is about this disk. */
export const orderOn = (s: Pick<DiskServer, "order">, d: Disk, mine?: number): DiskOrder | undefined =>
  s.order?.disk === d.id ? s.order : d.drives.map((x) => orderFor(s, x.print ?? "", mine)).find((o) => o !== undefined)

/** A drive is erased only after the owner saw what is on it, or when Popcan cannot show it. */
export function mayErase(d: DiskDrive, s: Pick<DiskServer, "guest">, order: DiskOrder | undefined): boolean {
  if (d.erase.refused !== undefined || isUsed(d) || !d.print) return false
  if (d.contents === "empty" || CLOSED_TO_US.has(d.contents) || s.guest?.print === d.print) return true
  return order?.do === "guest" && TRIED_IN_VAIN.has(order.code)
}

/** What a new drive is suggested for. In place of another disk it is for the same. */
export function adviceOf(d: DiskDrive, disks: readonly Disk[]): { use: Use; instead?: Disk; given: boolean } {
  const instead = d.advice?.do === "replace" ? disks.find((x) => x.id === d.advice?.disk && !x.main) : undefined
  if (instead) return { use: instead.usedFor ?? "none", instead, given: instead.usedFor !== undefined }
  if (d.advice?.do === "backups" || d.advice?.do === "large") return { use: d.advice.do, given: true }
  return { use: "backups", given: false }
}

/** A name for a new disk that no other disk of this server has. */
export function freeName(use: Use, disks: readonly Pick<Disk, "name">[]): string {
  const taken = new Set(disks.map((d) => d.name.trim().toLowerCase()))
  const name = t(`disks.form.name.${use}`)
  let free = name
  for (let n = 2; taken.has(free.toLowerCase()); n++) free = t("disks.form.name.next", { name, number: n })
  return free
}

export const usedFor = (use: Use) => (use === "none" ? {} : { usedFor: use })

export const eraseInput = (
  s: Pick<DiskServer, "machine">,
  d: DiskDrive & { print: string },
  use: Use,
  name: string,
  typed: string,
): DiskEraseInput => ({
  ...(s.machine && { machine: s.machine }),
  print: d.print,
  expect: d.contents === "empty" ? "empty" : "files",
  name: name.trim(),
  ...usedFor(use),
  ...(d.erase.by && { typed: typed.trim() }),
})

/** Another computer may use a disk of a provider or of the network at the same time, which nobody can see from here. */
export const mayBeShared = (d: DiskDrive, s: Pick<DiskServer, "kind">) =>
  s.kind === "server" || d.bus === "other" || d.bus === "virtio"

export const canTakeOut = (d: Disk) => !d.main && ["here", "read-only", "unknown"].includes(d.state)

export const canForget = (d: Disk) => !d.main && ["away", "closed", "broken", "older", "double"].includes(d.state)
