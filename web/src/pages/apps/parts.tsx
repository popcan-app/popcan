import { Button, Callout, LoadError } from "@popcan/ui"
import { useCallback, useEffect, useRef, type ReactNode } from "react"
import {
  devicesAppsLaunch,
  deviceRestart,
  deviceStart,
  slotsAction,
  slotsPresence,
  type AppPhone,
  type AppRow,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { ErrorLine, useAct } from "../../lib/act"
import { navigate } from "../../lib/router"
import type { Query } from "../../lib/use-query"
import { awayTitle } from "../machines/model"
import { useShellStatus } from "../../shell/status"
import { needsStart, phoneTrouble, troubleText, type MainHolder } from "../apps-model"
import { canRetry, unavailableText, wayOut } from "../store-model"

export function Page({ children }: { children: ReactNode }) {
  return <div className="grid w-full max-w-5xl min-w-0 content-start gap-6 p-5">{children}</div>
}

export function Title({ children }: { children: ReactNode }) {
  return (
    <h2 className="min-w-0 text-title font-semibold [overflow-wrap:anywhere]" dir="auto">
      {children}
    </h2>
  )
}

export function Columns({ children }: { children: ReactNode }) {
  return (
    <div className="grid min-w-0 grid-cols-[repeat(auto-fit,minmax(min(21rem,100%),1fr))] items-start gap-4">
      {children}
    </div>
  )
}

/** Goes somewhere after something slow, unless the owner left the page meanwhile. */
export function useGoOn(open = true): (to: string, replace?: boolean) => void {
  const here = useRef(false)
  useEffect(() => {
    here.current = open
    return () => {
      here.current = false
    }
  }, [open])
  return useCallback((to, replace) => {
    if (here.current) navigate(to, replace)
  }, [])
}

/** Says that nobody knows what is being installed now, so that no row is taken for the truth. */
export function JobsFailed({ jobs }: { jobs: Query<unknown> }) {
  if (!jobs.error) return null
  return <LoadError {...kitProps.loadError} title={t("apps.jobsFailed")} onRetry={jobs.reload} />
}

/** Loads again when the server said that something changed. */
export function useReloadOn(stamp: unknown, reload: () => void) {
  const seen = useRef(stamp)
  useEffect(() => {
    if (seen.current === stamp) return
    seen.current = stamp
    reload()
  }, [stamp, reload])
}

/** Opens the app on the phone's main screen, taken from an agent that has it. */
export async function openOnPhone(row: Pick<AppRow, "package" | "user">, main: MainHolder): Promise<void> {
  const take = main === "agent"
  if (take) await slotsAction({ display: 0, action: "takeover" })
  else await slotsPresence()
  try {
    await devicesAppsLaunch({ package: row.package }, { display: 0, user: row.user })
  } catch (e) {
    if (take) await slotsAction({ display: 0, action: "release" }).catch(() => undefined)
    throw e
  }
}

export function startPhone(state: AppPhone["state"]): Promise<unknown> {
  return state === "failed" ? deviceRestart() : deviceStart()
}

/** Why the phone does not answer, with the way to start it. Nothing while it works. */
export function PhoneNotice({ phone, text, reload }: { phone: AppPhone; text?: string; reload: () => void }) {
  const { busy, error, act } = useAct(reload)
  const away = useShellStatus().data?.phoneAway
  const trouble = phoneTrouble(phone)
  if (away)
    return (
      <Callout
        role="status"
        tone={away === "line" ? "danger" : "warn"}
        title={awayTitle({ code: away })}
        actions={
          <Button size="sm" onClick={() => navigate("/phone")}>
            {t("machines.phone.away.look")}
          </Button>
        }
      />
    )
  if (!trouble) return null
  const said = troubleText(trouble)
  const start = needsStart(trouble)
  return (
    <Callout
      role="status"
      tone={trouble === "failed" || trouble === "missing" ? "danger" : "neutral"}
      title={said.title}
      actions={
        start ? (
          <Button size="sm" loading={busy === "start"} onClick={() => act("start", () => startPhone(phone.state))}>
            {t("apps.phone.start")}
          </Button>
        ) : undefined
      }
    >
      {(start && text) || said.text}
      <ErrorLine text={error} />
    </Callout>
  )
}

/** Why a store does not answer, with the way out of it. */
export function StoreTrouble({
  reason,
  name,
  title,
  reload,
}: {
  reason: string
  name: string
  title?: string
  reload?: () => void
}) {
  const said = unavailableText(reason, name)
  const way = wayOut(reason)
  const bad = reason === "unreachable" || reason === "broken"
  return (
    <Callout
      tone={bad ? "danger" : "neutral"}
      role={bad ? "alert" : "status"}
      title={title ?? said.title}
      actions={
        way ? (
          <Button size="sm" onClick={() => navigate(way.href)}>
            {way.label}
          </Button>
        ) : reload && canRetry(reason) ? (
          <Button size="sm" onClick={reload}>
            {t("common.action.retry")}
          </Button>
        ) : undefined
      }
    >
      {title ? `${said.title}. ${said.text}` : said.text}
    </Callout>
  )
}
