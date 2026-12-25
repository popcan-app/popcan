import { Suspense, type ReactNode } from "react"
import { t } from "../i18n"
import { PageBoundary, PageFailed } from "./failures"

/** A part of the shell whose file loads when it is first shown. */
export function Later({ children }: { children: ReactNode }) {
  return (
    <PageBoundary fallback={<PageFailed inside />}>
      <Suspense
        fallback={
          <p role="status" className="px-3 py-2 text-sm text-muted-foreground">
            {t("app.loading")}
          </p>
        }
      >
        {children}
      </Suspense>
    </PageBoundary>
  )
}
