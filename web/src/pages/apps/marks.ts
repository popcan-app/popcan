import { useCallback, useState } from "react"
import { errorText } from "../apps-model"
import type { Mark } from "../store-model"

/** Starts installs and updates from a list, many at once, and keeps what came of each beside its app until another search. */
export function useMarks(after: () => void, search: string) {
  const [marks, setMarks] = useState<Readonly<Record<string, Mark>>>({})
  const [seen, setSeen] = useState(search)
  if (seen !== search) {
    setSeen(search)
    setMarks(Object.fromEntries(Object.entries(marks).filter(([, m]) => m.kind === "started")))
  }
  const start = useCallback(
    (pkg: string, run: () => Promise<Mark>) => {
      const set = (mark: Mark) => setMarks((m) => ({ ...m, [pkg]: mark }))
      set({ kind: "started" })
      run()
        .then(set, (e: unknown) => set({ kind: "failed", reason: errorText(e) }))
        .finally(after)
    },
    [after],
  )
  return { marks, start }
}
