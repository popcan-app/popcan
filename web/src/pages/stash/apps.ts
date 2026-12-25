import { useCallback } from "react"
import { appsOverview, type AppRow } from "../../api/api.gen"
import { useQuery } from "../../lib/use-query"
import { nameOf } from "../apps-model"

export interface PhoneApps {
  rows: readonly AppRow[]
  nameOf: (app: string) => string
  paintOf: (app: string) => string | undefined
}

/** The apps of the phone by the target an entry keeps: the package, with @user for a copy in a profile. */
export function usePhoneApps(): PhoneApps {
  const rows = useQuery("apps:overview", () => appsOverview()).data?.apps
  const name = useCallback(
    (app: string) => {
      const row = rows?.find((r) => r.app === app)
      return row ? nameOf(row) : app
    },
    [rows],
  )
  const paint = useCallback((app: string) => rows?.find((r) => r.app === app)?.colour || undefined, [rows])
  return { rows: rows ?? [], nameOf: name, paintOf: paint }
}
