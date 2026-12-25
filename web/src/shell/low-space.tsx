import { NeedsYouItem } from "@popcan/ui"
import { HardDrive } from "lucide-react"
import type { Status } from "../api/api.gen"
import { t } from "../i18n"
import { bytes } from "../lib/format"
import { STORAGE_PATH } from "../pages/addresses"
import type { Go } from "./sidebar"

const disk = <HardDrive />

/** Says that the server's disk is nearly full; nothing while there is room. */
export function LowSpace({ status, go }: { status: Status | undefined; go: Go }) {
  if (!status?.lowSpace) return null
  return (
    <NeedsYouItem
      tone="warn"
      icon={disk}
      title={t("shell.lowSpace.title")}
      from={t("shell.lowSpace.text", { free: bytes(status.freeBytes), total: bytes(status.diskBytes) })}
      onClick={() => go(STORAGE_PATH)}
    />
  )
}
