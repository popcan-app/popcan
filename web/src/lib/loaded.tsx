import { LoadError } from "@popcan/ui"
import type { ReactNode } from "react"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import type { Query } from "./use-query"

/** Draws an answer once there is one, so that an empty text never stands for a list that is not loaded. */
export function Loaded<T>({ q, children }: { q: Query<T>; children: (data: T) => ReactNode }) {
  if (q.data !== undefined) return children(q.data)
  if (q.error) return <LoadError {...kitProps.loadError} onRetry={q.reload} />
  return (
    <p role="status" className="px-3 py-2 text-sm text-muted-foreground">
      {t("app.loading")}
    </p>
  )
}
