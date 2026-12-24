import { useCallback, useMemo } from "react"
import { settingsList, settingsPut, settingsReset, type Setting } from "../api/api.gen"
import { useQuery } from "./use-query"

export interface Settings {
  ready: boolean
  error: Error | undefined
  get: (key: string) => string
  def: (key: string) => Setting | undefined
  put: (key: string, value: string) => Promise<void>
  reset: (key: string) => Promise<void>
  reload: () => void
}

export function useSettings(): Settings {
  const q = useQuery("settings", () => settingsList())
  const byKey = useMemo(() => new Map((q.data ?? []).map((s) => [s.key, s])), [q.data])
  const { reload } = q
  const put = useCallback(
    async (key: string, value: string) => {
      await settingsPut({ key }, { value })
      reload()
    },
    [reload],
  )
  const reset = useCallback(
    async (key: string) => {
      await settingsReset({ key })
      reload()
    },
    [reload],
  )
  return {
    ready: q.data !== undefined,
    error: q.error,
    get: (key) => byKey.get(key)?.value ?? "",
    def: (key) => byKey.get(key),
    put,
    reset,
    reload,
  }
}

export function dailyAt(spec: string): string | undefined {
  const m = /^(\d{1,2}) (\d{1,2}) \* \* \*$/.exec(spec.trim())
  if (!m) return undefined
  const [mm, hh] = [Number(m[1]), Number(m[2])]
  if (mm > 59 || hh > 23) return undefined
  return `${String(hh).padStart(2, "0")}:${String(mm).padStart(2, "0")}`
}

export function dailySpec(time: string): string | undefined {
  const m = /^(\d{2}):(\d{2})$/.exec(time)
  if (!m) return undefined
  const [hh, mm] = [Number(m[1]), Number(m[2])]
  if (hh > 23 || mm > 59) return undefined
  return `${mm} ${hh} * * *`
}
