import type { StorageSegment, StorageTone } from "@popcan/ui"
import type { DiskBreakdown, DiskPart, StoragePart } from "../api/api.gen"
import { t, type MessageKey } from "../i18n"
import { bytes } from "./format"

type PartId = Exclude<DiskPart["id"], "popcan"> | "backups" | "calls" | "files" | "logs" | "rest"

const COPIES = "/phone/copies"
const STORAGE = "/settings/system/storage"

const parts: Record<PartId, { label: MessageKey; tone: StorageTone; href?: string }> = {
  phone: { label: "apps.phone.space.part.phone", tone: "chart-1" },
  snapshots: { label: "apps.phone.space.part.snapshots", tone: "chart-2", href: COPIES },
  phones: { label: "apps.phone.space.part.phones", tone: "muted" },
  backups: { label: "apps.phone.space.part.backups", tone: "chart-3", href: "/backups" },
  calls: { label: "apps.phone.space.part.calls", tone: "chart-4", href: STORAGE },
  files: { label: "apps.phone.space.part.files", tone: "chart-5", href: STORAGE },
  logs: { label: "apps.phone.space.part.logs", tone: "muted", href: STORAGE },
  rest: { label: "apps.phone.space.part.rest", tone: "muted", href: STORAGE },
  images: { label: "apps.phone.space.part.images", tone: "muted" },
  system: { label: "apps.phone.space.part.system", tone: "muted" },
}

/** What Popcan's own data is made of, as its storage page counts it. */
const OWN: readonly [PartId, readonly string[]][] = [
  ["backups", ["backups"]],
  ["calls", ["calls"]],
  ["files", ["skills", "agentdata", "artifacts", "files"]],
  ["logs", ["traces", "logs"]],
]

const roles: Record<DiskBreakdown["images"][number]["role"], MessageKey> = {
  device: "apps.phone.space.image.device",
  server: "apps.phone.space.image.server",
  agents: "apps.phone.space.image.agents",
}

function detail(id: PartId, b: DiskBreakdown): string | undefined {
  switch (id) {
    case "phone":
      return t("apps.phone.space.part.phoneText")
    case "phones":
      return b.otherPhones > 0 ? t("apps.phone.space.part.phonesText", { count: b.otherPhones }) : undefined
    case "images": {
      const shown = b.images.filter((i) => i.bytes > 0)
      return shown.length > 0 ? shown.map((i) => t(roles[i.role], { size: bytes(i.bytes) })).join(" · ") : undefined
    }
    case "system":
      return t("apps.phone.space.part.systemText")
    default:
      return undefined
  }
}

export function showsBreakdown(b: DiskBreakdown | undefined): b is DiskBreakdown {
  return b !== undefined && b.available && b.total > 0 && b.parts.length > 0
}

export interface DiskRow extends StorageSegment {
  tone: StorageTone
  href?: string
}

function split(popcan: number, usage: readonly StoragePart[]): { id: PartId; bytes: number }[] {
  let left = popcan
  const known = OWN.map(([id, of]) => {
    const size = Math.min(
      left,
      usage.reduce((n, p) => (of.includes(p.id) ? n + Math.max(0, p.bytes) : n), 0),
    )
    left -= size
    return { id, bytes: size }
  })
  return [...known, { id: "rest" as const, bytes: left }].filter((p) => p.bytes > 0)
}

/** The parts of the disk, with Popcan's own data told apart when its storage is known. */
export function diskRows(b: DiskBreakdown, usage: readonly StoragePart[] = []): DiskRow[] {
  return b.parts
    .flatMap(({ id, bytes: size }) => {
      const bytesOf = Math.max(0, size)
      return id === "popcan" ? split(bytesOf, usage) : [{ id, bytes: bytesOf }]
    })
    .map((p) => ({
      id: p.id,
      label: t(parts[p.id].label),
      bytes: p.bytes,
      detail: detail(p.id, b),
      tone: parts[p.id].tone,
      href: parts[p.id].href,
    }))
}
