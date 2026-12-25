import { Button, Callout } from "@popcan/ui"
import { BellRing } from "lucide-react"
import { useEffect, useRef, useState } from "react"
import { t } from "../i18n"
import { freshAlerts, stillFlash, VIBRATION, visualAlertsOn, type Shown } from "../lib/alerts"
import { ringingCall } from "../lib/phone"
import { navigate } from "../lib/router"
import { phonePath } from "../pages/phone-view"
import { usePhone } from "./phone"
import { useShellStatus } from "./status"

const FLASH_MS = 3200

function alertText(a: Shown): string {
  switch (a.kind) {
    case "call":
      return a.title || a.app ? t("a11y.alerts.callFrom", { name: a.title || a.app || "" }) : t("a11y.alerts.call")
    case "alarm":
      return t("a11y.alerts.alarm", { app: a.app ?? "" })
  }
  return t("a11y.alerts.important", { app: a.app ?? "", title: a.title ?? "" })
}

function systemReduces(): boolean {
  return window.matchMedia("(prefers-reduced-motion: reduce)").matches
}

/** Visual alerts: a flash of the window's frame, a banner screen readers announce, and a vibration on a phone. */
export function AlertsLayer() {
  const status = useShellStatus().data
  const prefs = status?.prefs
  const on = visualAlertsOn(prefs)
  const phone = usePhone()
  const seen = useRef(new Set<string>())
  const looked = useRef(false)
  const [shown, setShown] = useState<Shown[]>([])
  const [flash, setFlash] = useState(0)
  const ringing = ringingCall(phone.snapshot.calls)
  useEffect(() => {
    if (!on || !status) return
    const fresh = freshAlerts(status.alerts, seen.current, !looked.current)
    looked.current = true
    if (ringing && !seen.current.has(`sip:${ringing.id}`)) {
      seen.current.add(`sip:${ringing.id}`)
      fresh.push({
        id: `sip:${ringing.id}`,
        kind: "call",
        title: ringing.name || ringing.number || t("callsp.anonymous"),
        phone: false,
      })
    }
    if (fresh.length === 0) return
    setShown((s) => [...s, ...fresh].slice(-3))
    setFlash(Date.now())
    if (window.matchMedia?.("(pointer: coarse)").matches) navigator.vibrate?.([...VIBRATION])
  }, [on, status, ringing])
  useEffect(() => {
    if (!flash) return () => undefined
    const id = setTimeout(() => setFlash(0), FLASH_MS)
    return () => clearTimeout(id)
  }, [flash])
  if (!on || shown.length === 0) return null
  const still = stillFlash(prefs, systemReduces())
  return (
    <>
      {flash ? (
        <div
          key={flash}
          data-slot="alert-frame"
          data-still={still ? "" : undefined}
          aria-hidden
          className="pointer-events-none fixed inset-0 z-[60] border-[10px] border-warn"
        />
      ) : null}
      <div className="fixed inset-x-0 top-3 z-[61] mx-auto grid w-[min(36rem,calc(100vw-2rem))] gap-2">
        {shown.map((a) => (
          <Callout
            key={a.id}
            role="alert"
            tone="warn"
            icon={<BellRing aria-hidden />}
            title={alertText(a)}
            actions={
              <span className="flex flex-wrap gap-2">
                {a.phone ? (
                  <Button
                    size="sm"
                    onClick={() => {
                      setShown((s) => s.filter((x) => x.id !== a.id))
                      navigate(phonePath("screen"))
                    }}
                  >
                    {t("a11y.alerts.open")}
                  </Button>
                ) : null}
                <Button size="sm" variant="flat" onClick={() => setShown((s) => s.filter((x) => x.id !== a.id))}>
                  {t("a11y.alerts.dismiss")}
                </Button>
              </span>
            }
          />
        ))}
      </div>
    </>
  )
}
