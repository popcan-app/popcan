import { useState } from "react"
import { t } from "../../i18n"
import type { Settings } from "../../lib/settings"
import { Ask, Flip } from "../settings/quiet"
import { tried } from "./bits"

export const ENABLED = "serverapps.enabled"

/** The switch of all apps on the server. What it means is said once, here, before the first one. */
export function ServerAppsFlip({ s }: { s: Settings }) {
  const [asking, setAsking] = useState(false)
  const on = s.get(ENABLED) === "true"
  const turn = () => {
    setAsking(false)
    void tried(() => s.put(ENABLED, on ? "false" : "true"))
  }
  return (
    <>
      <Flip
        label={t("serverapps.switch.label")}
        hint={t("serverapps.switch.hint")}
        checked={on}
        disabled={!s.ready}
        onChange={() => setAsking(true)}
      />
      <Ask
        open={asking}
        onClose={() => setAsking(false)}
        tone="primary"
        title={t(on ? "serverapps.switch.offTitle" : "serverapps.switch.onTitle")}
        description={
          <span className="block text-base text-foreground">
            {t(on ? "serverapps.switch.offText" : "serverapps.switch.onText")}
          </span>
        }
        confirm={t(on ? "serverapps.switch.offConfirm" : "serverapps.switch.onConfirm")}
        onConfirm={turn}
      />
    </>
  )
}
