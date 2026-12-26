import { useEffect, type ReactNode } from "react"
import { t } from "../i18n"
import { isName, panelAt, useAside, type Aside } from "../lib/aside"
import { shortDate } from "../lib/format"
import { useNow } from "../lib/use-now"
import type { Art } from "./art"
import { Actions, Big, Entry, ServerCommand } from "./frame"

const TAKE_BACK_COMMAND = "podman exec popcan popcan take-back --the-other-is-off"
const LATE_S = 600

interface Shown {
  step: string
  art: Art
  title: string
  text: string
  body?: ReactNode
}

function Way({ panel }: { panel: URL }) {
  return (
    <Actions>
      <Big asChild variant="neutral">
        <a href={panel.href}>
          <span className="min-w-0 truncate">{t("auth.aside.open", { address: panel.host })}</span>
        </a>
      </Big>
    </Actions>
  )
}

const Note = ({ children }: { children: ReactNode }) => (
  <p className="text-base text-pretty text-muted-foreground">{children}</p>
)

function TakeBack({ label, children }: { label: string; children: ReactNode }) {
  return (
    <details className="min-w-0">
      <summary className="w-fit cursor-pointer py-2.5 text-base text-muted-foreground">{label}</summary>
      <div className="grid min-w-0 gap-4 pt-2">
        <p className="text-base text-pretty">{children}</p>
        <ServerCommand>{TAKE_BACK_COMMAND}</ServerCommand>
      </div>
    </details>
  )
}

function shown(aside: Aside, now: number): Shown {
  const { state, since, code, until } = aside
  const panel = panelAt(aside.panel)
  const here = window.location
  const lost = (
    <TakeBack label={t("auth.aside.lost.title")}>{t("auth.aside.lost.text", { date: shortDate(since) })}</TakeBack>
  )
  const elsewhere = panel && panel.origin !== here.origin ? panel : undefined
  switch (state) {
    case "waits":
      return { step: state, art: "apart", title: t("auth.aside.waits.title"), text: t("auth.aside.waits.text") }
    case "replaced":
      return {
        step: state,
        art: "apart",
        title: t("auth.aside.replaced.title"),
        text: t("auth.aside.replaced.text"),
        body: (
          <div className="grid min-w-0 gap-6">
            <Note>{t("auth.aside.replaced.other")}</Note>
            {elsewhere && <Way panel={elsewhere} />}
            <TakeBack label={t("auth.aside.replaced.back")}>{t("auth.aside.replaced.backText")}</TakeBack>
          </div>
        ),
      }
    case "helps":
      if (!elsewhere)
        return {
          step: "point",
          art: "apart",
          title: t("auth.aside.point.title"),
          text: t("auth.aside.point.text", { address: here.host }),
          body: lost,
        }
      return {
        step: state,
        art: "can",
        title: t("auth.aside.moved.title"),
        text: t("auth.aside.moved.text"),
        body: (
          <div className="grid min-w-0 gap-6">
            <Way panel={elsewhere} />
            {elsewhere.hostname !== here.hostname && <Note>{t("auth.aside.moved.passkeys")}</Note>}
            {isName(here.hostname) && !isName(elsewhere.hostname) && (
              <Note>{t("auth.aside.moved.point", { address: here.host })}</Note>
            )}
            {lost}
          </div>
        ),
      }
    case "given":
      if (code === "silent")
        return {
          step: code,
          art: "turning",
          title: t("auth.aside.silent.title"),
          text: t("auth.aside.silent.text"),
          body: (
            <Note>
              {t("auth.aside.silent.back", { minutes: Math.max(1, Math.ceil(((until ?? 0) - now / 1000) / 60)) })}
            </Note>
          ),
        }
      if (code === "asked" || (since > 0 && now / 1000 - since > LATE_S))
        return {
          step: "late",
          art: "apart",
          title: t(code === "asked" ? "auth.aside.silent.title" : "auth.aside.late.title"),
          text: t(code === "asked" ? "auth.aside.asked.text" : "auth.aside.late.text"),
          body: (
            <div className="grid min-w-0 gap-4">
              <p className="text-base text-pretty">{t("auth.aside.late.look")}</p>
              <p className="text-base text-pretty">{t("auth.aside.late.back")}</p>
              <ServerCommand>{TAKE_BACK_COMMAND}</ServerCommand>
            </div>
          ),
        }
  }
  return {
    step: "moving",
    art: "turning",
    title: t("auth.aside.moving.title"),
    text: t(state === "frozen" ? "auth.aside.moving.text" : "auth.aside.starting.text"),
    body: <Note>{t("auth.aside.moving.note")}</Note>,
  }
}

/** Stands in for the panel on a server that is not the main one, until Popcan answers at this address again. */
export function AsidePage({ first, onBack }: { first: Aside; onBack: () => void }) {
  const now = useNow(5_000)
  const last = useAside(true)
  const over = last === null
  useEffect(() => {
    if (over) onBack()
  }, [over, onBack])
  const { step, art, title, text, body } = shown(last ?? first, now)
  return (
    <Entry step={step} art={art} off={art === "apart"} title={title} text={text}>
      {body}
    </Entry>
  )
}
