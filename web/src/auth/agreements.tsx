import { AuthLayout, Button, Callout, Switch } from "@popcan/ui"
import { useEffect, useState } from "react"
import { agreementsDecide, deviceGet, deviceStop, type AgreementOverview, type AgreementView } from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { useQuery } from "../lib/use-query"
import { asked, choices, decideError, isAgain, isStale, nameOfService, textOf } from "../pages/agreements-model"
import { AgreementWords } from "../pages/agreement-text"
import { ErrorLine, useAct } from "../pages/apps/parts"
import { deleteSession } from "../shell/session"
import { brand } from "./brand"

const PHONE_MS = 5_000
const AGAIN_MS = 15_000

function Service({
  view,
  on,
  disabled,
  onChange,
}: {
  view: AgreementView
  on: boolean
  disabled: boolean
  onChange: (on: boolean) => void
}) {
  const name = nameOfService(view.service)
  const text = textOf(view)
  return (
    <section className="grid min-w-0 gap-3 rounded-xl border border-border p-4">
      <div className="flex min-w-0 items-center justify-between gap-3">
        <h2 className="min-w-0 font-semibold">{name}</h2>
        <Switch aria-label={name} checked={on} disabled={disabled || !text} onCheckedChange={onChange} />
      </div>
      {text ? <AgreementWords text={text} /> : null}
    </section>
  )
}

/** Comes before the panel while a service waits for the owner's word. The phone can be stopped and the session ended here. */
export function AgreementsGate({ overview, onDone }: { overview: AgreementOverview; onDone: () => void }) {
  const list = asked(overview)
  const [off, setOff] = useState<ReadonlySet<AgreementView["service"]>>(new Set())
  const [error, setError] = useState<string>()
  const device = useQuery("device:gate", () => deviceGet(), PHONE_MS)
  const answer = useAct(onDone)
  const phone = useAct(device.reload)
  // Another tab may have answered meanwhile. A click here would take that answer back.
  useEffect(() => {
    const look = () => {
      if (!document.hidden) onDone()
    }
    const timer = setInterval(look, AGAIN_MS)
    document.addEventListener("visibilitychange", look)
    return () => {
      clearInterval(timer)
      document.removeEventListener("visibilitychange", look)
    }
  }, [onDone])
  const sent = choices(list, off)
  const again = isAgain(list)
  const state = device.data?.state
  const accept = () => {
    setError(undefined)
    answer.act("accept", () => agreementsDecide({ choices: sent }).catch((e: unknown) => setError(decideError(e))))
  }
  const turn = (service: AgreementView["service"]) => (on: boolean) => {
    const next = new Set(off)
    if (on) next.delete(service)
    else next.add(service)
    setOff(next)
  }
  return (
    <AuthLayout
      {...kitProps.authLayout}
      brand={brand}
      width="md"
      title={t(again ? "agreements.again.title" : "agreements.first.title")}
      description={t(again ? "agreements.again.text" : "agreements.first.text")}
      footer={
        <>
          {state === "running" || state === "starting" ? (
            <Button
              size="sm"
              variant="flat"
              loading={phone.busy !== undefined}
              onClick={() => phone.act("stop", () => deviceStop())}
            >
              {t("agreements.gate.phoneOff")}
            </Button>
          ) : null}
          <Button size="sm" variant="flat" onClick={() => void deleteSession()}>
            {t("commands.signOut")}
          </Button>
        </>
      }
    >
      {overview.leftover ? (
        <Callout tone="neutral" title={t("apps.phone.services.leftover")}>
          {t("apps.phone.services.leftoverText")}
        </Callout>
      ) : null}
      {list.map((v) => (
        <Service
          key={v.service}
          view={v}
          on={sent.some((c) => c.service === v.service && c.on)}
          disabled={answer.busy !== undefined}
          onChange={turn(v.service)}
        />
      ))}
      {state === "stopped" || state === "failed" ? (
        <p role="status" className="text-sm text-muted-foreground">
          {t("agreements.gate.phoneStopped")}
        </p>
      ) : null}
      <ErrorLine text={error ?? phone.error} />
      {isStale(list) ? (
        <Button variant="primary" size="lg" onClick={() => window.location.reload()}>
          {t("common.action.retry")}
        </Button>
      ) : (
        <Button variant="primary" size="lg" loading={answer.busy !== undefined} onClick={accept}>
          {t(sent.some((c) => c.on) ? "agreements.gate.accept" : "agreements.gate.continue")}
        </Button>
      )}
    </AuthLayout>
  )
}
