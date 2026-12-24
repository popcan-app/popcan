import { Button, Empty } from "@popcan/ui"
import { CloudOff, RotateCw, TriangleAlert } from "lucide-react"
import { Component, useEffect, type ReactNode } from "react"
import { t } from "../i18n"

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
