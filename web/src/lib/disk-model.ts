import type { StorageSegment, StorageTone } from "@popcan/ui"
import type { DiskBreakdown, DiskPart } from "../api/api.gen"
import { t, type MessageKey } from "../i18n"
import { bytes } from "./format"

const parts: Record<DiskPart["id"], { label: MessageKey; tone: StorageTone }> = {
  phone: { label: "apps.phone.space.part.phone", tone: "chart-1" },
  snapshots: { label: "apps.phone.space.part.snapshots", tone: "chart-2" },
  phones: { label: "apps.phone.space.part.phones", tone: "chart-3" },
  images: { label: "apps.phone.space.part.images", tone: "chart-4" },
  popcan: { label: "apps.phone.space.part.popcan", tone: "chart-5" },
  system: { label: "apps.phone.space.part.system", tone: "muted" },
}

const roles: Record<DiskBreakdown["images"][number]["role"], MessageKey> = {
  device: "apps.phone.space.image.device",
  server: "apps.phone.space.image.server",
  agents: "apps.phone.space.image.agents",
}

function detail(part: DiskPart, b: DiskBreakdown): string | undefined {
  switch (part.id) {
    case "phone":
      return t("apps.phone.space.part.phoneText")
    case "phones":
      return b.otherPhones > 0 ? t("apps.phone.space.part.phonesText", { count: b.otherPhones }) : undefined
    case "images": {
      const shown = b.images.filter((i) => i.bytes > 0)
      return shown.length > 0 ? shown.map((i) => t(roles[i.role], { size: bytes(i.bytes) })).join(" · ") : undefined
    }
    case "popcan":
      return t("apps.phone.space.part.popcanText")
    case "system":
      return t("apps.phone.space.part.systemText")
    default:
      return undefined
  }
}

export function showsBreakdown(b: DiskBreakdown | undefined): b is DiskBreakdown {
  return b !== undefined && b.available && b.total > 0 && b.parts.length > 0
}

export function diskSegments(b: DiskBreakdown): StorageSegment[] {
  return b.parts.map((part) => ({
    id: part.id,
    label: t(parts[part.id].label),
    bytes: Math.max(0, part.bytes),
    detail: detail(part, b),
    tone: parts[part.id].tone,
  }))
}

export function diskState(
  b: DiskBreakdown | undefined,
  loading: boolean,
  besideMeter: boolean,
): "loading" | "hidden" | "shown" {
  if (showsBreakdown(b)) return "shown"
  return loading && b === undefined && besideMeter ? "loading" : "hidden"
}
