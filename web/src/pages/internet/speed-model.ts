import type { Throughput } from "../../api/api.gen"
import { t } from "../../i18n"

export function mbps(bps: number): number {
  if (!Number.isFinite(bps) || bps <= 0) return 0
  const v = bps / 1_000_000
  return v >= 10 ? Math.round(v) : Math.round(v * 10) / 10
}

export function speedText(bps: number | undefined): string {
  if (bps === undefined || !Number.isFinite(bps) || bps <= 0) return "—"
  return t("overview.server.speed", { value: mbps(bps) })
}

export interface SpeedRows {
  received: string
  sent: string
}

export function speedRows(result: Throughput | undefined): SpeedRows {
  return { received: speedText(result?.downloadBps), sent: speedText(result?.uploadBps) }
}
