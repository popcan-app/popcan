import { t } from "../i18n"

export type StageSaid = "connecting" | "live" | "reconnecting" | "asleep" | "waking" | "failed"

export function stageSaid(s: StageSaid): string {
  return t(`a11y.stage.${s}`)
}
