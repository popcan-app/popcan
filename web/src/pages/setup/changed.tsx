import { PopcanLogo } from "@popcan/brand"
import { AlertDialog, AlertDialogContent, Button, cn, SplitFrame } from "@popcan/ui"
import { useEffect, useRef, useState } from "react"
import {
  agreementsDecide,
  agreementsGet,
  deviceGet,
  deviceStart,
  deviceStop,
  signOut,
  type AgreementOverview,
  type AgreementView,
} from "../../api/api.gen"
import { ApiError } from "../../api/request"
import { t } from "../../i18n"
import { forgetText } from "../../lib/kept-text"
import { kitProps } from "../../i18n/kit.gen"
import { errorText } from "../../lib/act"
import { shortDate } from "../../lib/format"
import { useQuery } from "../../lib/use-query"
import { needsReauth, Reauth } from "../../shell/reauth"
import { changedServices, choiceOf, isStale, nameOfService, textOf } from "../agreements-model"
import { agreementItems, Items } from "./dialog"
import { Note, wide } from "./parts"
import { BLANK_STAGE, Stage } from "./stage"

const ANSWERED_MS = 15_000
const STOPS = ["offNotifications", "offCodes", "offCalls", "offTasks"] as const
const MAIN = cn(wide, "min-w-40 max-lg:w-full")
const SIDE = "min-h-10 px-4 text-base max-lg:min-h-11"

interface Given {
  name: string
  on: boolean
}

function names(given: readonly Given[], on: boolean): string {
  return new Intl.ListFormat("en", { type: "conjunction" }).format(given.filter((g) => g.on === on).map((g) => g.name))
}

/** Stands before the panel while an accepted agreement has a new text. Nothing else of the phone waits for it. */
export default function ChangedAgreements({ overview, onDone }: { overview: AgreementOverview; onDone: () => void }) {
  const [asked, setAsked] = useState(() => changedServices(overview))
  const [given, setGiven] = useState<readonly Given[]>([])
  const [busy, setBusy] = useState<"yes" | "no" | "phone" | "out">()
  const [error, setError] = useState<string>()
  const [stale, setStale] = useState(false)
  const [asking, setAsking] = useState(false)
  const [again, setAgain] = useState<() => void>()
  const heading = useRef<HTMLHeadingElement>(null)
  const phoneButton = useRef<HTMLButtonElement>(null)
  const phone = useQuery("agreements:phone", () => deviceGet(), 5_000)
  const phoneOff = phone.data?.desired === "stopped"

  const at = given.length
  const current: AgreementView | undefined = asked[at]
  const text = current && textOf(current)

  useEffect(() => {
    if (at === 0) heading.current?.closest("main")?.querySelector("h1")?.focus({ preventScroll: true })
    else (heading.current ?? document.querySelector<HTMLElement>("main h1"))?.focus()
  }, [at])

  useEffect(() => {
    if (at > 0) return undefined
    const look = () =>
      void agreementsGet().then(
        (o) => {
          if (changedServices(o).length === 0) onDone()
        },
        () => undefined,
      )
    const id = setInterval(look, ANSWERED_MS)
    return () => clearInterval(id)
  }, [at, onDone])

  const run = (what: NonNullable<typeof busy>, job: () => Promise<unknown>) => {
    if (busy) return
    setBusy(what)
    setError(undefined)
    job()
      .catch((e: unknown) => {
        if (needsReauth(e)) setAgain(() => () => run(what, job))
        else if (e instanceof ApiError && e.status === 409) setStale(true)
        else setError(what === "yes" || what === "no" ? t("agreements.changed.failed") : errorText(e))
      })
      .finally(() => setBusy(undefined))
  }
  const decide = (view: AgreementView, on: boolean) =>
    run(on ? "yes" : "no", async () => {
      await agreementsDecide({ choices: [choiceOf(view, on)] })
      setGiven((list) => [...list, { name: nameOfService(view.service), on }])
    })
  const reload = () =>
    run("yes", async () => {
      const now = await agreementsGet()
      const list = changedServices(now)
      if (isStale(list)) return window.location.reload()
      setAsked([...asked.slice(0, at), ...list])
      setStale(false)
      if (list.length === 0 && at === 0) onDone()
    })

  const frame = {
    ...kitProps.splitFrame,
    brand: <PopcanLogo size={24} decorative />,
    stage: (
      <Stage
        scene="changed"
        s={{
          ...BLANK_STAGE,
          google: given.some((g) => g.on),
          phone: phoneOff ? "off" : "on",
        }}
      />
    ),
  }
  const reauth = (
    <Reauth open={again !== undefined} onOpenChange={(open) => !open && setAgain(undefined)} onDone={() => again?.()} />
  )
  const failed = (
    <p role="alert" className="basis-full text-base text-danger empty:hidden">
      {error}
    </p>
  )

  if (current && (stale || !text))
    return (
      <>
        <SplitFrame
          {...frame}
          step="stale"
          title={t("agreements.changed.staleTitle")}
          description={t("agreements.changed.staleText", { name: nameOfService(current.service) })}
          footer={
            <>
              {failed}
              <Button variant="neutral" className={MAIN} loading={busy === "yes"} onClick={reload}>
                {t("agreements.changed.load")}
              </Button>
            </>
          }
        >
          <Note>{t("agreements.changed.staleNote")}</Note>
        </SplitFrame>
        {reauth}
      </>
    )

  if (!current || !text) {
    const on = names(given, true)
    const off = names(given, false)
    const lines = [
      on ? t(phoneOff ? "agreements.changed.agreed" : "agreements.changed.on", { names: on }) : "",
      off ? t("agreements.changed.off", { names: off }) : "",
    ]
    return (
      <SplitFrame
        {...frame}
        step="done"
        title={t("agreements.changed.done")}
        description={lines.filter(Boolean).join(" ")}
        footer={
          <Button variant="neutral" className={MAIN} onClick={onDone}>
            {t("agreements.changed.home")}
          </Button>
        }
      />
    )
  }

  const two = asked.length > 1
  return (
    <>
      <SplitFrame
        {...frame}
        step="changed"
        title={t(two ? "agreements.changed.two" : "agreements.changed.one")}
        description={
          phoneOff
            ? t("agreements.gate.phoneStopped")
            : two
              ? t("agreements.changed.twoText")
              : t("agreements.changed.oneText", { name: nameOfService(current.service) })
        }
        footer={
          <>
            {failed}
            <Button variant="neutral" className={MAIN} loading={busy === "yes"} onClick={() => decide(current, true)}>
              {t("agreements.changed.accept")}
            </Button>
            <Button
              variant="ghost"
              className={cn(wide, "px-4 max-lg:w-full max-lg:text-base")}
              loading={busy === "no"}
              onClick={() => decide(current, false)}
            >
              {t("agreements.changed.decline")}
            </Button>
          </>
        }
      >
        <section aria-labelledby="changed-title" className="grid min-w-0 gap-5 border-t border-border pt-5">
          <div className="min-w-0">
            <h2
              ref={heading}
              id="changed-title"
              tabIndex={-1}
              className="text-xl font-medium tracking-tight outline-hidden"
            >
              {nameOfService(current.service)}
              {two ? (
                <span className="ms-1 text-base font-normal tracking-normal text-muted-foreground">
                  {" "}
                  {t("agreements.changed.part", { at: at + 1, of: asked.length })}
                </span>
              ) : null}
            </h2>
            <p className="text-base text-muted-foreground">
              {t("agreements.changed.version", {
                version: current.version,
                old: current.acceptedVersion ?? 0,
                date: shortDate(current.acceptedAt ?? 0),
              })}
            </p>
          </div>
          <Items items={agreementItems(text)} />
        </section>
        {overview.leftover ? (
          <Note>
            {t("apps.phone.services.leftover")}. {t("apps.phone.services.leftoverText")}
          </Note>
        ) : null}
        <div className="-mx-4 flex flex-wrap items-center border-t border-border pt-3">
          {phone.data ? (
            <Button
              ref={phoneButton}
              variant="quiet"
              className={SIDE}
              loading={busy === "phone"}
              onClick={() => (phoneOff ? run("phone", () => deviceStart().then(phone.reload)) : setAsking(true))}
            >
              {t(phoneOff ? "agreements.gate.phoneOn" : "agreements.gate.phoneOff")}
            </Button>
          ) : null}
          <Button
            variant="quiet"
            className={SIDE}
            loading={busy === "out"}
            onClick={() =>
              run("out", async () => {
                await signOut()
                forgetText()
                window.location.reload()
              })
            }
          >
            {t("commands.signOut")}
          </Button>
        </div>
      </SplitFrame>
      <AlertDialog open={asking} onOpenChange={setAsking}>
        <AlertDialogContent
          {...kitProps.alertDialogContent}
          title={t("agreements.gate.offTitle")}
          description={t("agreements.gate.offText")}
          confirmLabel={t("agreements.gate.offConfirm")}
          className="max-lg:[&_button]:min-h-11"
          onConfirm={() => {
            setAsking(false)
            run("phone", () => deviceStop().then(phone.reload))
          }}
          onCloseAutoFocus={(event) => {
            event.preventDefault()
            phoneButton.current?.focus()
          }}
        >
          <ul className="grid list-disc gap-1 ps-5 text-sm">
            {STOPS.map((id) => (
              <li key={id}>{t(`agreements.gate.${id}`)}</li>
            ))}
          </ul>
        </AlertDialogContent>
      </AlertDialog>
      {reauth}
    </>
  )
}
