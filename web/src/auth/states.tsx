import { Button } from "@popcan/ui"
import { useEffect, useRef, useState } from "react"
import { t } from "../i18n"
import { clock } from "../lib/format"
import { cameBack, type Restarting } from "../lib/restart"
import { useNow } from "../lib/use-now"
import { Actions, Big, ServerCommand, Entry, LOG_COMMAND, openLink, SETUP_COMMAND, Steps } from "./frame"

const RETRY_MS = 5_000
const LATE_MS = 180_000
const ASK_MS = 10_000

function TryNow({ busy, tried, onTry }: { busy: boolean; tried: boolean; onTry: () => void }) {
  return (
    <Actions>
      <Big variant="neutral" loading={busy} onClick={onTry}>
        {t(busy ? "auth.off.trying" : "auth.off.try")}
      </Big>
      <p role="status" className="min-h-5 text-center text-sm text-muted-foreground">
        {tried && !busy ? t("auth.off.still") : ""}
      </p>
    </Actions>
  )
}

/** Stands in for the panel while its first question to the server has no answer, and asks again by itself. */
export function Unreachable({ error, onRetry }: { error: Error; onRetry: () => void }) {
  const [before, setBefore] = useState<Error>()
  useEffect(() => {
    const id = setInterval(onRetry, RETRY_MS)
    return () => clearInterval(id)
  }, [onRetry])
  return (
    <Entry step="off" art="apart" off title={t("auth.off.title")} text={t("auth.off.text")}>
      <div className="grid gap-2">
        <h2 className="text-base font-medium">{t("auth.off.look")}</h2>
        <ul className="grid list-disc gap-1.5 ps-5 text-base text-muted-foreground marker:text-control">
          <li>{t("auth.off.power")}</li>
          <li>{t("auth.off.online")}</li>
          <li>{t("auth.off.way")}</li>
        </ul>
      </div>
      <TryNow
        busy={before === error}
        tried={before !== undefined}
        onTry={() => {
          setBefore(error)
          onRetry()
        }}
      />
    </Entry>
  )
}

/** Stands in for the panel while Popcan restarts, until a server that started later answers. */
export function RestartPage({ restart, onBack }: { restart: Restarting; onBack: () => void }) {
  const now = useNow(1_000)
  const [busy, setBusy] = useState(false)
  const [tried, setTried] = useState(false)
  const asking = useRef(false)
  const late = now - restart.at >= LATE_MS
  const time = clock(restart.at / 1000)
  const ask = () => {
    if (asking.current) return Promise.resolve()
    asking.current = true
    return cameBack(restart, AbortSignal.timeout(ASK_MS))
      .then((back) => back && onBack())
      .finally(() => {
        asking.current = false
      })
  }
  const latest = useRef(ask)
  useEffect(() => {
    latest.current = ask
  })
  useEffect(() => {
    const id = setInterval(() => void latest.current(), RETRY_MS)
    return () => clearInterval(id)
  }, [])
  return (
    <Entry
      step={late ? "late" : "restart"}
      art="turning"
      off={late}
      title={t(late ? "auth.restart.lateTitle" : "auth.restart.title")}
      text={t(late ? "auth.restart.lateText" : "auth.restart.text", { time })}
    >
      {late ? (
        <div className="grid min-w-0 gap-3">
          <p className="text-base text-pretty">{t("auth.restart.lateNote")}</p>
          <ServerCommand>{LOG_COMMAND}</ServerCommand>
          <div className="mt-4">
            <TryNow
              busy={busy}
              tried={tried}
              onTry={() => {
                setBusy(true)
                setTried(true)
                void ask().finally(() => setBusy(false))
              }}
            />
          </div>
        </div>
      ) : (
        <p className="text-base text-pretty text-muted-foreground">{t("auth.restart.note")}</p>
      )}
    </Entry>
  )
}

export function NoOwner() {
  return (
    <Entry step="none" art="tab" title={t("auth.noOwner.title")} text={t("auth.noOwner.text")}>
      <section className="grid min-w-0 gap-4">
        <h2 className="text-base font-medium">{t("auth.noOwner.gone")}</h2>
        <Steps
          items={[
            t("auth.console.signIn"),
            <>
              <span>{t("auth.deadLink.make")}</span>
              <ServerCommand>{SETUP_COMMAND}</ServerCommand>
            </>,
            openLink(t("auth.noOwner.open")),
          ]}
        />
      </section>
    </Entry>
  )
}

/** Stands in for the panel after everything was erased, until the owner goes on to a new setup. */
export function Erased() {
  const root = useRef<HTMLHeadingElement>(null)
  useEffect(() => root.current?.focus(), [])
  return (
    <main className="grid min-h-dvh place-items-center bg-background p-6 text-foreground">
      <div className="grid w-full max-w-110 min-w-0 gap-4 [overflow-wrap:anywhere]">
        <h1 ref={root} tabIndex={-1} className="text-2xl font-medium tracking-tight outline-hidden">
          {t("settings.erased.title")}
        </h1>
        <p className="text-base text-muted-foreground">{t("settings.erased.text")}</p>
        <ul className="grid list-disc gap-1.5 ps-5 text-base text-muted-foreground">
          <li>{t("settings.erase.stays.phone")}</li>
          <li>{t("settings.erased.backups")}</li>
        </ul>
        <p className="text-base text-muted-foreground">{t("settings.erased.giveAway")}</p>
        <p className="text-base">{t("settings.erased.again")}</p>
        <Button className="min-h-11 justify-self-start" onClick={() => window.location.assign("/")}>
          {t("settings.erased.open")}
        </Button>
      </div>
    </main>
  )
}
