import { Button, Callout } from "@popcan/ui"
import { useCallback, useEffect, useRef, useState, type ReactNode } from "react"
import { deviceRestart, deviceStart, type AppPhone } from "../../api/api.gen"
import { t } from "../../i18n"
import { navigate } from "../../lib/router"
import { errorText, needsStart, phoneTrouble, troubleText } from "../apps-model"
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

export function ErrorLine({ text }: { text: string | undefined }) {
  return text ? (
    <p role="alert" className="min-w-0 text-sm text-danger [overflow-wrap:anywhere]" dir="auto">
      {text}
    </p>
  ) : null
}

export interface Act {
  busy: string | undefined
  error: string | undefined
  act: (id: string, run: () => Promise<unknown>) => void
}

/** Runs one thing the owner asked for at a time and keeps what went wrong until the next one. */
export function useAct(after: () => void): Act {
  const [busy, setBusy] = useState<string>()
  const [error, setError] = useState<string>()
  const running = useRef(false)
  const act = useCallback(
    (id: string, run: () => Promise<unknown>) => {
      if (running.current) return
      running.current = true
      setBusy(id)
      setError(undefined)
      run()
        .catch((e: unknown) => setError(errorText(e)))
        .finally(() => {
          running.current = false
          setBusy(undefined)
          after()
        })
    },
    [after],
  )
  return { busy, error, act }
}

/** Goes somewhere after something slow, unless the owner left the page meanwhile. */
export function useGoOn(): (to: string, replace?: boolean) => void {
  const here = useRef(false)
  useEffect(() => {
    here.current = true
    return () => {
      here.current = false
    }
  }, [])
  return useCallback((to, replace) => {
    if (here.current) navigate(to, replace)
  }, [])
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

export function startPhone(state: AppPhone["state"]): Promise<unknown> {
  return state === "failed" ? deviceRestart() : deviceStart()
}

/** Why the phone does not answer, with the way to start it. Nothing while it works. */
export function PhoneNotice({ phone, text, reload }: { phone: AppPhone; text?: string; reload: () => void }) {
  const { busy, error, act } = useAct(reload)
  const trouble = phoneTrouble(phone)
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
