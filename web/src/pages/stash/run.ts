import { useState } from "react"
import { stashList, type StashSummary } from "../../api/api.gen"
import { attempt, errorText } from "../../lib/act"
import { needsReauth } from "../../shell/reauth"
import type { Kind } from "./stash-model"

export interface Run {
  busy: boolean
  error: string | undefined
  run: (job: () => Promise<unknown>, failed?: (e: unknown) => boolean) => void
}

/** Runs what a form or dialog asks for and keeps its failure beside it. A sign-in that is too old is asked for again by the panel. */
export function useRun(): Run {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  return {
    busy,
    error,
    run: (job, failed) => {
      setBusy(true)
      setError(undefined)
      void attempt(async () => {
        try {
          await job()
        } catch (e) {
          if (needsReauth(e)) throw e
          if (!failed?.(e)) setError(errorText(e))
        }
      }).then(() => setBusy(false))
    },
  }
}

export async function allItems(kind: Kind | ""): Promise<StashSummary[]> {
  const out: StashSummary[] = []
  let cursor: string | undefined
  do {
    // oxlint-disable-next-line no-await-in-loop
    const page = await stashList({ kind, limit: 200, cursor })
    out.push(...page.items)
    cursor = page.next
  } while (cursor)
  return out
}
