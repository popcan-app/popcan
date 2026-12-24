import { useCallback, useRef, useState, useSyncExternalStore } from "react"
import { ApiError } from "../api/request"
import { t } from "../i18n"
import { needsReauth } from "../shell/reauth"
import { copier, type ClipboardPlace } from "./clipboard"

export function errorText(err: unknown): string {
  if (err instanceof ApiError && err.status === 403) return t("apps.error.right")
  if (err instanceof ApiError) return err.status > 0 && err.status !== 500 && err.message ? err.message : t("app.error")
  if (err instanceof TypeError || err instanceof DOMException) return t("app.error")
  return err instanceof Error && err.message ? err.message : t("app.error")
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

/** Runs one thing the owner asked for at a time and keeps what went wrong until the next one. For dialogs and forms. */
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

export interface Failure {
  text?: string
  /** Runs the same thing again once the owner has signed in anew */
  again?: () => void
}

export interface Attempts {
  attempt: (run: () => Promise<unknown>) => Promise<boolean>
  clear: () => void
  snapshot: () => Failure | undefined
  subscribe: (listener: () => void) => () => void
}

export function attempts(): Attempts {
  const listeners = new Set<() => void>()
  let shown: Failure | undefined
  const show = (next: Failure | undefined) => {
    if (next === shown) return
    shown = next
    for (const l of listeners) l()
  }
  const attempt = async (run: () => Promise<unknown>): Promise<boolean> => {
    show(undefined)
    try {
      await run()
      return true
    } catch (e) {
      if (needsReauth(e)) show({ again: () => void attempt(run) })
      else show({ text: errorText(e) })
      return false
    }
  }
  return {
    attempt,
    clear: () => show(undefined),
    snapshot: () => shown,
    subscribe: (listener) => {
      listeners.add(listener)
      return () => {
        listeners.delete(listener)
      }
    },
  }
}

const panel = attempts()

/** Runs what a control on a page asks for. A failure shows in the panel's error line, and a sign-in that is too old is asked for again. */
export const attempt = panel.attempt
export const clearFailure = panel.clear

export function useFailure(): Failure | undefined {
  return useSyncExternalStore(panel.subscribe, panel.snapshot, panel.snapshot)
}

export async function copyText(text: string, place?: ClipboardPlace): Promise<void> {
  if (!(await copier(place)?.(text))) throw new Error(t("app.copyFailed"))
}

export function copy(text: string, done?: () => void): void {
  void attempt(() => copyText(text).then(done))
}
