import type { Setting, Throughput } from "../../api/api.gen"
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

export const speedServerKeys = ["network.speedTestDownload", "network.speedTestUpload"] as const

export type SpeedServerKey = (typeof speedServerKeys)[number]

export interface SpeedServerSetting {
  key: SpeedServerKey
  setting: Setting
}

export function speedServerSettings(list: readonly Setting[] | undefined): SpeedServerSetting[] {
  return speedServerKeys.flatMap((key) => {
    const setting = list?.find((s) => s.key === key)
    return setting ? [{ key, setting }] : []
  })
}
