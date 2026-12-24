import { Button, Callout, Empty, IconButton } from "@popcan/ui"
import { CloudOff, RotateCw, TriangleAlert, X } from "lucide-react"
import { Component, useEffect, type ReactNode } from "react"
import { t } from "../i18n"
import { clearFailure, useFailure } from "../lib/act"
import { Reauth } from "./reauth"

const RETRY_MS = 5_000

function Screen({ children }: { children: ReactNode }) {
  return (
    <main role="alert" className="grid h-dvh place-items-center p-5">
      {children}
    </main>
  )
}

/** Stands in for the panel while its first question to the server has no answer, and asks again by itself. */
export function Unreachable({ onRetry }: { onRetry: () => void }) {
  useEffect(() => {
    const id = setInterval(onRetry, RETRY_MS)
    return () => clearInterval(id)
  }, [onRetry])
  return (
    <Screen>
      <Empty
        icon={<CloudOff />}
        title={t("app.unreachable.title")}
        description={t("app.unreachable.text")}
        action={<Button onClick={onRetry}>{t("common.action.retry")}</Button>}
      />
    </Screen>
  )
}

export function PageFailed() {
  return (
    <Screen>
      <Empty
        icon={<TriangleAlert />}
        title={t("app.pageFailed.title")}
        description={t("app.pageFailed.text")}
        action={
          <Button variant="primary" onClick={() => window.location.reload()}>
            <RotateCw aria-hidden />
            {t("app.pageFailed.reload")}
          </Button>
        }
      />
    </Screen>
  )
}

/** Keeps a page whose file is gone or that breaks from taking the panel with it. */
export class PageBoundary extends Component<{ children: ReactNode }, { failed: boolean }> {
  override state = { failed: false }

  static getDerivedStateFromError() {
    return { failed: true }
  }

  override render() {
    return this.state.failed ? <PageFailed /> : this.props.children
  }
}

/** The one place where a control on any page says what went wrong, above whatever is open. */
export function FailureLine() {
  const failure = useFailure()
  useEffect(() => clearFailure, [])
  return (
    <>
      <div
        aria-live="assertive"
        className="pointer-events-none fixed inset-x-0 bottom-9 z-[60] mx-auto w-[min(36rem,calc(100vw-2rem))]"
      >
        {failure?.text ? (
          <Callout
            tone="danger"
            className="pointer-events-auto"
            onPointerDown={(e) => e.nativeEvent.stopPropagation()}
            onMouseDown={(e) => e.preventDefault()}
            icon={<TriangleAlert aria-hidden />}
            title={<span dir="auto">{failure.text}</span>}
            actions={
              <IconButton label={t("common.action.close")} onClick={clearFailure}>
                <X aria-hidden />
              </IconButton>
            }
          />
        ) : null}
      </div>
      <Reauth
        open={failure?.again !== undefined}
        onOpenChange={(open) => !open && clearFailure()}
        onDone={() => failure?.again?.()}
      />
    </>
  )
}
